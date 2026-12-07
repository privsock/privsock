package main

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
	_, err = a.Connect(e.ID, 1280, 800, 100)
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
	res, err := a.Connect(e.ID, 1280, 800, 100)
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
