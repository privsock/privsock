package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"pam-desktop-manager/internal/pg"
	"pam-desktop-manager/internal/sshterm"
)

func fileSize(t *testing.T, p string) int64 {
	t.Helper()
	fi, err := os.Stat(p)
	if os.IsNotExist(err) {
		return -1
	}
	if err != nil {
		t.Fatal(err)
	}
	return fi.Size()
}

func setDiagnostics(t *testing.T, a *App, on bool) {
	t.Helper()
	s := a.GetSettings()
	s.Diagnostics = on
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
}

// dbRoundTrip opens and closes a database tab on the development server.
func dbRoundTrip(t *testing.T, a *App, tab string) {
	t.Helper()
	if _, err := a.DBOpen(tab, DevDBConnection); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DBDatabases(tab); err != nil {
		t.Fatal(err)
	}
	a.DBClose(tab)
}

func TestDiagnosticLogs(t *testing.T) {
	a := newTestApp(t)
	devDB(t, "postgres")
	rdpLog := filepath.Join(a.dataDir, rdpTraceName)
	dbLog := filepath.Join(a.dataDir, dbTraceName)
	sftpLog := filepath.Join(a.dataDir, sshterm.SFTPLogName)

	// Disabled by default: nothing is written.
	if a.GetSettings().Diagnostics {
		t.Fatal("diagnostics enabled by default")
	}
	dbRoundTrip(t, a, "d1")
	for _, f := range a.logFiles() {
		if fileSize(t, f) != -1 {
			t.Fatalf("%s written while diagnostics are disabled", filepath.Base(f))
		}
	}
	if pg.Trace != nil {
		t.Fatal("database trace installed while disabled")
	}

	// Enabled: the RDP trace is opened, the database connections are traced.
	setDiagnostics(t, a, true)
	if fileSize(t, rdpLog) != 0 {
		t.Fatal("rdp-trace.log not created when enabling diagnostics")
	}
	dbRoundTrip(t, a, "d2")
	raw, err := os.ReadFile(dbLog)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "pg 127.0.0.1 ") {
		t.Fatalf("connection stages not traced:\n%s", raw)
	}
	if strings.Contains(string(raw), pgPassword) {
		t.Fatal("the database password was written to db-trace.log")
	}

	// Disabled again: the trace stops growing.
	setDiagnostics(t, a, false)
	size := fileSize(t, dbLog)
	dbRoundTrip(t, a, "d3")
	if fileSize(t, dbLog) != size {
		t.Fatal("db-trace.log still written after disabling diagnostics")
	}

	// The setting is applied at startup.
	setDiagnostics(t, a, true)
	pg.Trace = nil
	b := openApp(t)
	if pg.Trace == nil {
		t.Fatal("diagnostics not applied at startup")
	}

	// ClearLogs deletes every log; the RDP trace restarts empty while enabled.
	if err := os.WriteFile(sftpLog, []byte("sftp start\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := b.ClearLogs(); err != nil {
		t.Fatal(err)
	}
	if fileSize(t, dbLog) != -1 || fileSize(t, sftpLog) != -1 {
		t.Fatal("logs not deleted")
	}
	if fileSize(t, rdpLog) != 0 {
		t.Fatal("rdp-trace.log should restart empty while diagnostics are enabled")
	}
	dbRoundTrip(t, b, "d4")
	if fileSize(t, dbLog) <= 0 {
		t.Fatal("tracing stopped after ClearLogs")
	}

	// Disabled: ClearLogs leaves nothing behind.
	setDiagnostics(t, b, false)
	if err := b.ClearLogs(); err != nil {
		t.Fatal(err)
	}
	for _, f := range b.logFiles() {
		if fileSize(t, f) != -1 {
			t.Fatalf("%s left after ClearLogs", filepath.Base(f))
		}
	}
	// Nothing to delete is not an error.
	if err := b.ClearLogs(); err != nil {
		t.Fatal(err)
	}
}

func readZip(t *testing.T, path string) map[string]string {
	t.Helper()
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	out := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(data)
	}
	return out
}

func TestDiagnosticReport(t *testing.T) {
	a := newTestApp(t)
	token := fakeLogin(t, a)

	// Without logs: info.txt only.
	report := filepath.Join(t.TempDir(), "report.zip")
	if err := a.writeReport(report); err != nil {
		t.Fatal(err)
	}
	files := readZip(t, report)
	if len(files) != 1 || files["info.txt"] == "" {
		t.Fatalf("report content %v", keys(files))
	}
	info := files["info.txt"]
	for _, want := range []string{
		"PAM Desktop Manager " + Version + "\n",
		runtime.GOOS + "/" + runtime.GOARCH,
		"Langue : fr",
		"RDP intégré : false",
		`"rdpGatewayHost": "{subdomain}.rdp.{platformDomain}"`,
		`"diagnostics": false`,
	} {
		if !strings.Contains(info, want) {
			t.Errorf("info.txt lacks %q:\n%s", want, info)
		}
	}

	// With logs (diagnostics enabled, a database connection traced).
	devDB(t, "postgres")
	setDiagnostics(t, a, true)
	dbRoundTrip(t, a, "r1")
	if err := os.WriteFile(filepath.Join(a.dataDir, sshterm.SFTPLogName), []byte("sftp: connected\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.writeReport(report); err != nil { // overwrites the previous one
		t.Fatal(err)
	}
	files = readZip(t, report)
	want := []string{dbTraceName, "info.txt", rdpTraceName, sshterm.SFTPLogName}
	if got := keys(files); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("report content %v, want %v", got, want)
	}
	if !strings.Contains(files[dbTraceName], "pg 127.0.0.1") || files[sshterm.SFTPLogName] != "sftp: connected\n" {
		t.Fatalf("logs not copied: %q / %q", files[dbTraceName], files[sshterm.SFTPLogName])
	}
	if !strings.Contains(files["info.txt"], `"diagnostics": true`) {
		t.Fatal("current settings not in the report")
	}
	// No secret: neither the platform token nor the database password.
	for name, content := range files {
		if strings.Contains(content, token) || strings.Contains(content, pgPassword) {
			t.Fatalf("secret found in %s", name)
		}
	}

	// An unwritable destination is reported.
	if err := a.writeReport(filepath.Join(t.TempDir(), "missing", "r.zip")); err == nil {
		t.Fatal("writing into a missing folder should fail")
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
