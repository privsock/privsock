//go:build !windows

package sshterm

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

// fakeSSH writes a stand-in for the OpenSSH client: it prints the key file
// it was given (-i), then ends at the first line it reads.
func fakeSSH(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ssh")
	script := "#!/bin/sh\nwhile [ $# -gt 0 ]; do if [ \"$1\" = -i ]; then echo \"KEY=$2.\"; fi; shift; done\nread line\n"
	if err := os.WriteFile(p, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

var keyLine = regexp.MustCompile(`KEY=(.+)\.\r?\n`)

// The MFA caching key file of an OpenSSH session is private while the
// session runs, and removed when it ends: closed by the user, or ssh ending
// by itself.
func TestOpenSSHKeyFileLifetime(t *testing.T) {
	t.Parallel()
	ssh := fakeSSH(t)
	for _, byItself := range []bool{false, true} {
		rec := &recorder{closed: make(chan string, 1)}
		m := NewManager(t.TempDir(), rec)
		if err := m.Open("k", Params{Engine: EngineOpenSSH, SSHPath: ssh, Host: "gw.example.test", Port: 22, User: "u", PrivateKey: []byte("secret key")}); err != nil {
			t.Fatal(err)
		}
		var key string
		waitUntil(t, "the key path", func() bool {
			if m := keyLine.FindStringSubmatch(rec.output()); m != nil {
				key = m[1]
				return true
			}
			return false
		})
		info, err := os.Stat(key)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("key file %s: %v %v", key, info, err)
		}
		if b, _ := os.ReadFile(key); string(b) != "secret key" {
			t.Fatalf("key file content %q", b)
		}
		if byItself {
			if err := m.Write("k", []byte("bye\r")); err != nil {
				t.Fatal(err)
			}
			select {
			case <-rec.closed:
			case <-time.After(10 * time.Second):
				t.Fatal("ssh did not end")
			}
		} else {
			m.Close("k")
		}
		// Removed before the end is reported.
		if _, err := os.Stat(key); !os.IsNotExist(err) {
			t.Fatalf("key file left after the end (ended by itself: %v): %v", byItself, err)
		}
	}
}

// Leftover key files are swept, but never through a symbolic link (its
// target is not ours) nor a folder of that name.
func TestSweepStaleKeysSkipsLinksAndFolders(t *testing.T) {
	t.Parallel()
	dir, outside := t.TempDir(), t.TempDir()
	target := filepath.Join(outside, "precious")
	if err := os.WriteFile(target, []byte("not a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "pam_ssh_key_link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "pam_ssh_key_folder")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	for _, p := range []string{target, folder} {
		if err := os.Chtimes(p, past, past); err != nil {
			t.Fatal(err)
		}
	}
	// The link itself old too (os.Chtimes follows links).
	if out, err := exec.Command("touch", "-h", "-t", past.Format("200601021504"), link).CombinedOutput(); err != nil {
		t.Fatalf("touch -h: %v %s", err, out)
	}
	if info, err := os.Lstat(link); err != nil || time.Since(info.ModTime()) < time.Hour {
		t.Fatalf("link time %v %v", info.ModTime(), err)
	}
	sweepStaleKeys(dir, time.Hour)
	for _, p := range []string{link, folder, target} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s removed: %v", p, err)
		}
	}
}
