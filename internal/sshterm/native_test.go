package sshterm

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"privsock/internal/i18n"
)

func testKey(t *testing.T) (keyPEM []byte, pub ssh.PublicKey) {
	t.Helper()
	p, priv, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	pub, _ = ssh.NewPublicKey(p)
	return pem.EncodeToMemory(block), pub
}

// The gateway refusing the key (or the user of the connection string) must
// give the refused-key message, whatever x/crypto's own wording is ("unable
// to authenticate", or "unexpected message type 51" when the
// keyboard-interactive round gets a failure at once).
func TestNativeRefusedKey(t *testing.T) {
	keyPEM, pub := testKey(t)
	otherPEM, _ := testKey(t)
	for _, gatewayStyle := range []bool{false, true} {
		gatewayStyleAuth.Store(gatewayStyle)
		host, portStr, _ := net.SplitHostPort(startServer(t, pub, "u"))
		port, _ := strconv.Atoi(portStr)
		m := NewManager(t.TempDir(), &recorder{closed: make(chan string, 1)})
		for name, p := range map[string]Params{
			"wrong user": {Engine: EngineNative, Host: host, Port: port, User: "nobody", PrivateKey: keyPEM},
			"wrong key":  {Engine: EngineNative, Host: host, Port: port, User: "u", PrivateKey: otherPEM},
		} {
			_, err := m.dialNative(p)
			want := strings.SplitN(i18n.Errorf("ssh.connection_to_refused_key", net.JoinHostPort(host, portStr), "ssh-ed25519", errors.New("\x00")).Error(), "\x00", 2)[0]
			if err == nil || !strings.HasPrefix(err.Error(), want) {
				t.Errorf("gateway style %v, %s: %v, want the refused-key message", gatewayStyle, name, err)
			}
		}
	}
	gatewayStyleAuth.Store(false)
}

// startMultiKeyServer runs an SSH server presenting several host keys (no
// client authentication); it returns its port.
func startMultiKeyServer(t *testing.T, hostKeys ...ssh.Signer) int {
	t.Helper()
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	for _, k := range hostKeys {
		cfg.AddHostKey(k)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					_ = nc.Reject(ssh.Prohibited, "")
				}
				sc.Close()
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// A host key pinned with one type (OpenSSH prefers ed25519) must not look
// changed when the native engine would prefer another type the server also
// has: the native engine asks for the pinned types.
func TestNativeHostKeyAlgorithmsFollowPinnedKey(t *testing.T) {
	_, edPriv, _ := ed25519.GenerateKey(rand.Reader)
	edSigner, _ := ssh.NewSignerFromKey(edPriv)
	rsaPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaSigner, _ := ssh.NewSignerFromKey(rsaPriv)
	ecPriv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ecSigner, _ := ssh.NewSignerFromKey(ecPriv)
	port := startMultiKeyServer(t, rsaSigner, ecSigner, edSigner)
	keyPEM, _ := testKey(t)

	for _, pinned := range []ssh.Signer{edSigner, rsaSigner} {
		dir := t.TempDir()
		addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
		line := knownhosts.Line([]string{knownhosts.Normalize(addr)}, pinned.PublicKey()) + "\n"
		if err := os.WriteFile(filepath.Join(dir, "known_hosts"), []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		m := NewManager(dir, &recorder{closed: make(chan string, 1)})
		c, err := m.dialNative(Params{Engine: EngineNative, Host: "127.0.0.1", Port: port, User: "u", PrivateKey: keyPEM})
		if err != nil {
			t.Fatalf("pinned %s: %v", pinned.PublicKey().Type(), err)
		}
		c.Close()
	}

	// Nothing pinned: the default choice, recorded (TOFU), then accepted.
	dir := t.TempDir()
	m := NewManager(dir, &recorder{closed: make(chan string, 1)})
	for range 2 {
		c, err := m.dialNative(Params{Engine: EngineNative, Host: "127.0.0.1", Port: port, User: "u", PrivateKey: keyPEM})
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
	}
}
