package launch

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"privsock/internal/store"
)

// clientName is a FreeRDP client name on this system (".exe" on Windows).
func clientName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// fakeClient writes an executable file named name in dir.
func fakeClient(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, clientName(name))
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// isolatedLookup makes FindFreeRDP see only the test's folders: the
// executable in exeDir, no standard location, PATH = path.
func isolatedLookup(t *testing.T, exeDir string, path ...string) {
	t.Helper()
	oldExe, oldStd := executable, standardDirs
	executable = func() (string, error) { return filepath.Join(exeDir, clientName("privsock")), nil }
	standardDirs = func() []string { return nil }
	t.Cleanup(func() { executable, standardDirs = oldExe, oldStd })
	t.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
}

// The client lookup: the configured one first, then the bundled one (next to
// the executable, or in its freerdp folder), then the PATH by name preference
// (the SDL client first).
func TestFindFreeRDPOrder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX names and PATH lookup")
	}
	exeDir, bin, other := t.TempDir(), t.TempDir(), t.TempDir()
	isolatedLookup(t, exeDir, other, bin)

	if _, err := FindFreeRDP(""); err == nil {
		t.Fatal("found a client where there is none")
	}
	x := fakeClient(t, bin, "xfreerdp")
	if got, err := FindFreeRDP(""); err != nil || got != x {
		t.Fatalf("only xfreerdp: %q %v", got, err)
	}
	sdl := fakeClient(t, bin, "sdl-freerdp3")
	if got, err := FindFreeRDP(""); err != nil || got != sdl {
		t.Fatalf("SDL client not preferred: %q %v", got, err)
	}
	// A non-executable file in the PATH is not a client.
	if err := os.WriteFile(filepath.Join(other, "sdl-freerdp3"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := FindFreeRDP(""); got != sdl {
		t.Fatalf("non-executable file chosen: %q", got)
	}

	// Bundled: wins over the PATH, even with a less preferred name.
	bundled := fakeClient(t, filepath.Join(exeDir, "freerdp"), "xfreerdp3")
	if got, err := FindFreeRDP(""); err != nil || got != bundled {
		t.Fatalf("bundled client not preferred: %q %v", got, err)
	}
	next := fakeClient(t, exeDir, "sdl-freerdp")
	if got, err := FindFreeRDP(""); err != nil || got != next {
		t.Fatalf("client next to the executable: %q %v", got, err)
	}

	// Configured: a path, or a name looked up in the PATH.
	custom := fakeClient(t, t.TempDir(), "my-freerdp")
	if got, err := FindFreeRDP(custom); err != nil || got != custom {
		t.Fatalf("configured path: %q %v", got, err)
	}
	if got, err := FindFreeRDP("xfreerdp"); err != nil || got != x {
		t.Fatalf("configured name: %q %v", got, err)
	}
	missing := filepath.Join(t.TempDir(), "gone")
	if _, err := FindFreeRDP(missing); err == nil || !strings.Contains(err.Error(), missing) {
		t.Fatalf("missing configured client: %v", err)
	}
}

// In the macOS bundle the client sits in Contents/Resources/freerdp.
func TestFindFreeRDPMacBundle(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS bundle layout")
	}
	contents := t.TempDir()
	isolatedLookup(t, filepath.Join(contents, "MacOS"))
	p := fakeClient(t, filepath.Join(contents, "Resources", "freerdp", "bin"), "sdl-freerdp3")
	got, err := FindFreeRDP("")
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := filepath.EvalSymlinks(got); g != p {
		if e, _ := filepath.EvalSymlinks(p); g != e {
			t.Fatalf("bundle client %q, want %q", got, p)
		}
	}
}

// CleanupTempFiles removes every pending secret file and folder at once
// (application exit), whatever their delay.
func TestCleanupTempFiles(t *testing.T) {
	file, err := WriteSecretFile("cleanup-*", "secret", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sub := filepath.Join(dir, "pam-rdp-x")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "t.rdp"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	RemoveLater(sub, time.Hour)
	CleanupTempFiles()
	for _, p := range []string{file, sub} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s kept: %v", p, err)
		}
	}
	tempMu.Lock()
	n := len(tempFiles)
	tempMu.Unlock()
	if n != 0 {
		t.Fatalf("%d files still pending", n)
	}
	CleanupTempFiles() // nothing left: no effect
}

// KillAll terminates every client started (application exit).
func TestProcessesKillAll(t *testing.T) {
	t.Parallel()
	sleep, err := exec.LookPath("sleep")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("no POSIX sleep")
	}
	exits := make(chan ExitInfo, 2)
	p := NewProcesses(func() {}, func(e ExitInfo) { exits <- e })
	for _, id := range []string{"s1", "s2"} {
		if err := p.Start(id, "c-"+id, "srv", "rdp", "t", sleep, []string{"30"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	p.KillAll()
	got := map[string]bool{}
	for range 2 {
		select {
		case e := <-exits:
			if e.ExitCode == 0 {
				t.Fatalf("killed client reported success: %+v", e)
			}
			got[e.ID] = true
		case <-time.After(10 * time.Second):
			t.Fatalf("clients not killed: %v exited", got)
		}
	}
	waitEmpty := time.Now().Add(5 * time.Second)
	for len(p.List()) != 0 && time.Now().Before(waitEmpty) {
		time.Sleep(5 * time.Millisecond)
	}
	if len(p.List()) != 0 {
		t.Fatal("killed clients still listed")
	}
}

// An .rdp file still goes through the network proxy, and an embedded
// session with an .rdp file gets the tab's size, without window title.
func TestFreeRDPArgsRDPFileProxyAndEmbedded(t *testing.T) {
	t.Parallel()
	s := baseSettings()
	got := mustArgs(t, s, RDPTarget{RDPFile: "/tmp/pam-rdp-1/t.rdp", Title: "Win", Proxy: "http://127.0.0.1:4242",
		EmbedWidth: 1281, EmbedHeight: 801, EmbedScale: 150})
	if got[0] != "/tmp/pam-rdp-1/t.rdp" {
		t.Fatalf("first argument %q", got[0])
	}
	for _, want := range []string{"/proxy:http://127.0.0.1:4242", "/size:1280x801", "/scale-desktop:150", "/scale-device:140"} {
		if !slices.Contains(got, want) {
			t.Errorf("%q missing from %q", want, got)
		}
	}
	for _, unwanted := range []string{"/t:", "/v:", "/u:", "/p:", "/gateway:", "/sec:"} {
		if hasPrefix(got, unwanted) {
			t.Errorf("%q with an .rdp file: %q", unwanted, got)
		}
	}
}

// The exchange folder is shared only once it exists (the caller creates it);
// a share named like it (case aside) then gives way to it.
func TestFreeRDPArgsExchangeFolder(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	s := baseSettings()
	s.RDPDropFolder = true
	s.RDPDropDir = filepath.Join(home, "Transfers")
	s.RDPDrives = []store.Drive{{Name: strings.ToUpper(store.DropDriveName), Path: home}}
	drives := func() []string {
		var out []string
		for _, a := range mustArgs(t, s, pamTarget()) {
			if strings.HasPrefix(a, "/drive:") {
				out = append(out, a)
			}
		}
		return out
	}
	if got, want := drives(), []string{"/drive:" + strings.ToUpper(store.DropDriveName) + "," + home}; !slices.Equal(got, want) {
		t.Fatalf("without the exchange folder: %q, want %q", got, want)
	}
	if err := os.MkdirAll(s.RDPDropDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if got, want := drives(), []string{"/drive:" + store.DropDriveName + "," + s.RDPDropDir}; !slices.Equal(got, want) {
		t.Fatalf("drives %q, want %q", got, want)
	}
}

// Connection strings: IPv6 targets, ports, networks and elevation, ZSP versus
// vaulted accounts.
func TestRDPConnectionStringTargets(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		p    RDPConnectionParams
		want string
	}{
		{RDPConnectionParams{Identity: "a@x", Subdomain: "x", Address: "fd00::5", MFACaching: true},
			"secureaccess /i a@x /s x /a fd00::5 /m"},
		{RDPConnectionParams{Identity: "a@x", Subdomain: "x", Address: "[fd00::5]", TargetUser: "adm", Port: 3390, AccountID: "1_2"},
			"secureaccess /i a@x /s x /a [fd00::5] /u adm /p 3390 /v 1_2"},
		{RDPConnectionParams{Identity: "a@x", Subdomain: "x", Address: "10.0.0.7", Port: 3390, Network: "dmz", Elevate: true},
			"secureaccess /i a@x /s x /a 10.0.0.7 /n dmz"}, // ZSP: no port nor elevation
		{RDPConnectionParams{Identity: "a@x", Subdomain: "x", Address: "srv", TargetUser: "adm", Domain: "corp", Network: "dmz", AccountID: "1_2", Elevate: true, MFACaching: true},
			"secureaccess /i a@x /s x /a srv /u adm /d corp /n dmz /v 1_2 /e /m"},
		{RDPConnectionParams{Identity: "a@x", Subdomain: "x", Address: "srv.corp", Domain: "CORP", MFACaching: true},
			"secureaccess /i a@x /s x /a srv.corp /m"},
	} {
		if err := c.p.Validate(); err != nil {
			t.Errorf("%+v refused: %v", c.p, err)
		}
		if got := RDPConnectionString(c.p); got != c.want {
			t.Errorf("got  %q\nwant %q", got, c.want)
		}
	}
	// A NUL would cut the string where libfreerdp reads it (C string), and
	// other control or blank characters are refused too.
	for _, bad := range []string{"srv\x00", "srv\u2028x", "srv\u3000", "srv\x7f", "srv\u0085"} {
		p := RDPConnectionParams{Identity: "a@x", Subdomain: "x", Address: bad, TargetUser: "adm", AccountID: "1_2", MFACaching: true}
		if err := p.Validate(); err == nil {
			t.Errorf("%q accepted: %q", bad, RDPConnectionString(p))
		}
	}
}
