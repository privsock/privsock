package sshterm

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

type recorder struct {
	mu     sync.Mutex
	data   strings.Builder
	closed chan string
}

func (r *recorder) Data(_ string, b []byte) {
	r.mu.Lock()
	r.data.Write(b)
	r.mu.Unlock()
}

func (r *recorder) Closed(_ string, reason string) { r.closed <- reason }

func (r *recorder) output() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.data.String()
}

// startServer runs an SSH server that accepts only clientKey and the expected
// SIA user, and echoes the shell input back.
func startServer(t *testing.T, clientKey ssh.PublicKey, wantUser string) string {
	_, hostPriv, _ := ed25519.GenerateKey(rand.Reader)
	hostSigner, _ := ssh.NewSignerFromKey(hostPriv)
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if meta.User() == wantUser && string(key.Marshal()) == string(clientKey.Marshal()) {
				return nil, nil
			}
			return nil, ssh.ErrNoAuth
		},
	}
	cfg.AddHostKey(hostSigner)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					ch, creqs, _ := nc.Accept()
					go func() {
						for req := range creqs {
							req.Reply(req.Type == "pty-req" || req.Type == "shell" || req.Type == "window-change", nil)
							if req.Type == "shell" {
								ch.Write([]byte("welcome\r\n"))
								go func() {
									buf := make([]byte, 256)
									for {
										n, err := ch.Read(buf)
										if err != nil {
											return
										}
										if strings.Contains(string(buf[:n]), "exit") {
											ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
											ch.Close()
											return
										}
										ch.Write(buf[:n])
									}
								}()
							}
						}
					}()
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func TestEmbeddedSessionNative(t *testing.T) { testEmbeddedSession(t, EngineNative) }

// Requires the system OpenSSH client.
func TestEmbeddedSessionOpenSSH(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("ssh not installed")
	}
	testEmbeddedSession(t, EngineOpenSSH)
}

func testEmbeddedSession(t *testing.T, engine string) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(block)
	sshPub, _ := ssh.NewPublicKey(pub)
	user := "john@cyberark.cloud.1#acme@ec2-user@10.0.0.1"
	addr := startServer(t, sshPub, user)
	host, portStr, _ := net.SplitHostPort(addr)
	var port int
	for _, c := range portStr {
		port = port*10 + int(c-'0')
	}

	rec := &recorder{closed: make(chan string, 1)}
	// A space in the data dir, as in macOS "Application Support".
	dir := filepath.Join(t.TempDir(), "App Support")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	m := NewManager(dir, rec)
	if err := m.Open("tab1", Params{Engine: engine, Host: host, Port: port, User: user, PrivateKey: keyPEM, Cols: 80, Rows: 24}); err != nil {
		t.Fatal(err)
	}
	if err := m.Resize("tab1", 100, 30); err != nil {
		t.Fatal(err)
	}
	if err := m.Write("tab1", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(rec.output(), "welcome") || !strings.Contains(rec.output(), "hello") {
		if time.Now().After(deadline) {
			t.Fatalf("missing output, got %q", rec.output())
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = m.Write("tab1", []byte("exit"))
	select {
	case reason := <-rec.closed:
		if !strings.Contains(reason, "code 0") && !strings.Contains(reason, "terminée") {
			t.Fatalf("unexpected close reason %q", reason)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("session did not close")
	}
	if m.Count() != 0 {
		t.Fatal("session still registered")
	}

	// Second connection: the host key is now pinned in known_hosts (TOFU).
	if err := m.Open("tab2", Params{Engine: engine, Host: host, Port: port, User: user, PrivateKey: keyPEM}); err != nil {
		t.Fatalf("reconnect with pinned host key: %v", err)
	}
	m.CloseAll()
	<-rec.closed

	// Wrong user (bad connection string) must be rejected by the gateway:
	// synchronously for the native engine, as a closed session for OpenSSH.
	err = m.Open("tab3", Params{Engine: engine, Host: host, Port: port, User: "nobody", PrivateKey: keyPEM})
	if engine == EngineNative {
		if err == nil {
			t.Fatal("expected authentication failure")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	select {
	case reason := <-rec.closed:
		if !strings.Contains(reason, "255") {
			t.Fatalf("unexpected reason %q", reason)
		}
		if !strings.Contains(rec.output(), "Permission denied") {
			t.Fatalf("ssh error not forwarded to the terminal: %q", rec.output())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("failed session not reported")
	}
}
