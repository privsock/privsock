package oracle

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

func selfSigned(t *testing.T, cn string) (tls.Certificate, *x509.Certificate) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn}, DNSNames: []string{cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: c}, c
}

// The PAM proxy requires a client certificate: without one it resets the
// connection ("connection reset by peer"). The MFA caching certificate must
// be presented, and the proxy verified with the wallet's authority.
func TestClientCertificatePresented(t *testing.T) {
	serverCert, serverCA := selfSigned(t, "localhost")
	clientCert, _ := selfSigned(t, "user@tenant")
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{serverCert}, ClientAuth: tls.RequireAnyClientCert})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			got <- "accept: " + err.Error()
			return
		}
		defer c.Close()
		tc := c.(*tls.Conn)
		if err := tc.Handshake(); err != nil {
			got <- "handshake: " + err.Error()
			return
		}
		peers := tc.ConnectionState().PeerCertificates
		if len(peers) == 0 {
			got <- "no client certificate"
			return
		}
		got <- peers[0].Subject.CommonName
	}()

	var lines []string
	SetTrace(func(f string, a ...any) { lines = append(lines, f) })
	defer SetTrace(nil)
	port := ln.Addr().(*net.TCPAddr).Port
	p := ConnParams{Host: "localhost", Port: port, User: "u", Password: "p", Database: "SVC", SSLMode: "verify-full", ClientCert: &clientCert, ExtraCAs: []*x509.Certificate{serverCA}}
	db := openDB(p, 1)
	defer db.Close()
	_ = db.Ping() // the fake server closes after the handshake
	select {
	case cn := <-got:
		if cn != "user@tenant" {
			t.Fatalf("server side: %s", cn)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no connection")
	}
	if len(lines) < 2 {
		t.Fatalf("trace: %v", lines)
	}

	if tlsConfig(ConnParams{SSLMode: "verify-full"}) != nil || tlsConfig(ConnParams{SSLMode: "disable", ClientCert: &clientCert}) != nil {
		t.Fatal("TLS configuration without certificate or TLS")
	}
	if !tlsConfig(ConnParams{SSLMode: "require", ClientCert: &clientCert}).InsecureSkipVerify {
		t.Fatal("require must skip verification")
	}
}

// The proxy refuses with a TNS packet whose text says why (target
// unreachable…): the text is reported, not only the error code.
func TestProxyRefusalText(t *testing.T) {
	serverCert, serverCA := selfSigned(t, "localhost")
	clientCert, _ := selfSigned(t, "user@tenant")
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{serverCert}, ClientAuth: tls.RequireAnyClientCert})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	text := "Failed to connect to target, failed to initialize a secure connection to the target [SessionID=1]"
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 4096)
		_, _ = c.Read(buf) // the CONNECT packet
		data := []byte("(DESCRIPTION=(TMP=)(VSNNUM=352321536)(ERR=3135)(ERROR_STACK=(ERROR=(CODE=" + text + ")(EMFI=4))))")
		pkt := []byte{0, 0, 0, 0, 4, 0, 0, 0, 0x22, 0, byte(len(data) >> 8), byte(len(data))}
		pkt = append(pkt, data...)
		pkt[0], pkt[1] = byte(len(pkt)>>8), byte(len(pkt))
		_, _ = c.Write(pkt)
		time.Sleep(200 * time.Millisecond)
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	m := NewManager()
	_, err = m.Open("t", ConnParams{Host: "localhost", Port: port, Database: "SVC", Target: "db.example", SSLMode: "verify-full", ClientCert: &clientCert, ExtraCAs: []*x509.Certificate{serverCA}})
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Fatalf("expected the refusal text, got %v", err)
	}
}
