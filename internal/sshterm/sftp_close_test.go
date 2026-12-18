package sshterm

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// serveSFTPHelper serves SFTP on the standard input / output: the test
// binary run by the fake ssh of TestSFTPCloseWithLingeringChild (TestMain).
func serveSFTPHelper() {
	s, err := sftp.NewServer(stdio{})
	if err != nil {
		os.Exit(1)
	}
	_ = s.Serve()
	os.Exit(0)
}

// stdio joins the standard input and output.
type stdio struct{}

func (stdio) Read(p []byte) (int, error)  { return os.Stdin.Read(p) }
func (stdio) Write(p []byte) (int, error) { return os.Stdout.Write(p) }
func (stdio) Close() error                { return nil }

// Closing an OpenSSH SFTP session returns at once even when a child of ssh
// (the network proxy's ProxyCommand) keeps ssh's error output open.
func TestSFTPCloseWithLingeringChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	script := filepath.Join(dir, "fake-ssh")
	// The child keeps the inherited standard error (fd 2) open for 20 s.
	body := "#!/bin/sh\nsleep 20 </dev/null >/dev/null &\necho $! > '" + pidFile + "'\n" +
		"PRIVSOCK_SFTP_HELPER=1 exec '" + exe + "'\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if b, err := os.ReadFile(pidFile); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				if p, err := os.FindProcess(pid); err == nil {
					_ = p.Kill()
				}
			}
		}
	})

	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	block, _ := ssh.MarshalPrivateKey(priv, "")
	m := NewManager(t.TempDir(), &recorder{closed: make(chan string, 1)})
	s, err := m.OpenSFTP(Params{Engine: EngineOpenSSH, SSHPath: script, Host: "gw.example.test", Port: 22, User: "u", PrivateKey: pem.EncodeToMemory(block)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Getwd(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	s.Close()
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("Close took %s", d)
	}
}
