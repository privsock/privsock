package sshterm

import (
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
	"privsock/internal/testutil/sshtest"
)

func testKey(t *testing.T) (keyPEM []byte, pub ssh.PublicKey) { return sshtest.NewClientKey(t) }

// The gateway refusing the key (or the user of the connection string) must
// give the refused-key message, whatever x/crypto's own wording is ("unable
// to authenticate", or "unexpected message type 51" when the
// keyboard-interactive round gets a failure at once).
func TestNativeRefusedKey(t *testing.T) {
	keyPEM, pub := testKey(t)
	otherPEM, _ := testKey(t)
	for _, gatewayStyle := range []bool{false, true} {
		srv := startServer(t, pub, "u", gatewayStyle)
		host, port := srv.Host, srv.Port
		portStr := strconv.Itoa(port)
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
}

// startMultiKeyServer runs an SSH server presenting several host keys (no
// client authentication); it returns its port.
func startMultiKeyServer(t *testing.T, hostKeys ...ssh.Signer) int {
	t.Helper()
	return sshtest.Start(t, sshtest.Options{HostKeys: hostKeys, Auth: sshtest.AuthNone}).Port
}

// A host key pinned with one type (OpenSSH prefers ed25519) must not look
// changed when the native engine would prefer another type the server also
// has: the native engine asks for the pinned types.
func TestNativeHostKeyAlgorithmsFollowPinnedKey(t *testing.T) {
	edSigner, rsaSigner, ecSigner := sshtest.NewHostKey(t, "ed25519"), sshtest.NewHostKey(t, "rsa"), sshtest.NewHostKey(t, "ecdsa")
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
