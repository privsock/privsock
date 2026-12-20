package mysql

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"io"
	"math/big"
	"net"
	"privsock/internal/sqldb"
	"strings"
	"testing"
	"time"
)

// fakeAuthServer speaks the start of the MySQL protocol as the PAM proxy
// does: it offers TLS, then asks for the password in clear text
// (mysql_clear_password) and records what it received, and over what.
type fakeAuthServer struct {
	ln   net.Listener
	cert tls.Certificate
	got  chan authAttempt
}

type authAttempt struct {
	tls      bool
	password string // "" when the client sent none
}

func startFakeAuthServer(t *testing.T) *fakeAuthServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeAuthServer{ln: ln, cert: selfSignedCert(t), got: make(chan authAttempt, 16)}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handle(c)
		}
	}()
	return s
}

func selfSignedCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "proxy.test"}, DNSNames: []string{"127.0.0.1"},
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func writePacket(w io.Writer, seq byte, body []byte) error {
	_, err := w.Write(append([]byte{byte(len(body)), byte(len(body) >> 8), byte(len(body) >> 16), seq}, body...))
	return err
}

func readPacket(r io.Reader) (byte, []byte, error) {
	h := make([]byte, 4)
	if _, err := io.ReadFull(r, h); err != nil {
		return 0, nil, err
	}
	body := make([]byte, int(h[0])|int(h[1])<<8|int(h[2])<<16)
	_, err := io.ReadFull(r, body)
	return h[3], body, err
}

func (s *fakeAuthServer) handle(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	const caps = 0x1 | 0x8 | 0x200 | 0x800 | 0x2000 | 0x8000 | 0x80000 // long password, with db, 4.1, SSL, transactions, secure conn, plugin auth
	greeting := []byte{10}
	greeting = append(greeting, "8.0.36-fake\x00"...)
	greeting = binary.LittleEndian.AppendUint32(greeting, 7)
	greeting = append(greeting, "abcdefgh\x00"...)
	greeting = binary.LittleEndian.AppendUint16(greeting, caps&0xffff)
	greeting = append(greeting, 45)
	greeting = binary.LittleEndian.AppendUint16(greeting, 2)
	greeting = binary.LittleEndian.AppendUint16(greeting, caps>>16)
	greeting = append(greeting, 21)
	greeting = append(greeting, make([]byte, 10)...)
	greeting = append(greeting, "ijklmnopqrst\x00"...)
	greeting = append(greeting, "mysql_native_password\x00"...)
	if writePacket(c, 0, greeting) != nil {
		return
	}
	var conn net.Conn = c
	seq, body, err := readPacket(conn)
	if err != nil {
		return
	}
	attempt := authAttempt{}
	if len(body) == 32 && binary.LittleEndian.Uint32(body)&0x800 != 0 { // SSL request
		tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{s.cert}})
		if tc.Handshake() != nil {
			s.got <- attempt
			return
		}
		conn, attempt.tls = tc, true
		if seq, _, err = readPacket(conn); err != nil {
			s.got <- attempt
			return
		}
	}
	// Ask for the password in clear text, as the proxy does.
	if writePacket(conn, seq+1, []byte("\xfemysql_clear_password\x00")) != nil {
		s.got <- attempt
		return
	}
	if seq, body, err = readPacket(conn); err == nil {
		attempt.password = strings.TrimSuffix(string(body), "\x00")
	}
	s.got <- attempt
	body = []byte{0xff, 0x15, 0x04, '#'}
	body = append(append(body, "28000"...), "Access denied by the fake proxy"...)
	_ = writePacket(conn, seq+1, body)
}

// The MFA caching token travels in clear text (mysql_clear_password) only
// over TLS: without TLS the driver refuses to send it, and a certificate
// that does not verify stops the connection before it.
func TestClearTextPasswordOnlyOverTLS(t *testing.T) {
	const token = "tok-secret"
	for _, c := range []struct {
		mode         string
		wantPassword bool
		wantTLS      bool
		wantErr      string
	}{
		{mode: "require", wantPassword: true, wantTLS: true, wantErr: "Access denied by the fake proxy"},
		{mode: "disable", wantErr: "clear text"},
		{mode: "verify-full"}, // self-signed: refused before the password
	} {
		s := startFakeAuthServer(t) // one per case: no attempt seen by the next one
		port := s.ln.Addr().(*net.TCPAddr).Port
		m := NewManager()
		_, err := m.Open("t", sqldb.ConnParams{Host: "127.0.0.1", Port: port, User: "u#acme@db", Password: token, SSLMode: c.mode})
		m.CloseAll()
		if err == nil || !strings.Contains(err.Error(), c.wantErr) {
			t.Fatalf("%s: error %v, want %q", c.mode, err, c.wantErr)
		}
		if strings.Contains(err.Error(), token) {
			t.Fatalf("%s: token in the error", c.mode)
		}
		select {
		case a := <-s.got:
			if a.tls != c.wantTLS || (a.password == token) != c.wantPassword || (a.password != "" && a.password != token) {
				t.Fatalf("%s: server saw %+v", c.mode, a)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: the server saw no attempt", c.mode)
		}
		// Every other attempt (retries of the driver) obeys the same rule.
		s.ln.Close()
	drain:
		for {
			select {
			case a := <-s.got:
				if a.password != "" && !a.tls {
					t.Fatalf("%s: password sent without TLS on a retry", c.mode)
				}
			default:
				break drain
			}
		}
	}
}
