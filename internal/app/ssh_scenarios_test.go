package app

// SSH use cases through the bindings, against an SSH server of the test
// process standing for the PAM gateway (internal/testutil/sshtest): the
// native engine and the system's OpenSSH client, the gateway port, host key
// pinning, the external terminal.

import (
	"bytes"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"privsock/internal/i18n"
	"privsock/internal/pam"
	"privsock/internal/sshterm"
	"privsock/internal/store"
	"privsock/internal/testutil/sshtest"
)

// ---------------------------------------------------------------- helpers

// emitted is one event of the App.
type emitted struct {
	name string
	data []any
}

// eventLog records every event the App emits; hook (optional) sees each
// one as it is emitted.
type eventLog struct {
	mu      sync.Mutex
	events  []emitted
	hook    func(name string, data []any)
	changed chan struct{}
}

func recordEvents(a *App) *eventLog {
	l := &eventLog{changed: make(chan struct{})}
	a.onEmit = func(name string, data ...interface{}) {
		l.mu.Lock()
		l.events = append(l.events, emitted{name, data})
		hook := l.hook
		close(l.changed)
		l.changed = make(chan struct{})
		l.mu.Unlock()
		if hook != nil {
			hook(name, data)
		}
	}
	return l
}

func (l *eventLog) setHook(h func(name string, data []any)) {
	l.mu.Lock()
	l.hook = h
	l.mu.Unlock()
}

// named returns the payloads of the events called name.
func (l *eventLog) named(name string) [][]any {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out [][]any
	for _, e := range l.events {
		if e.name == name {
			out = append(out, e.data)
		}
	}
	return out
}

// wait waits until cond holds, re-checked at each event (10 s at most).
func (l *eventLog) wait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		l.mu.Lock()
		ch := l.changed
		l.mu.Unlock()
		if cond() {
			return
		}
		select {
		case <-ch:
		case <-timeout:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// stages lists the "connect:stage" events of a tab, a failure as "stage!".
func (l *eventLog) stages(tabID string) []string {
	var out []string
	for _, d := range l.named("connect:stage") {
		ev := d[0].(ConnectStage)
		if ev.TabID != tabID {
			continue
		}
		if ev.Error != "" {
			out = append(out, ev.Stage+"!")
		} else {
			out = append(out, ev.Stage)
		}
	}
	return out
}

// sshOutput is the output of a terminal tab ("ssh:data" decoded, in order)
// and the offsets the events carried.
func (l *eventLog) sshOutput(t *testing.T, tabID string) (string, []int64) {
	t.Helper()
	var out bytes.Buffer
	var ends []int64
	for _, d := range l.named("ssh:data") {
		if d[0].(string) != tabID {
			continue
		}
		b, err := base64.StdEncoding.DecodeString(d[1].(string))
		if err != nil {
			t.Fatal(err)
		}
		out.Write(b)
		ends = append(ends, d[2].(int64))
	}
	return out.String(), ends
}

// sshUser is the gateway user of the test target (sshTarget).
const sshUser = "alice@corp.test#acme@10.0.0.6"

// sshTarget signs in (offline PAM session) and creates an SSH entry whose
// MFA caching key is keyPEM; it returns the connection ID.
func sshTarget(t *testing.T, a *App, keyPEM []byte) string {
	t.Helper()
	fakeLogin(t, a)
	e, err := a.SaveEntry(store.Entry{Protocol: "ssh", Name: "Lin", Address: "10.0.0.6"})
	if err != nil {
		t.Fatal(err)
	}
	useSecrets(t, fakeSecrets{key: string(keyPEM)})
	return e.ID
}

// gatewayServer runs the SSH gateway of the tests: it accepts keyPEM's
// public key for the target's user, authenticating like the PAM gateway.
func gatewayServer(t *testing.T, pub ssh.PublicKey, o sshtest.Options) *sshtest.Server {
	t.Helper()
	o.User, o.ClientKeys = sshUser, []ssh.PublicKey{pub}
	if o.Auth == sshtest.AuthKey {
		o.Auth = sshtest.AuthGateway
	}
	if o.Greeting == "" {
		o.Greeting = "welcome\r\n"
	}
	return sshtest.Start(t, o)
}

// useSSHGateway makes host the tenants' SSH gateway, tried on ports in
// order (the port choice forgotten before and after).
func useSSHGateway(t *testing.T, host string, ports ...int) {
	t.Helper()
	oldHost, oldPorts := sshGatewayHost, sshGatewayPorts
	sshGatewayHost = func(*pam.Claims) string { return host }
	sshGatewayPorts = ports
	sshterm.ForgetGatewayPort(host, ports...)
	t.Cleanup(func() {
		sshterm.ForgetGatewayPort(host, ports...)
		sshGatewayHost, sshGatewayPorts = oldHost, oldPorts
	})
}

// useEngine selects the embedded SSH engine. OpenSSH (skipped without it)
// runs through a wrapper reading no configuration file (-F none): neither
// the developer's ~/.ssh/config nor the system's.
func useEngine(t *testing.T, a *App, engine string) {
	t.Helper()
	s := a.GetSettings()
	s.SSHEngine, s.SSHPath = engine, ""
	if engine == sshterm.EngineOpenSSH {
		s.SSHPath = hermeticSSH(t)
	}
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
}

// hermeticSSH is a wrapper running the system's ssh with -F none.
func hermeticSSH(t *testing.T) string {
	t.Helper()
	real, err := exec.LookPath("ssh")
	if err != nil {
		t.Skip("ssh not installed")
	}
	if runtime.GOOS == "windows" {
		t.Skip("shell script as the ssh client")
	}
	p := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexec '"+real+"' -F none \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

var engines = []string{sshterm.EngineNative, sshterm.EngineOpenSSH}

// ---------------------------------------------------------------- terminal

// An embedded terminal from start to close, with each engine: the stages,
// the output events (base64, offsets), the input reaching the shell, the
// size changes, the scrollback of a detached window, the close event.
func TestSSHStartScenario(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) { testSSHStart(t, engine) })
	}
}

func testSSHStart(t *testing.T, engine string) {
	a := newTestApp(t)
	useEngine(t, a, engine)
	keyPEM, pub := sshtest.NewClientKey(t)
	id := sshTarget(t, a, keyPEM)
	srv := gatewayServer(t, pub, sshtest.Options{})
	fallback := sshtest.ClosedPort(t)
	useSSHGateway(t, "127.0.0.1", srv.Port, fallback)
	log := recordEvents(a)

	if err := a.SSHStart("ssh-1", id, 80, 24); err != nil {
		t.Fatal(err)
	}
	want := []string{"credentials", "gateway", "session", "done"}
	if engine == sshterm.EngineOpenSSH {
		want = []string{"credentials", "gateway", "done"} // done at its first output
	}
	log.wait(t, "the stages", func() bool { return len(log.stages("ssh-1")) == len(want) })
	if got := log.stages("ssh-1"); !slices.Equal(got, want) {
		t.Fatalf("stages %v, want %v", got, want)
	}
	// The main port answered: kept, the fallback never tried.
	if got := sshterm.KnownGatewayPort("127.0.0.1", srv.Port, fallback); got != srv.Port {
		t.Fatalf("port %d", got)
	}
	srv.WaitFor(t, "the shell", func() bool { return srv.Shells() == 1 })
	if p := srv.Ptys(); len(p) != 1 || p[0].Cols != 80 || p[0].Rows != 24 {
		t.Fatalf("pty %+v", p)
	}

	if err := a.SSHResize("ssh-1", 132, 43); err != nil {
		t.Fatal(err)
	}
	srv.WaitFor(t, "the window change", func() bool { return slices.Contains(srv.Resizes(), sshtest.Size{Cols: 132, Rows: 43}) })
	if err := a.SSHWrite("ssh-1", "ls -la"); err != nil {
		t.Fatal(err)
	}
	srv.WaitFor(t, "the input", func() bool { return strings.Contains(srv.Input(), "ls -la") })
	log.wait(t, "the echo", func() bool {
		out, _ := log.sshOutput(t, "ssh-1")
		return strings.Contains(out, "welcome") && strings.Contains(out, "ls -la")
	})

	// The offsets: each event's end is the output's length so far.
	sb, err := a.SSHScrollback("ssh-1")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := base64.StdEncoding.DecodeString(sb.Data)
	out, ends := log.sshOutput(t, "ssh-1")
	var total int64
	chunks := log.named("ssh:data")
	for i, d := range chunks {
		b, _ := base64.StdEncoding.DecodeString(d[1].(string))
		total += int64(len(b))
		if ends[i] != total {
			t.Fatalf("event %d ends at %d, want %d", i, ends[i], total)
		}
	}
	if sb.End < int64(len(data)) || !strings.HasPrefix(out, string(data)) || int64(len(data)) != sb.End {
		t.Fatalf("scrollback %q (end %d), output %q", data, sb.End, out)
	}

	a.SSHClose("ssh-1")
	closed := log.named("ssh:closed")
	if len(closed) != 1 || closed[0][0] != "ssh-1" {
		t.Fatalf("closed events %v", closed)
	}
	if _, err := a.SSHScrollback("ssh-1"); err == nil {
		t.Fatal("scrollback of a closed session")
	}
	if err := a.SSHWrite("ssh-1", "x"); err == nil {
		t.Fatal("write to a closed session")
	}
	// Closed by the user: the port stays chosen.
	if got := sshterm.KnownGatewayPort("127.0.0.1", srv.Port, fallback); got != srv.Port {
		t.Fatalf("port forgotten after a close: %d", got)
	}
}

// The shell ending by itself: "ssh:closed" with its exit status.
func TestSSHSessionEndsByItself(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) {
			a := newTestApp(t)
			useEngine(t, a, engine)
			keyPEM, pub := sshtest.NewClientKey(t)
			id := sshTarget(t, a, keyPEM)
			srv := gatewayServer(t, pub, sshtest.Options{ExitStatus: 3})
			useSSHGateway(t, "127.0.0.1", srv.Port)
			log := recordEvents(a)
			if err := a.SSHStart("ssh-1", id, 80, 24); err != nil {
				t.Fatal(err)
			}
			srv.WaitFor(t, "the shell", func() bool { return srv.Shells() == 1 })
			if err := a.SSHWrite("ssh-1", "exit\r"); err != nil {
				t.Fatal(err)
			}
			log.wait(t, "the end", func() bool { return len(log.named("ssh:closed")) == 1 })
			if reason := log.named("ssh:closed")[0][1].(string); reason != i18n.Tf("ssh.session_ended_code", 3) {
				t.Fatalf("reason %q", reason)
			}
			if a.ssh.Alive("ssh-1") {
				t.Fatal("session still registered")
			}
		})
	}
}

// Port 22 closed (blocked by the network): the session goes to 443 and the
// connection info shows it (ports: a closed one, then the server's).
func TestSSHGatewayFallbackPort(t *testing.T) {
	a := newTestApp(t)
	useEngine(t, a, sshterm.EngineNative)
	keyPEM, pub := sshtest.NewClientKey(t)
	id := sshTarget(t, a, keyPEM)
	srv := gatewayServer(t, pub, sshtest.Options{})
	main := sshtest.ClosedPort(t)
	useSSHGateway(t, "127.0.0.1", main, srv.Port)

	info, err := a.GetConnectionInfo(id)
	if err != nil || info.Port != main {
		t.Fatalf("info before any session %+v %v", info, err)
	}
	if err := a.SSHStart("ssh-1", id, 80, 24); err != nil {
		t.Fatal(err)
	}
	defer a.SSHClose("ssh-1")
	srv.WaitFor(t, "the shell", func() bool { return srv.Shells() == 1 })
	info, err = a.GetConnectionInfo(id)
	want := "ssh -p " + strconv.Itoa(srv.Port) + " '" + sshUser + "'@127.0.0.1"
	if err != nil || info.Port != srv.Port || info.Command != want {
		t.Fatalf("info %+v %v, want %q", info, err, want)
	}
}

// A session failing once the port was chosen (the key refused) forgets the
// port: the next attempt probes again.
func TestSSHFailureForgetsPort(t *testing.T) {
	a := newTestApp(t)
	useEngine(t, a, sshterm.EngineNative)
	keyPEM, pub := sshtest.NewClientKey(t)
	id := sshTarget(t, a, keyPEM)
	srv := gatewayServer(t, pub, sshtest.Options{Auth: sshtest.AuthRefuse})
	main := sshtest.ClosedPort(t)
	useSSHGateway(t, "127.0.0.1", main, srv.Port)
	log := recordEvents(a)

	err := a.SSHStart("ssh-1", id, 80, 24)
	wantErr(t, err, "127.0.0.1:"+strconv.Itoa(srv.Port))
	if got := log.stages("ssh-1"); !slices.Equal(got, []string{"credentials", "gateway", "gateway!"}) {
		t.Fatalf("stages %v", got)
	}
	if got := sshterm.KnownGatewayPort("127.0.0.1", main, srv.Port); got != main {
		t.Fatalf("port %d kept after the failure", got)
	}
	if a.ssh.Alive("ssh-1") {
		t.Fatal("failed session registered")
	}
	// The SFTP tab of the same target: the same.
	before := srv.Connections()
	_, err = a.SFTPOpen("sftp-1", id)
	wantErr(t, err, "127.0.0.1:"+strconv.Itoa(srv.Port))
	if srv.Connections() != before+2 { // the probe, the session
		t.Fatalf("%d connections, want the port probed again", srv.Connections()-before)
	}
	if got := sshterm.KnownGatewayPort("127.0.0.1", main, srv.Port); got != main {
		t.Fatalf("port %d kept after the SFTP failure", got)
	}
}

// ---------------------------------------------------------------- host keys

// The gateway's host key is pinned on first use, per port; a changed key
// blocks the connection, with each engine.
func TestSSHHostKeyPinning(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) { testHostKeyPinning(t, engine) })
	}
}

func testHostKeyPinning(t *testing.T, engine string) {
	a := newTestApp(t)
	useEngine(t, a, engine)
	keyPEM, pub := sshtest.NewClientKey(t)
	id := sshTarget(t, a, keyPEM)
	first := sshtest.NewHostKey(t, "ed25519")
	srv := gatewayServer(t, pub, sshtest.Options{HostKeys: []ssh.Signer{first}})
	other := gatewayServer(t, pub, sshtest.Options{HostKeys: []ssh.Signer{first}})
	knownHosts := filepath.Join(a.dataDir, "known_hosts")
	log := recordEvents(a)

	start := func(tab string, srv *sshtest.Server) {
		t.Helper()
		useSSHGateway(t, "127.0.0.1", srv.Port)
		shells := srv.Shells()
		if err := a.SSHStart(tab, id, 80, 24); err != nil {
			t.Fatal(err)
		}
		log.wait(t, tab+" done", func() bool { return slices.Contains(log.stages(tab), "done") })
		srv.WaitFor(t, tab+" shell", func() bool { return srv.Shells() == shells+1 })
		a.SSHClose(tab)
	}
	lines := func() []string {
		t.Helper()
		b, err := os.ReadFile(knownHosts)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	pinned := func(port int) string {
		return "[127.0.0.1]:" + strconv.Itoa(port) + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(first.PublicKey())))
	}

	start("ssh-1", srv) // first use: recorded
	if got := lines(); len(got) != 1 || got[0] != pinned(srv.Port) {
		t.Fatalf("known_hosts %q, want %q", got, pinned(srv.Port))
	}
	start("ssh-2", srv) // pinned: accepted, not recorded again
	start("ssh-3", other)
	if got := lines(); !slices.Equal(got, []string{pinned(srv.Port), pinned(other.Port)}) {
		t.Fatalf("known_hosts %q", got)
	}

	// The gateway's key changes: refused.
	srv.SetHostKeys(sshtest.NewHostKey(t, "ed25519"))
	useSSHGateway(t, "127.0.0.1", srv.Port)
	err := a.SSHStart("ssh-4", id, 80, 24)
	if engine == sshterm.EngineNative {
		wantErr(t, err, i18n.Tf("ssh.host_key_has_changed", "127.0.0.1:"+strconv.Itoa(srv.Port), knownHosts))
	} else {
		// OpenSSH refuses inside the session: its message in the terminal,
		// then the end of a failed connection.
		if err != nil {
			t.Fatal(err)
		}
		log.wait(t, "the refusal", func() bool { return len(log.named("ssh:closed")) == 4 })
		if out, _ := log.sshOutput(t, "ssh-4"); !strings.Contains(out, "REMOTE HOST IDENTIFICATION HAS CHANGED") {
			t.Fatalf("output %q", out)
		}
		if reason := log.named("ssh:closed")[3][1]; reason != i18n.T("ssh.ssh_connection_failed_code") {
			t.Fatalf("reason %q", reason)
		}
	}
	if srv.Shells() != 2 || srv.Connections() != 3 {
		t.Fatalf("%d shells, %d connections: the changed key reached a shell", srv.Shells(), srv.Connections())
	}
	if got := lines(); len(got) != 2 {
		t.Fatalf("known_hosts changed: %q", got)
	}
}

// ---------------------------------------------------------------- external terminal

// fakeTerminal is a terminal command template whose program writes the
// arguments it gets (one per line) to a file; it returns the template and
// the file.
func fakeTerminal(t *testing.T) (template, argsFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script as the terminal")
	}
	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	script := filepath.Join(dir, "term")
	body := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > '" + argsFile + ".tmp'\nmv '" + argsFile + ".tmp' '" + argsFile + "'\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return "'" + script + "' --title {title} {ssh}", argsFile
}

// terminalArgs waits for the fake terminal's arguments.
func terminalArgs(t *testing.T, argsFile string) []string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if b, err := os.ReadFile(argsFile); err == nil {
			return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
		}
		if time.Now().After(deadline) {
			t.Fatal("the terminal did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// useExternalTerminal switches SSH connections to the external terminal.
func useExternalTerminal(t *testing.T, a *App, template string) {
	t.Helper()
	s := a.GetSettings()
	s.SSHMode, s.SSHTerminal, s.SSHPath = "external", template, "/usr/bin/ssh"
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
}

// argAfter is the argument following flag (with the value wanted, when
// several).
func argAfter(args []string, flag, value string) (string, bool) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && (value == "" || args[i+1] == value) {
			return args[i+1], true
		}
	}
	return "", false
}

// The external terminal: the ssh command line built for the gateway port
// found, the key in a private file removed when the application quits.
func TestExternalTerminal(t *testing.T) {
	a := newTestApp(t)
	keyPEM, pub := sshtest.NewClientKey(t)
	id := sshTarget(t, a, keyPEM)
	srv := gatewayServer(t, pub, sshtest.Options{})
	main := sshtest.ClosedPort(t)
	useSSHGateway(t, "127.0.0.1", main, srv.Port)
	template, argsFile := fakeTerminal(t)
	useExternalTerminal(t, a, template)
	log := recordEvents(a)

	res, err := a.ConnectTo(id, "", 0, 0, 100)
	if err != nil || res.Action != "ssh-external" || res.Name != "Lin" {
		t.Fatalf("connect %+v %v", res, err)
	}
	if got := log.stages(""); !slices.Equal(got, []string{"credentials", "gateway", "done"}) {
		t.Fatalf("stages %v", got)
	}
	args := terminalArgs(t, argsFile)
	if args[0] != "--title" || args[1] != "Lin" || args[2] != "/usr/bin/ssh" || args[len(args)-1] != sshUser+"@127.0.0.1" {
		t.Fatalf("terminal arguments %q", args)
	}
	if p, ok := argAfter(args, "-p", ""); !ok || p != strconv.Itoa(srv.Port) {
		t.Fatalf("port %q in %q", p, args)
	}
	if slices.ContainsFunc(args, func(s string) bool { return strings.HasPrefix(s, "ProxyCommand") }) {
		t.Fatalf("ProxyCommand without a proxy: %q", args)
	}
	key, ok := argAfter(args, "-i", "")
	if !ok {
		t.Fatalf("no key in %q", args)
	}
	info, err := os.Stat(key)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("key file %v %v", info, err)
	}
	if b, _ := os.ReadFile(key); !bytes.Equal(b, keyPEM) {
		t.Fatal("key file content differs")
	}
	if _, ok := a.store.LastUsed(id); !ok {
		t.Fatal("not recorded as recent")
	}
	a.shutdown() // quitting removes it (before its 2 minutes)
	if _, err := os.Stat(key); !os.IsNotExist(err) {
		t.Fatalf("key file left after quitting: %v", err)
	}
}

// A terminal that cannot start: the error, and no key file left behind.
func TestExternalTerminalFails(t *testing.T) {
	a := newTestApp(t)
	keyPEM, pub := sshtest.NewClientKey(t)
	id := sshTarget(t, a, keyPEM)
	srv := gatewayServer(t, pub, sshtest.Options{})
	useSSHGateway(t, "127.0.0.1", srv.Port)
	keys := func() []string {
		l, _ := filepath.Glob(filepath.Join(os.TempDir(), "pam_ssh_key_*"))
		return l
	}
	before := keys()
	log := recordEvents(a)
	useExternalTerminal(t, a, filepath.Join(t.TempDir(), "no-such-terminal")+" {ssh}")
	if _, err := a.ConnectTo(id, "", 0, 0, 100); err == nil {
		t.Fatal("connected without a terminal")
	}
	if got := log.stages(""); !slices.Equal(got, []string{"credentials", "gateway", "gateway!"}) {
		t.Fatalf("stages %v", got)
	}
	if after := keys(); len(after) > len(before) {
		t.Fatalf("key files left: %v (before %v)", after, before)
	}
	// A template without {ssh} is refused.
	useExternalTerminal(t, a, "xterm -e")
	_, err := a.ConnectTo(id, "", 0, 0, 100)
	wantErr(t, err, i18n.T("launch.terminal_command_without_ssh"))
	if after := keys(); len(after) > len(before) {
		t.Fatalf("key files left: %v (before %v)", after, before)
	}
}
