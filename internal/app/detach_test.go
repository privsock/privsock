package app

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/pam"
	"privsock/internal/sqldb"
	"privsock/internal/sshterm"
)

func detachShell(a *App) *fakeShell {
	ui := &fakeShell{viewers: map[string]func(){}, infos: map[string]ViewerInfo{}}
	a.start(ui)
	return ui
}

func (f *fakeShell) has(event string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.events, event)
}

// A terminal session detaches into its own window without reconnecting:
// the window fetches the recent output, closing it tells the main window,
// closing the session closes the window.
func TestDetachedTerminal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell")
	}
	a := newTestApp(t)
	ui := detachShell(a)
	err := a.ssh.Open("psql-1", sshterm.Params{Cols: 80, Rows: 24, Command: &sshterm.Command{Path: "sh", Args: []string{"-c", "printf 'ready\\n'; exec cat"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.SSHClose("psql-1") })

	var sb SSHScrollback
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if sb, err = a.SSHScrollback("psql-1"); err != nil {
			t.Fatal(err)
		}
		if data, _ := base64.StdEncoding.DecodeString(sb.Data); strings.Contains(string(data), "ready") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("scrollback %+v", sb)
		}
	}
	if sb.End < int64(len("ready")) {
		t.Fatalf("offset %d", sb.End)
	}

	if err := a.SessionDetach("ssh", "psql-1", "db — psql", "postgres", 900, 600); err != nil {
		t.Fatal(err)
	}
	if err := a.SessionDetach("ssh", "psql-1", "db — psql", "postgres", 900, 600); err != nil {
		t.Fatal(err)
	}
	ui.mu.Lock()
	info := ui.infos["psql-1"]
	if ui.opened != 1 || !slices.Equal(ui.focused, []string{"psql-1"}) || info.Kind != "ssh" || info.Protocol != "postgres" || info.Title != "db — psql" {
		t.Fatalf("opened %d, focused %v, info %+v", ui.opened, ui.focused, info)
	}
	ui.mu.Unlock()
	if got, err := a.ViewerInfo("psql-1"); err != nil || got != info {
		t.Fatalf("viewer info %+v %v", got, err)
	}
	if !a.FocusDetached("psql-1") || a.FocusDetached("other") {
		t.Fatal("FocusDetached")
	}

	// The window closes (re-attach): the main window is told.
	a.SessionAttach("psql-1")
	if !ui.has(`session:attached ["psql-1"]`) {
		t.Fatalf("events %v", ui.events)
	}
	if _, err := a.ViewerInfo("psql-1"); err == nil {
		t.Fatal("still detached")
	}

	// Closing the session closes its window.
	if err := a.SessionDetach("ssh", "psql-1", "x", "", 0, 0); err != nil {
		t.Fatal(err)
	}
	a.SSHClose("psql-1")
	ui.mu.Lock()
	open := len(ui.viewers)
	ui.mu.Unlock()
	if open != 0 {
		t.Fatal("window left open after the session closed")
	}
	if _, err := a.SSHScrollback("psql-1"); err == nil {
		t.Fatal("scrollback of a closed session")
	}

	// Only open sessions of a known kind detach.
	wantErr(t, a.SessionDetach("ssh", "nope", "x", "", 0, 0), i18n.T("ssh.session_closed_2"))
	wantErr(t, a.SessionDetach("db", "nope", "x", "", 0, 0), i18n.T("db.database_connection_closed"))
	wantErr(t, a.SessionDetach("sftp", "psql-1", "x", "", 0, 0), i18n.Tf("common.unsupported_protocol", "sftp"))
}

// The snapshot of a database tab's interface lives in memory while the tab
// moves between windows, and goes with the tab; a window attaches to the
// engine tab through DBInfo, without connecting again.
func TestDBTabState(t *testing.T) {
	a := newTestApp(t)
	ui := detachShell(a)

	if _, err := a.DBInfo("db-1"); err == nil {
		t.Fatal("info of a tab that is not connected")
	}
	if err := a.DBTabStateSet("db-1", `{"tabs":[]}`); err != nil {
		t.Fatal(err)
	}
	if got := a.DBTabStateGet("db-1"); got != `{"tabs":[]}` {
		t.Fatalf("state %q", got)
	}
	if err := a.DBTabStateSet("db-1", ""); err != nil || a.DBTabStateGet("db-1") != "" {
		t.Fatalf("state not cleared: %v", err)
	}
	if err := a.DBTabStateSet("db-1", strings.Repeat("x", maxDBTabState+1)); err == nil {
		t.Fatal("oversized state accepted")
	}

	// A connected tab (as DBOpen leaves it).
	want := sqldb.ServerInfo{Dialect: sqldb.DialectPostgres, Version: "17.2", CurrentUser: "alice", DefaultDatabase: "shop"}
	a.dbs.mu.Lock()
	a.dbs.tabs["db-1"], a.dbs.infos["db-1"] = a.pg, want
	a.dbs.mu.Unlock()
	if got, err := a.DBInfo("db-1"); err != nil || got != want {
		t.Fatalf("info %+v %v", got, err)
	}
	if err := a.DBTabStateSet("db-1", `{"current":"console:1"}`); err != nil {
		t.Fatal(err)
	}
	if err := a.SessionDetach("db", "db-1", "shop", "postgres", 1000, 700); err != nil {
		t.Fatal(err)
	}
	ui.mu.Lock()
	kind := ui.infos["db-1"].Kind
	ui.mu.Unlock()
	if kind != "db" {
		t.Fatalf("window kind %q", kind)
	}

	// The CLI asked from a detached window opens in the main window.
	a.DBOpenCLI("db-1", "shop")
	if !ui.has(`db:open-cli ["db-1","shop"]`) {
		t.Fatalf("events %v", ui.events)
	}

	// Closing the tab: disconnected, window closed, snapshot dropped.
	a.DBClose("db-1")
	if a.DBTabStateGet("db-1") != "" {
		t.Fatal("snapshot kept after close")
	}
	if _, err := a.DBInfo("db-1"); err == nil {
		t.Fatal("info kept after close")
	}
	if !ui.has(`session:attached ["db-1"]`) {
		t.Fatalf("events %v", ui.events)
	}
}

// The MFA caching secrets of the connection info dialog: per protocol,
// through the connection's tenant.
func TestConnectionMFASecrets(t *testing.T) {
	a, _ := withFakeDBCreds(t)
	ui := detachShell(a)
	useSecrets(t, fakeSecrets{password: "rdp-secret", key: "-----BEGIN KEY-----"})
	setAssets(a, "acme",
		pam.Asset{ID: "w1", Name: "win", Protocol: "rdp", Address: "10.0.0.1"},
		pam.Asset{ID: "l1", Name: "lin", Protocol: "ssh", Address: "10.0.0.2"},
		pam.Asset{ID: "p1", Name: "pg", Protocol: "postgres", Address: "10.0.0.3"},
		pam.Asset{ID: "m1", Name: "my", Protocol: "mysql", Address: "10.0.0.4"},
		pamAssetOracle(),
	)
	rdp, ssh, pgID, my, ora := pamConnectionID("acme", "w1"), pamConnectionID("acme", "l1"), pamConnectionID("acme", "p1"), pamConnectionID("acme", "m1"), pamConnectionID("acme", "ora-1")

	if p, err := a.ConnectionMFAPassword(rdp); err != nil || p != "rdp-secret" {
		t.Fatalf("RDP password %q %v", p, err)
	}
	_, err := a.ConnectionMFAPassword(ssh)
	wantErr(t, err, i18n.Tf("common.unsupported_protocol", "ssh"))

	for _, id := range []string{pgID, my} {
		if tok, err := a.ConnectionMFADBToken(id); err != nil || tok != "tok-secret" {
			t.Fatalf("database token of %s: %q %v", id, tok, err)
		}
	}
	_, err = a.ConnectionMFADBToken(ora)
	wantErr(t, err, i18n.Tf("common.unsupported_protocol", "oracle"))

	// The SSH key: nothing written when the dialog is canceled, 0600 otherwise.
	if path, err := a.SaveConnectionMFASSHKey(ssh); err != nil || path != "" {
		t.Fatalf("canceled save %q %v", path, err)
	}
	ui.save = filepath.Join(t.TempDir(), "key")
	path, err := a.SaveConnectionMFASSHKey(ssh)
	if err != nil || path != ui.save {
		t.Fatalf("save %q %v", path, err)
	}
	st, err := os.Stat(path)
	if b, _ := os.ReadFile(path); err != nil || string(b) != "-----BEGIN KEY-----" || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
		t.Fatalf("key file %q %v", b, err)
	}
	_, err = a.SaveConnectionMFASSHKey(rdp)
	wantErr(t, err, i18n.Tf("common.unsupported_protocol", "rdp"))
}

// "Don't ask again" of the close confirmation: saved, and every window told.
func TestSetConfirmCloseSession(t *testing.T) {
	a := newTestApp(t)
	ui := detachShell(a)
	if !a.GetSettings().ConfirmCloseSession {
		t.Fatal("asks by default")
	}
	if err := a.SetConfirmCloseSession(false); err != nil || a.GetSettings().ConfirmCloseSession {
		t.Fatalf("not saved: %v", err)
	}
	if !ui.has("settings:changed null") {
		t.Fatalf("events %v", ui.events)
	}
	if err := a.SetConfirmCloseSession(true); err != nil || !a.GetSettings().ConfirmCloseSession {
		t.Fatalf("not turned back on: %v", err)
	}
}

// Saving the settings tells every window (a detached terminal reloads its
// font and theme).
func TestSaveSettingsTellsWindows(t *testing.T) {
	a := newTestApp(t)
	ui := detachShell(a)
	s := a.GetSettings()
	s.TerminalFontSize = 17
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if !ui.has("settings:changed null") {
		t.Fatalf("events %v", ui.events)
	}
}

// The closing of a detached window only forgets that window: reported
// again late (after the session was detached again), it leaves the new
// window alone.
func TestDetachedWindowClosedLate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell")
	}
	a := newTestApp(t)
	ui := detachShell(a)
	if err := a.ssh.Open("term-1", sshterm.Params{Cols: 80, Rows: 24, Command: &sshterm.Command{Path: "sh", Args: []string{"-c", "exec cat"}}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.SSHClose("term-1") })
	if err := a.SessionDetach("ssh", "term-1", "T", "ssh", 800, 600); err != nil {
		t.Fatal(err)
	}
	ui.mu.Lock()
	first := ui.viewers["term-1"]
	ui.mu.Unlock()
	first() // the first window closes
	if err := a.SessionDetach("ssh", "term-1", "T", "ssh", 800, 600); err != nil {
		t.Fatal(err)
	}
	first() // its closing reported again
	if _, err := a.ViewerInfo("term-1"); err != nil {
		t.Fatal("the second window was forgotten")
	}
	ui.mu.Lock()
	defer ui.mu.Unlock()
	n := 0
	for _, e := range ui.events {
		if e == `session:attached ["term-1"]` {
			n++
		}
	}
	if ui.opened != 2 || n != 1 {
		t.Fatalf("opened %d windows, %d attached events (%v)", ui.opened, n, ui.events)
	}
}
