package app

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"privsock/internal/mysql/mysqltest"
	"privsock/internal/pam"
	"privsock/internal/store"
)

// stageLog records the "connect:stage" events as "tab|connection|stage[|error]".
type stageLog struct {
	mu     sync.Mutex
	events []ConnectStage
}

func recordStages(a *App) *stageLog {
	l := &stageLog{}
	a.onEmit = func(name string, data ...interface{}) {
		if name != "connect:stage" {
			return
		}
		l.mu.Lock()
		l.events = append(l.events, data[0].(ConnectStage))
		l.mu.Unlock()
	}
	return l
}

// stages lists the stages, a failure as "stage!".
func (l *stageLog) stages() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, e := range l.events {
		if e.Error != "" {
			out = append(out, e.Stage+"!")
		} else {
			out = append(out, e.Stage)
		}
	}
	return out
}

func (l *stageLog) all() []ConnectStage {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]ConnectStage(nil), l.events...)
}

func (l *stageLog) want(t *testing.T, want ...string) {
	t.Helper()
	if got := l.stages(); !slices.Equal(got, want) {
		t.Fatalf("stages %v, want %v (%+v)", got, want, l.all())
	}
}

// fakeSecrets is the MFA caching secrets of the tests.
type fakeSecrets struct {
	password, key string
	err           error
}

func (f fakeSecrets) MFACachingPassword() (string, error) { return f.password, f.err }
func (f fakeSecrets) MFACachingSSHKey() (string, error)   { return f.key, f.err }

func useSecrets(t *testing.T, f fakeSecrets) {
	old := pamSecrets
	pamSecrets = func(*pam.Client) secretSource { return f }
	t.Cleanup(func() { pamSecrets = old })
}

// The stage reporter keeps the order: a stage passed, or anything after the
// end, is not reported again; a failure goes with the stage reached.
func TestStageReporter(t *testing.T) {
	a := newTestApp(t)
	log := recordStages(a)
	st := a.stages("", "c1")
	st.stage(stageCredentials)
	st.stage(stageCredentials)
	st.setTab("tab-1")
	st.stage(stageGateway)
	st.stage(stageCredentials)
	st.fail(errors.New("refused"))
	st.stage(stageDone)
	st.fail(errors.New("again"))
	log.want(t, "credentials", "gateway", "gateway!")
	ev := log.all()
	if ev[0].TabID != "" || ev[1].TabID != "tab-1" || ev[2].ConnectionID != "c1" || ev[2].Error != "refused" {
		t.Fatalf("events %+v", ev)
	}
	// A failure before any stage: the first one.
	log = recordStages(a)
	a.stages("tab-2", "c2").fail(errors.New("no session"))
	log.want(t, "credentials!")
}

// RDP (external client: no embedded engine in the tests): credentials, the
// gateway when the client starts, done once it runs; a refused secret fails
// at the credentials stage.
func TestConnectStagesRDP(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script as the FreeRDP client")
	}
	a := newTestApp(t)
	fakeLogin(t, a)
	e, err := a.SaveEntry(store.Entry{Protocol: "rdp", Name: "Win", Address: "win1.corp.test"})
	if err != nil {
		t.Fatal(err)
	}

	log := recordStages(a)
	useSecrets(t, fakeSecrets{err: errors.New("platform down")})
	_, err = a.ConnectTo(e.ID, "", 1280, 800, 100)
	wantErr(t, err, "platform down")
	log.want(t, "credentials", "credentials!")
	if ev := log.all(); ev[1].ConnectionID != e.ID || !strings.Contains(ev[1].Error, "platform down") {
		t.Fatalf("events %+v", ev)
	}

	client := filepath.Join(t.TempDir(), "sdl-freerdp")
	if err := os.WriteFile(client, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := a.GetSettings()
	s.RDPClient, s.FreeRDPPath = "external", client
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	log = recordStages(a)
	useSecrets(t, fakeSecrets{password: "secret"})
	res, err := a.ConnectTo(e.ID, "", 1280, 800, 100)
	if err != nil || res.Action != "rdp" {
		t.Fatalf("connect %+v %v", res, err)
	}
	log.want(t, "credentials", "gateway", "done")
}

// SSH and SFTP tabs: the stages carry the tab and the connection; a refused
// key fails at the credentials stage.
func TestConnectStagesSSHAndSFTP(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	e, err := a.SaveEntry(store.Entry{Protocol: "ssh", Name: "Lin", Address: "10.0.0.6"})
	if err != nil {
		t.Fatal(err)
	}
	useSecrets(t, fakeSecrets{err: errors.New("no key")})

	log := recordStages(a)
	wantErr(t, a.SSHStart("ssh-1", e.ID, 80, 24), "no key")
	log.want(t, "credentials", "credentials!")
	for _, ev := range log.all() {
		if ev.TabID != "ssh-1" || ev.ConnectionID != e.ID {
			t.Fatalf("event %+v", ev)
		}
	}

	log = recordStages(a)
	_, err = a.SFTPOpen("sftp-1", e.ID)
	wantErr(t, err, "no key")
	log.want(t, "credentials", "credentials!")
	if ev := log.all(); ev[0].TabID != "sftp-1" {
		t.Fatalf("events %+v", ev)
	}

	// Unknown connection: reported on the first stage too.
	log = recordStages(a)
	if err := a.SSHStart("ssh-2", "nope", 80, 24); err == nil {
		t.Fatal("started an unknown connection")
	}
	log.want(t, "credentials!")
}

// Database tabs on the development connection: credentials, the proxy, the
// session once it is reached (PostgreSQL: TCP and TLS up), done; MySQL does
// not report the session stage; an unreachable server fails at the gateway.
func TestConnectStagesDB(t *testing.T) {
	a := newTestApp(t)
	addr, err := mysqltest.Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(addr)
	t.Setenv("PRIVSOCK_DB_DEV", "dialect=mysql host="+host+" port="+port+" user=root")
	log := recordStages(a)
	if _, err := a.DBOpen("my", DevDBConnection); err != nil {
		t.Fatal(err)
	}
	log.want(t, "credentials", "gateway", "done")
	if ev := log.all(); ev[0].TabID != "my" || ev[0].ConnectionID != DevDBConnection {
		t.Fatalf("events %+v", ev)
	}
	a.DBClose("my")

	t.Setenv("PRIVSOCK_DB_DEV", fmt.Sprintf("host=127.0.0.1 port=%d user=postgres sslmode=disable", freePort(t)))
	log = recordStages(a)
	if _, err := a.DBOpen("pg", DevDBConnection); err == nil {
		t.Fatal("connected to a closed port")
	}
	log.want(t, "credentials", "gateway", "gateway!")

	devDB(t, "postgres") // skipped without the embedded PostgreSQL
	log = recordStages(a)
	if _, err := a.DBOpen("pg", DevDBConnection); err != nil {
		t.Fatal(err)
	}
	log.want(t, "credentials", "gateway", "session", "done")
	// Later connections of the tab report nothing.
	if _, err := a.DBDatabases("pg"); err != nil {
		t.Fatal(err)
	}
	log.want(t, "credentials", "gateway", "session", "done")
	a.DBClose("pg")
}

// ---------------------------------------------------------------- tab closed while connecting

// closeAtStage records the stages and closes the tab (with close) when its
// attempt reports stage s.
func closeAtStage(a *App, tabID, s string, close func(string)) *stageLog {
	l := &stageLog{}
	var once sync.Once
	a.onEmit = func(name string, data ...interface{}) {
		if name != "connect:stage" {
			return
		}
		ev := data[0].(ConnectStage)
		l.mu.Lock()
		l.events = append(l.events, ev)
		l.mu.Unlock()
		if ev.TabID == tabID && ev.Stage == s {
			once.Do(func() { close(tabID) })
		}
	}
	return l
}

func wantTabClosed(t *testing.T, err error) {
	t.Helper()
	if !errors.As(err, new(tabClosedError)) {
		t.Fatalf("error %v, want the tab closed while connecting", err)
	}
}

// fakeGatewayPort answers port 22 for the SSH gateway without probing it
// and returns the gateways whose port was forgotten so far.
func fakeGatewayPort(t *testing.T) func() []string {
	var mu sync.Mutex
	var forgotten []string
	oldPort, oldForget := sshGatewayPort, forgetSSHGatewayPort
	sshGatewayPort = func(string) (int, error) { return 22, nil }
	forgetSSHGatewayPort = func(g string) {
		mu.Lock()
		forgotten = append(forgotten, g)
		mu.Unlock()
	}
	t.Cleanup(func() { sshGatewayPort, forgetSSHGatewayPort = oldPort, oldForget })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(forgotten)
	}
}

// useSSHClient makes script the OpenSSH client of the embedded sessions.
func useSSHClient(t *testing.T, a *App, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script as the ssh client")
	}
	p := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s := a.GetSettings()
	s.SSHEngine, s.SSHPath = "openssh", p
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
}

func sshEntry(t *testing.T, a *App) string {
	t.Helper()
	fakeLogin(t, a)
	e, err := a.SaveEntry(store.Entry{Protocol: "ssh", Name: "Lin", Address: "10.0.0.6"})
	if err != nil {
		t.Fatal(err)
	}
	useSecrets(t, fakeSecrets{key: "-----BEGIN KEY-----"})
	return e.ID
}

// A database tab closed while it connects (DBClose finds no engine yet: the
// MySQL one here) is disconnected once connected, without a failure
// reported; PostgreSQL closed during the engine's Open too.
func TestCloseWhileOpeningDB(t *testing.T) {
	a := newTestApp(t)
	addr, err := mysqltest.Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(addr)
	t.Setenv("PRIVSOCK_DB_DEV", "dialect=mysql host="+host+" port="+port+" user=root")
	log := closeAtStage(a, "my", stageGateway, a.DBClose)
	_, err = a.DBOpen("my", DevDBConnection)
	wantTabClosed(t, err)
	log.want(t, "credentials", "gateway")
	if a.dbOpen("my") {
		t.Fatal("closed tab registered")
	}
	if _, err := a.my.Databases("my"); err == nil {
		t.Fatal("closed tab still connected")
	}
	// The next tab is not affected.
	a.onEmit = nil
	if _, err := a.DBOpen("my-2", DevDBConnection); err != nil {
		t.Fatal(err)
	}
	a.DBClose("my-2")

	devDB(t, "postgres") // skipped without the embedded PostgreSQL
	log = closeAtStage(a, "pg", stageSession, a.DBClose)
	_, err = a.DBOpen("pg", DevDBConnection)
	wantTabClosed(t, err)
	log.want(t, "credentials", "gateway", "session")
	if a.dbOpen("pg") {
		t.Fatal("closed tab registered")
	}
	if _, err := a.pg.Databases("pg"); err == nil {
		t.Fatal("closed tab still connected")
	}
}

// An SSH tab closed while its key comes or the gateway is probed (SSHClose
// finds no session yet) gets no session.
func TestCloseWhileOpeningSSH(t *testing.T) {
	a := newTestApp(t)
	id := sshEntry(t, a)
	useSSHClient(t, a, "#!/bin/sh\nexec sleep 30\n")
	fakeGatewayPort(t)
	log := closeAtStage(a, "ssh-1", stageGateway, a.SSHClose)
	wantTabClosed(t, a.SSHStart("ssh-1", id, 80, 24))
	log.want(t, "credentials", "gateway")
	if a.ssh.Alive("ssh-1") {
		a.ssh.Close("ssh-1")
		t.Fatal("closed tab got a session")
	}
	a.onEmit = nil
	if err := a.SSHStart("ssh-2", id, 80, 24); err != nil {
		t.Fatal(err)
	}
	if !a.ssh.Alive("ssh-2") {
		t.Fatal("session not open")
	}
	a.SSHClose("ssh-2")
}

// The command-line client of a database tab closed while its credentials
// come gets no session either.
func TestCloseWhileOpeningCLI(t *testing.T) {
	a, fake := withFakeDBCreds(t)
	e, err := a.SaveEntry(store.Entry{Protocol: "postgres", Name: "db", Address: "db.corp.test", TargetUser: "app"})
	if err != nil {
		t.Fatal(err)
	}
	dbCredentials = func(*pam.Client) dbCredentialSource {
		return closingCreds{fake, func() { a.SSHClose("cli-1") }}
	}
	wantTabClosed(t, a.DBPsqlStart("cli-1", e.ID, "", 80, 24))
	if a.ssh.Alive("cli-1") {
		a.ssh.Close("cli-1")
		t.Fatal("closed tab got a session")
	}
}

// closingCreds closes a tab when the database token is asked.
type closingCreds struct {
	*fakeDBCreds
	close func()
}

func (c closingCreds) MFACachingDBPassword() (string, error) {
	c.close()
	return c.fakeDBCreds.MFACachingDBPassword()
}

// sftpServer is the system's SFTP server program (skips without one).
func sftpServer(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"/usr/libexec/sftp-server", "/usr/lib/openssh/sftp-server", "/usr/lib/ssh/sftp-server", "/usr/libexec/openssh/sftp-server"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	t.Skip("no sftp-server")
	return ""
}

// An SFTP tab closed while it connects (before the session, or while the
// SFTP handshake runs: SFTPClose finds no tab yet) keeps no session.
func TestCloseWhileOpeningSFTP(t *testing.T) {
	a := newTestApp(t)
	id := sshEntry(t, a)
	// The "ssh" client starts the SFTP server on its standard input / output.
	useSSHClient(t, a, "#!/bin/sh\nexec "+sftpServer(t)+"\n")
	fakeGatewayPort(t)
	for i, s := range []string{stageGateway, stageDone} {
		tab := fmt.Sprintf("sftp-%d", i)
		closeAtStage(a, tab, s, a.SFTPClose)
		_, err := a.SFTPOpen(tab, id)
		wantTabClosed(t, err)
		if _, err := a.sftpTab(tab); err == nil {
			a.SFTPClose(tab)
			t.Fatalf("tab closed at %s registered", s)
		}
	}
	a.onEmit = nil
	if _, err := a.SFTPOpen("sftp-open", id); err != nil {
		t.Fatal(err)
	}
	if _, err := a.FilesList("sftp-open", "remote", ""); err != nil {
		t.Fatal(err)
	}
	a.SFTPClose("sftp-open")
}

// OpenSSH reports a failed connection (exit status 255) as the end of a
// session that opened: the gateway's port is forgotten then (the next
// session probes the ports again), not when the user closes the session nor
// when it ends normally.
func TestSSHGatewayPortForgottenOnOpenSSHFailure(t *testing.T) {
	a := newTestApp(t)
	id := sshEntry(t, a)
	forgotten := fakeGatewayPort(t)
	closed := make(chan string, 4)
	a.onEmit = func(name string, data ...interface{}) {
		if name == "ssh:closed" {
			closed <- data[0].(string)
		}
	}
	waitClosed := func(tab string) {
		t.Helper()
		select {
		case got := <-closed:
			if got != tab {
				t.Fatalf("closed %s, want %s", got, tab)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s did not end", tab)
		}
	}

	useSSHClient(t, a, "#!/bin/sh\necho 'Connection closed by 203.0.113.1 port 22' >&2\nexit 255\n")
	if err := a.SSHStart("ssh-1", id, 80, 24); err != nil {
		t.Fatal(err)
	}
	waitClosed("ssh-1")
	if got := forgotten(); len(got) != 1 || got[0] != "acme.ssh.example.test" {
		t.Fatalf("forgotten %v", got)
	}

	useSSHClient(t, a, "#!/bin/sh\nexit 0\n")
	if err := a.SSHStart("ssh-2", id, 80, 24); err != nil {
		t.Fatal(err)
	}
	waitClosed("ssh-2")
	useSSHClient(t, a, "#!/bin/sh\nexec sleep 30\n")
	if err := a.SSHStart("ssh-3", id, 80, 24); err != nil {
		t.Fatal(err)
	}
	a.SSHClose("ssh-3")
	waitClosed("ssh-3")
	if got := forgotten(); len(got) != 1 {
		t.Fatalf("forgotten %v", got)
	}
}
