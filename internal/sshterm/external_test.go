package sshterm

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"privsock/internal/netproxy"
	"privsock/internal/osutil"
)

// directNetwork makes the test's connections direct (no ProxyCommand),
// whatever the network proxy of the computer running it.
func directNetwork(t *testing.T) {
	t.Helper()
	old := netproxy.Current()
	t.Cleanup(func() { _ = netproxy.Configure(old) })
	if err := netproxy.Configure(netproxy.Config{Mode: netproxy.ModeNone}); err != nil {
		t.Fatal(err)
	}
}

// The terminal command of each system, without starting anything.
func TestTerminalCommand(t *testing.T) {
	t.Parallel()
	ssh := []string{"ssh", "-i", "/tmp/k", "-o", `ProxyCommand="/app/priv sock" --privsock-connect 127.0.0.1:1 %h:%p`, "u;x@gw"}
	only := func(names ...string) func(string) (string, error) {
		return func(name string) (string, error) {
			if slices.Contains(names, name) {
				return "/usr/bin/" + name, nil
			}
			return "", errors.New("not found")
		}
	}
	check := func(name string, got []string, err error, want []string) {
		t.Helper()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %q, %v\nwant %q", name, got, err, want)
		}
	}

	got, err := terminalCommand("darwin", only(), "", "t", []string{"ssh", `a"b`, `c\d`, "u@gw"})
	check("macOS", got, err, []string{"osascript", "-e", "tell application \"Terminal\"\n\tactivate\n\tdo script \"ssh 'a\\\"b' 'c\\\\d' 'u@gw'\"\nend tell"})

	got, err = terminalCommand("windows", only("wt.exe"), "", "srv; calc", ssh)
	check("Windows Terminal", got, err, []string{"/usr/bin/wt.exe", "new-tab", "--title", `srv\; calc`,
		"ssh", "-i", "/tmp/k", "-o", `ProxyCommand="/app/priv sock" --privsock-connect 127.0.0.1:1 %h:%p`, `u\;x@gw`})
	got, err = terminalCommand("windows", only(), "", "srv; calc", ssh)
	check("Windows console", got, err, append([]string{"cmd.exe", "/c", "start", ""}, ssh...))

	got, err = terminalCommand("linux", only("xterm", "konsole", "kitty"), "", "srv", []string{"ssh", "u@gw"})
	check("Linux: konsole before kitty and xterm", got, err, []string{"/usr/bin/konsole", "-e", "ssh", "u@gw"})
	got, err = terminalCommand("linux", only("xterm", "gnome-terminal"), "", "srv", []string{"ssh", "u@gw"})
	check("Linux: gnome-terminal", got, err, []string{"/usr/bin/gnome-terminal", "--title", "srv", "--", "ssh", "u@gw"})
	got, err = terminalCommand("linux", only("xterm"), "", "srv", []string{"ssh", "u@gw"})
	check("Linux: xterm last", got, err, []string{"/usr/bin/xterm", "-T", "srv", "-e", "ssh", "u@gw"})
	got, err = terminalCommand("freebsd", only("x-terminal-emulator", "xterm"), "", "srv", []string{"ssh", "u@gw"})
	check("the system's default first", got, err, []string{"/usr/bin/x-terminal-emulator", "-e", "ssh", "u@gw"})
	if _, err := terminalCommand("linux", only(), "", "srv", ssh); err == nil {
		t.Error("no terminal: error expected")
	}

	// A custom template, on any system.
	got, err = terminalCommand("windows", only("wt.exe"), "myterm --title '{title} (PAM)' -e {ssh}", "srv", []string{"ssh", "u@gw"})
	check("template", got, err, []string{"myterm", "--title", "srv (PAM)", "-e", "ssh", "u@gw"})
	for _, tpl := range []string{"myterm --title {title}", "myterm '{ssh} x'", "   "} {
		if _, err := terminalCommand("linux", only("xterm"), tpl, "srv", ssh); err == nil {
			t.Errorf("template %q: error expected", tpl)
		}
	}
}

// A terminal template without {ssh} is refused, and the key written for it
// is removed at once (not left 2 minutes). Not parallel: TMPDIR.
func TestLaunchExternalWithoutSSHPlaceholder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("TMPDIR")
	}
	m := NewManager(t.TempDir(), nil)
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	if err := m.LaunchExternal("ssh", "true --title {title}", "t", "PRIVATE-KEY", "u", "gw", 22); err == nil {
		t.Fatal("a template without {ssh} was accepted")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("key file left behind: %v", entries)
	}
}

// fakeTerminal writes a script that records its arguments, one per line.
func fakeTerminal(t *testing.T) (script, out string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script")
	}
	dir := t.TempDir()
	out = filepath.Join(dir, "argv.txt")
	script = filepath.Join(dir, "term")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + osutil.ShellQuote(out+".tmp") + " && mv " + osutil.ShellQuote(out+".tmp") + " " + osutil.ShellQuote(out) + "\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return script, out
}

func waitFile(t *testing.T, path string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(path); err == nil {
			return string(raw)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s never written", path)
	return ""
}

// The external terminal runs OpenSSH with the options of the embedded
// sessions: the gateway's host key is pinned in the application's
// known_hosts, accepted on first use, without the user's agent.
func TestLaunchExternalCustomTerminal(t *testing.T) {
	directNetwork(t)
	data := t.TempDir()
	m := NewManager(data, nil)
	script, out := fakeTerminal(t)
	title := `srv "01"; rm -rf ~ $(id)`
	connUser := "john@acme#acme@root@srv:2222#net"
	tpl := "'" + script + "' --title '{title}' -- {ssh}"
	if err := m.LaunchExternal("/usr/bin/ssh", tpl, title, "PRIVATE-KEY", connUser, "acme.ssh.example.cloud", 22); err != nil {
		t.Fatal(err)
	}
	argv := strings.Split(strings.TrimSuffix(waitFile(t, out), "\n"), "\n")
	if len(argv) != 21 {
		t.Fatalf("argv = %q", argv)
	}
	keyPath := argv[7]
	want := []string{"--title", title, "--", "/usr/bin/ssh", "-F", "none", "-i", keyPath,
		"-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none",
		"-o", `UserKnownHostsFile="` + filepath.ToSlash(filepath.Join(data, "known_hosts")) + `"`,
		"-o", "StrictHostKeyChecking=accept-new", "-o", "ServerAliveInterval=30",
		"-p", "22", connUser + "@acme.ssh.example.cloud"}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("terminal argv:\n got %q\nwant %q", argv, want)
	}
	t.Cleanup(func() { os.Remove(keyPath) })
	raw, err := os.ReadFile(keyPath)
	if err != nil || string(raw) != "PRIVATE-KEY" {
		t.Fatalf("key file = %q, %v", raw, err)
	}
	if info, _ := os.Stat(keyPath); info.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode %o", info.Mode().Perm())
	}
	if strings.Contains(strings.Join(argv, " "), "PRIVATE-KEY") {
		t.Fatal("key material on the command line")
	}
}

func TestLaunchExternalDefaultsAndErrors(t *testing.T) {
	directNetwork(t)
	m := NewManager(t.TempDir(), nil)
	script, out := fakeTerminal(t)
	// Empty ssh path: "ssh" is used.
	if err := m.LaunchExternal("", "'"+script+"' {ssh}", "t", "k", "u", "gw", 22); err != nil {
		t.Fatal(err)
	}
	argv := strings.Split(strings.TrimSuffix(waitFile(t, out), "\n"), "\n")
	if argv[0] != "ssh" || argv[len(argv)-1] != "u@gw" {
		t.Fatalf("argv = %q", argv)
	}
	if i := slices.Index(argv, "-i"); i > 0 {
		t.Cleanup(func() { os.Remove(argv[i+1]) })
	}

	if err := m.LaunchExternal("ssh", "   ", "t", "k", "u", "gw", 22); err == nil {
		t.Fatal("blank terminal command must be reported")
	}
	if err := m.LaunchExternal("ssh", `"unterminated {ssh}`, "t", "k", "u", "gw", 22); err == nil {
		t.Fatal("unterminated quote must be reported")
	}
}
