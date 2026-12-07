package sshterm

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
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

// gatewayStyleAuth makes the server authenticate like the PAM gateway.
// Atomic: the servers of earlier tests may still be reading it.
var gatewayStyleAuth atomic.Bool

// fakeSubsystem, when set, is sent instead of running an SFTP server.
var fakeSubsystem atomic.Pointer[[]byte]

// startServer runs an SSH server that accepts only clientKey and the expected
// PAM user, and echoes the shell input back.
func startServer(t *testing.T, clientKey ssh.PublicKey, wantUser string) string {
	_, hostPriv, _ := ed25519.GenerateKey(rand.Reader)
	hostSigner, _ := ssh.NewSignerFromKey(hostPriv)
	var offered sync.Map // session ID → valid key offered (gateway-style auth)
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if meta.User() == wantUser && string(key.Marshal()) == string(clientKey.Marshal()) {
				if gatewayStyleAuth.Load() {
					// Like the PAM gateway: the key is refused, the
					// keyboard-interactive round that follows succeeds.
					offered.Store(string(meta.SessionID()), true)
					return nil, ssh.ErrNoAuth
				}
				return nil, nil
			}
			return nil, ssh.ErrNoAuth
		},
		KeyboardInteractiveCallback: func(meta ssh.ConnMetadata, challenge ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			if _, ok := offered.Load(string(meta.SessionID())); ok && gatewayStyleAuth.Load() {
				if _, err := challenge("", "", nil, nil); err != nil {
					return nil, err
				}
				return nil, nil
			}
			return nil, ssh.ErrNoAuth
		},
	}
	cfg.AddHostKey(hostSigner)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					ch, creqs, _ := nc.Accept()
					go func() {
						for req := range creqs {
							if req.Type == "subsystem" && len(req.Payload) > 4 && string(req.Payload[4:]) == "sftp" {
								req.Reply(true, nil)
								if fake := fakeSubsystem.Load(); fake != nil {
									// A gateway answering something else than SFTP (or nothing).
									ch.Write(*fake)
									continue
								}
								if server, err := sftp.NewServer(ch); err == nil {
									go func() {
										_ = server.Serve()
										ch.Close()
									}()
								}
								continue
							}
							req.Reply(req.Type == "pty-req" || req.Type == "shell" || req.Type == "window-change", nil)
							if req.Type == "shell" {
								ch.Write([]byte("welcome\r\n"))
								go func() {
									buf := make([]byte, 256)
									for {
										n, err := ch.Read(buf)
										if err != nil {
											return
										}
										if strings.Contains(string(buf[:n]), "exit") {
											ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
											ch.Close()
											return
										}
										ch.Write(buf[:n])
									}
								}()
							}
						}
					}()
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func TestEmbeddedSessionNative(t *testing.T) { testEmbeddedSession(t, EngineNative) }

// Requires the system OpenSSH client.
func TestEmbeddedSessionOpenSSH(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("ssh not installed")
	}
	testEmbeddedSession(t, EngineOpenSSH)
}

func testEmbeddedSession(t *testing.T, engine string) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(block)
	sshPub, _ := ssh.NewPublicKey(pub)
	user := "john@example.cloud.1#acme@ec2-user@10.0.0.1"
	addr := startServer(t, sshPub, user)
	host, portStr, _ := net.SplitHostPort(addr)
	var port int
	for _, c := range portStr {
		port = port*10 + int(c-'0')
	}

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
	if err := m.Resize("tab1", 100, 30); err != nil {
		t.Fatal(err)
	}
	if err := m.Write("tab1", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(rec.output(), "welcome") || !strings.Contains(rec.output(), "hello") {
		if time.Now().After(deadline) {
			t.Fatalf("missing output, got %q", rec.output())
		}
		time.Sleep(20 * time.Millisecond)
	}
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
	err = m.Open("tab3", Params{Engine: engine, Host: host, Port: port, User: "nobody", PrivateKey: keyPEM})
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

func TestSFTPNative(t *testing.T) { testSFTP(t, EngineNative) }

// Requires the system OpenSSH client: the protocol goes through "ssh -s ... sftp".
func TestSFTPOpenSSH(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("ssh not installed")
	}
	testSFTP(t, EngineOpenSSH)
}

func testSFTP(t *testing.T, engine string) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(block)
	sshPub, _ := ssh.NewPublicKey(pub)
	user := "john@example.cloud.1#acme@ec2-user@10.0.0.1"
	host, portStr, _ := net.SplitHostPort(startServer(t, sshPub, user))
	port, _ := strconv.Atoi(portStr)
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
func TestSFTPOpenSSHNotSFTP(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("ssh not installed")
	}
	defer func(d time.Duration) { sftpOpenTimeout = d; fakeSubsystem.Store(nil) }(sftpOpenTimeout)
	sftpOpenTimeout = 2 * time.Second

	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	block, _ := ssh.MarshalPrivateKey(priv, "")
	keyPEM := pem.EncodeToMemory(block)
	sshPub, _ := ssh.NewPublicKey(pub)
	host, portStr, _ := net.SplitHostPort(startServer(t, sshPub, "u"))
	port, _ := strconv.Atoi(portStr)
	dir := t.TempDir()
	m := NewManager(dir, &recorder{closed: make(chan string, 1)})
	m.SetDiagnostics(true)

	for _, reply := range [][]byte{[]byte("Welcome to the gateway\r\n"), {}} {
		fakeSubsystem.Store(&reply)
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
	gatewayStyleAuth.Store(true)
	defer gatewayStyleAuth.Store(false)
	t.Run("sftp-native", func(t *testing.T) { testSFTP(t, EngineNative) })
	t.Run("terminal-native", func(t *testing.T) { testEmbeddedSession(t, EngineNative) })
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("ssh not installed")
	}
	t.Run("sftp-openssh", func(t *testing.T) { testSFTP(t, EngineOpenSSH) })
	t.Run("terminal-openssh", func(t *testing.T) { testEmbeddedSession(t, EngineOpenSSH) })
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
