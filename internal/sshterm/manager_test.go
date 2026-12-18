package sshterm

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"privsock/internal/testutil/sshtest"

	"golang.org/x/crypto/ssh"
)

type recorder struct {
	mu     sync.Mutex
	data   strings.Builder
	closed chan string
}

func (r *recorder) Data(_ string, b []byte, _ int64) {
	r.mu.Lock()
	r.data.Write(b)
	r.mu.Unlock()
}

func (r *recorder) Closed(_ string, reason string) { r.closed <- reason }

func (r *recorder) output() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.data.String()
}

// startServer runs an SSH server that accepts only clientKey and the expected
// PAM user (authenticating like the PAM gateway when gateway is set), and
// echoes the shell input back.
func startServer(t *testing.T, clientKey ssh.PublicKey, wantUser string, gateway bool) *sshtest.Server {
	auth := sshtest.AuthKey
	if gateway {
		auth = sshtest.AuthGateway
	}
	return sshtest.Start(t, sshtest.Options{User: wantUser, ClientKeys: []ssh.PublicKey{clientKey}, Auth: auth, Greeting: "welcome\r\n"})
}

func TestEmbeddedSessionNative(t *testing.T) {
	t.Parallel()
	testEmbeddedSession(t, EngineNative, false)
}

// Requires the system OpenSSH client.
func TestEmbeddedSessionOpenSSH(t *testing.T) {
	needSSH(t)
	t.Parallel()
	testEmbeddedSession(t, EngineOpenSSH, false)
}

// needSSH skips a test without the system OpenSSH client.
func needSSH(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("ssh not installed")
	}
}

func testEmbeddedSession(t *testing.T, engine string, gateway bool) {
	keyPEM, sshPub := sshtest.NewClientKey(t)
	user := "john@example.cloud.1#acme@ec2-user@10.0.0.1"
	srv := startServer(t, sshPub, user, gateway)
	host, port := srv.Host, srv.Port

	rec := &recorder{closed: make(chan string, 1)}
	// A space in the data dir, as in macOS "Application Support".
	dir := filepath.Join(t.TempDir(), "App Support")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	m := NewManager(dir, rec)
	stages := &stageRecorder{}
	if err := m.Open("tab1", Params{Engine: engine, Host: host, Port: port, User: user, PrivateKey: keyPEM, Cols: 80, Rows: 24, OnStage: stages.add}); err != nil {
		t.Fatal(err)
	}
	// The terminal asked with the size of the tab, then resized (OpenSSH
	// follows its pseudo-terminal's size).
	srv.WaitFor(t, "the shell", func() bool { return srv.Shells() == 1 })
	if p := srv.Ptys(); len(p) != 1 || p[0].Cols != 80 || p[0].Rows != 24 || p[0].Term != "xterm-256color" {
		t.Fatalf("pty requests %+v", p)
	}
	if err := m.Resize("tab1", 100, 30); err != nil {
		t.Fatal(err)
	}
	srv.WaitFor(t, "the window change", func() bool { return slices.Contains(srv.Resizes(), sshtest.Size{Cols: 100, Rows: 30}) })
	if err := m.Write("tab1", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	srv.WaitFor(t, "the input", func() bool { return strings.Contains(srv.Input(), "hello") })
	waitUntil(t, "the output", func() bool {
		return strings.Contains(rec.output(), "welcome") && strings.Contains(rec.output(), "hello")
	})
	// Stages: the native engine sees the authentication, OpenSSH only its
	// first output.
	want := []string{StageReady}
	if engine == EngineNative {
		want = []string{StageSession, StageReady}
	}
	if got := stages.list(); !slices.Equal(got, want) {
		t.Fatalf("stages %v, want %v", got, want)
	}
	_ = m.Write("tab1", []byte("exit"))
	select {
	case reason := <-rec.closed:
		if !strings.Contains(reason, "code 0") && !strings.Contains(reason, "terminée") {
			t.Fatalf("unexpected close reason %q", reason)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("session did not close")
	}
	if m.Count() != 0 {
		t.Fatal("session still registered")
	}

	// Second connection: the host key is now pinned in known_hosts (TOFU).
	if err := m.Open("tab2", Params{Engine: engine, Host: host, Port: port, User: user, PrivateKey: keyPEM}); err != nil {
		t.Fatalf("reconnect with pinned host key: %v", err)
	}
	m.CloseAll()
	<-rec.closed

	// Wrong user (bad connection string) must be rejected by the gateway:
	// synchronously for the native engine, as a closed session for OpenSSH.
	err := m.Open("tab3", Params{Engine: engine, Host: host, Port: port, User: "nobody", PrivateKey: keyPEM})
	if engine == EngineNative {
		if err == nil {
			t.Fatal("expected authentication failure")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	select {
	case reason := <-rec.closed:
		if !strings.Contains(reason, "255") {
			t.Fatalf("unexpected reason %q", reason)
		}
		if !strings.Contains(rec.output(), "Permission denied") {
			t.Fatalf("ssh error not forwarded to the terminal: %q", rec.output())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("failed session not reported")
	}
}

func TestSFTPNative(t *testing.T) {
	t.Parallel()
	testSFTP(t, EngineNative, false)
}

// Requires the system OpenSSH client: the protocol goes through "ssh -s ... sftp".
func TestSFTPOpenSSH(t *testing.T) {
	needSSH(t)
	t.Parallel()
	testSFTP(t, EngineOpenSSH, false)
}

func testSFTP(t *testing.T, engine string, gateway bool) {
	keyPEM, sshPub := sshtest.NewClientKey(t)
	user := "john@example.cloud.1#acme@ec2-user@10.0.0.1"
	srv := startServer(t, sshPub, user, gateway)
	host, port := srv.Host, srv.Port
	dir := filepath.Join(t.TempDir(), "App Support")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	m := NewManager(dir, &recorder{closed: make(chan string, 1)})

	stages := &stageRecorder{}
	s, err := m.OpenSFTP(Params{Engine: engine, Host: host, Port: port, User: user, PrivateKey: keyPEM, OnStage: stages.add})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{StageReady}
	if engine == EngineNative {
		want = []string{StageSession, StageReady}
	}
	if got := stages.list(); !slices.Equal(got, want) {
		t.Fatalf("stages %v, want %v", got, want)
	}
	target := filepath.ToSlash(filepath.Join(t.TempDir(), "hello.txt"))
	f, err := s.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("hello sftp")); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if got, err := os.ReadFile(target); err != nil || string(got) != "hello sftp" {
		t.Fatalf("remote file = %q, %v", got, err)
	}
	s.Close()

	if _, err := m.OpenSFTP(Params{Engine: engine, Host: host, Port: port, User: "nobody", PrivateKey: keyPEM}); err == nil {
		t.Fatal("expected authentication failure")
	} else if engine == EngineOpenSSH && !strings.Contains(err.Error(), "Permission denied") {
		t.Fatalf("ssh error not reported: %v", err)
	}
}

// A gateway that accepts the subsystem but does not speak SFTP must produce an
// explicit error, not an endless wait.
// Not parallel: sftpOpenTimeout is global.
func TestSFTPOpenSSHNotSFTP(t *testing.T) {
	needSSH(t)
	defer func(d time.Duration) { sftpOpenTimeout = d }(sftpOpenTimeout)
	sftpOpenTimeout = 2 * time.Second

	keyPEM, sshPub := sshtest.NewClientKey(t)
	dir := t.TempDir()
	m := NewManager(dir, &recorder{closed: make(chan string, 1)})
	m.SetDiagnostics(true)

	for _, reply := range [][]byte{[]byte("Welcome to the gateway\r\n"), {}} {
		srv := sshtest.Start(t, sshtest.Options{User: "u", ClientKeys: []ssh.PublicKey{sshPub}, SubsystemReply: reply})
		host, port := srv.Host, srv.Port
		start := time.Now()
		_, err := m.OpenSFTP(Params{Engine: EngineOpenSSH, Host: host, Port: port, User: "u", PrivateKey: keyPEM})
		if err == nil {
			t.Fatal("expected an error")
		}
		if time.Since(start) > 10*time.Second {
			t.Fatalf("took %s", time.Since(start))
		}
		if len(reply) > 0 && !strings.Contains(err.Error(), "Welcome to the gateway") {
			t.Fatalf("server reply not reported: %v", err)
		}
		t.Logf("%q → %v", reply, err)
	}
	if log, err := os.ReadFile(filepath.Join(dir, "sftp.log")); err != nil || !strings.Contains(string(log), "FAILED") {
		t.Fatalf("sftp.log: %v %q", err, log)
	}
}

// The gateway refuses the key alone and completes the authentication with a
// keyboard-interactive round: SFTP and the native engine must follow it.
func TestGatewayStyleAuth(t *testing.T) {
	t.Parallel()
	t.Run("sftp-native", func(t *testing.T) { t.Parallel(); testSFTP(t, EngineNative, true) })
	t.Run("terminal-native", func(t *testing.T) { t.Parallel(); testEmbeddedSession(t, EngineNative, true) })
	needSSH(t)
	t.Run("sftp-openssh", func(t *testing.T) { t.Parallel(); testSFTP(t, EngineOpenSSH, true) })
	t.Run("terminal-openssh", func(t *testing.T) { t.Parallel(); testEmbeddedSession(t, EngineOpenSSH, true) })
}

// Programs other than ssh (psql) run in the same pseudo-terminal sessions,
// their secrets passed through the environment.
func TestCommandSession(t *testing.T) {
	rec := &recorder{closed: make(chan string, 1)}
	m := NewManager(t.TempDir(), rec)
	err := m.Open("cli", Params{Command: &Command{Path: "sh", Args: []string{"-c", "echo hello $PAM_TEST"}, Env: []string{"PAM_TEST=world"}}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-rec.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("program did not end")
	}
	if !strings.Contains(rec.output(), "hello world") {
		t.Fatalf("output %q", rec.output())
	}
}

// stageRecorder records the stages reported through Params.OnStage.
type stageRecorder struct {
	mu     sync.Mutex
	stages []string
}

func (r *stageRecorder) add(s string) {
	r.mu.Lock()
	r.stages = append(r.stages, s)
	r.mu.Unlock()
}

func (r *stageRecorder) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.stages...)
}

// waitUntil polls cond until it holds (5 s at most).
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
