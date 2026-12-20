package osutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSplitArgsEdgeCases(t *testing.T) {
	t.Parallel()
	cases := map[string][]string{
		"":                        nil,
		"   \t\n ":                nil,
		`a  b`:                    {"a", "b"},
		"a\tb\nc":                 {"a", "b", "c"},
		`""`:                      {""},
		`a"b c"d`:                 {"ab cd"},
		`"it's" 'say "hi"'`:       {"it's", `say "hi"`},
		`/drive:x,"C:\My Dir"`:    {`/drive:x,C:\My Dir`},
		`--title '{title}' {ssh}`: {"--title", "{title}", "{ssh}"},
		`/sound /drive:home,"/Users/John Doe" 'a b'  c`: {"/sound", "/drive:home,/Users/John Doe", "a b", "c"},
	}
	for in, want := range cases {
		got, err := SplitArgs(in)
		if err != nil {
			t.Errorf("SplitArgs(%q): %v", in, err)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("SplitArgs(%q) = %q, want %q", in, got, want)
		}
	}
	for _, bad := range []string{`'open`, `a "b`, `"`} {
		if _, err := SplitArgs(bad); err == nil {
			t.Errorf("SplitArgs(%q) must fail", bad)
		}
	}
}

func TestShellQuoteSafeForShell(t *testing.T) {
	t.Parallel()
	inputs := []string{
		"", "plain", "a b", "it's", `"double"`, `back\slash`, "$HOME", "`id`", "$(id)",
		"a;b", "a&&b", "a|b", "a>b", "a<b", "*", "?", "[x]", "{a,b}", "~", "!", "#c",
		"john@acme#sub@root@srv:2222#net@acme.ssh.example.cloud", "new\nline", "tab\there",
		"'; rm -rf / #",
	}
	if got := ShellQuote("a#b@c"); got != "'a#b@c'" {
		t.Errorf("ShellQuote(a#b@c) = %s", got)
	}
	if got := ShellQuote("it's"); got != `'it'\''s'` {
		t.Errorf("ShellQuote(it's) = %s", got)
	}
	for _, in := range inputs {
		q := ShellQuote(in)
		if in != "" && q == in && strings.ContainsAny(in, " \t\n'\"\\$`;&|<>*?[]{}~!#@()") {
			t.Errorf("ShellQuote(%q) left a special character unquoted", in)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no POSIX shell")
	}
	// Round trip through a real shell: each value must come back unchanged as one word.
	for _, in := range inputs {
		out, err := exec.Command(sh, "-c", "printf '%s|' "+ShellQuote(in)).Output()
		if err != nil {
			t.Errorf("sh failed for %q: %v", in, err)
			continue
		}
		if string(out) != in+"|" {
			t.Errorf("shell round trip of %q gave %q", in, out)
		}
	}
}

func TestWriteSecretFile(t *testing.T) {
	t.Parallel()
	path, err := WriteSecretFile("pam_test_*", "KEY-MATERIAL", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(path) })
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "KEY-MATERIAL" {
		t.Fatalf("content = %q, %v", raw, err)
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(path)
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("secret file mode %o, want 600", perm)
		}
	}

	short, err := WriteSecretFile("pam_test_*", "x", 20*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(short); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("secret file not removed after its TTL")
		}
		time.Sleep(10 * time.Millisecond)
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
