// Package sshtest runs SSH servers in the test process, standing for the PAM
// SSH gateway: host keys of several types, the gateway's authentication
// (the key, completed by a keyboard-interactive round), a shell that records
// what it gets (terminal requests, size changes, input), and the SFTP
// subsystem (pkg/sftp, or request-server handlers such as DiskHandlers).
//
// Every server keeps its own state: tests using it can run in parallel.
package sshtest

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// AuthMode is how a server authenticates its clients.
type AuthMode int

// Authentication modes.
const (
	// AuthKey accepts the client keys (publickey).
	AuthKey AuthMode = iota
	// AuthGateway authenticates like the PAM gateway: the key is refused,
	// and the keyboard-interactive round that follows succeeds (only after
	// an accepted key was offered). With Options.Questions the round asks
	// them, and succeeds once they are answered.
	AuthGateway
	// AuthRefuse refuses every attempt.
	AuthRefuse
	// AuthNone lets every client in without authentication.
	AuthNone
)

// Options describe a server. The zero value is a server with a new ed25519
// host key accepting any key of any user, whose shell echoes its input.
type Options struct {
	HostKeys   []ssh.Signer    // default: a new ed25519 key
	User       string          // the only user accepted ("": any)
	ClientKeys []ssh.PublicKey // the keys accepted (none: any)
	Auth       AuthMode
	// Questions are asked in the keyboard-interactive round (AuthGateway).
	Questions []string

	// Greeting is written when the shell starts.
	Greeting string
	// NoEcho: the shell does not send its input back.
	NoEcho bool
	// ExitStatus is sent when the shell input contains "exit" (then the
	// channel closes).
	ExitStatus uint32

	// SFTPDir is the working directory of the SFTP subsystem (pkg/sftp
	// server; "": the process's).
	SFTPDir string
	// SFTPHandlers, when set, serves the subsystem with a request server
	// instead (e.g. DiskHandlers).
	SFTPHandlers func() sftp.Handlers
	// SubsystemReply, when not nil, is sent instead of an SFTP server (a
	// gateway answering something else, or nothing).
	SubsystemReply []byte

	// Listener is where the server listens (default: 127.0.0.1, a free
	// port). It is closed with the test.
	Listener net.Listener
}

// Pty is a pseudo-terminal request.
type Pty struct {
	Term       string
	Cols, Rows int
}

// Size is a window size.
type Size struct{ Cols, Rows int }

// Server is a running server.
type Server struct {
	Addr string // 127.0.0.1:port
	Host string // 127.0.0.1
	Port int

	opts    Options
	ln      net.Listener
	offered sync.Map // session ID → an accepted key was offered (AuthGateway)

	mu       sync.Mutex
	hostKeys []ssh.Signer
	conns    []net.Conn
	accepted int
	ptys     []Pty
	resizes  []Size
	input    bytes.Buffer
	shells   int
	closed   bool
	changed  chan struct{} // closed and replaced at each recorded event
}

// Start runs a server until the end of the test.
func Start(t testing.TB, o Options) *Server {
	t.Helper()
	ln := o.Listener
	if ln == nil {
		var err error
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			t.Fatal(err)
		}
	}
	keys := o.HostKeys
	if len(keys) == 0 {
		keys = []ssh.Signer{NewHostKey(t, "ed25519")}
	}
	addr := ln.Addr().(*net.TCPAddr)
	s := &Server{
		Addr: ln.Addr().String(), Host: addr.IP.String(), Port: addr.Port,
		opts: o, ln: ln, hostKeys: slices.Clone(keys), changed: make(chan struct{}),
	}
	t.Cleanup(s.Close)
	go s.serve()
	return s
}

// Close stops the server and ends its connections.
func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	conns := s.conns
	s.conns = nil
	s.mu.Unlock()
	_ = s.ln.Close()
	for _, c := range conns {
		_ = c.Close()
	}
}

// SetHostKeys replaces the host keys for the next connections (a gateway
// whose key changed).
func (s *Server) SetHostKeys(keys ...ssh.Signer) {
	s.mu.Lock()
	s.hostKeys = slices.Clone(keys)
	s.mu.Unlock()
}

// HostKey is the first host key's public part.
func (s *Server) HostKey() ssh.PublicKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hostKeys[0].PublicKey()
}

// Connections is the number of TCP connections accepted.
func (s *Server) Connections() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.accepted
}

// Ptys lists the pseudo-terminal requests received.
func (s *Server) Ptys() []Pty {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.ptys)
}

// Resizes lists the window changes received.
func (s *Server) Resizes() []Size {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.resizes)
}

// Input is everything the shells received.
func (s *Server) Input() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.input.String()
}

// Shells is the number of shells started.
func (s *Server) Shells() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shells
}

// WaitFor waits until cond (which may call the accessors) holds, re-checked
// at each event the server records; it fails the test after 10 s.
func (s *Server) WaitFor(t testing.TB, what string, cond func() bool) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		s.mu.Lock()
		ch := s.changed
		s.mu.Unlock()
		if cond() {
			return
		}
		select {
		case <-ch:
		case <-timeout:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// record changes the state under the lock and wakes WaitFor up.
func (s *Server) record(f func()) {
	s.mu.Lock()
	f()
	close(s.changed)
	s.changed = make(chan struct{})
	s.mu.Unlock()
}

func (s *Server) serve() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = c.Close()
			return
		}
		s.conns = append(s.conns, c)
		s.mu.Unlock()
		s.record(func() { s.accepted++ })
		go s.handle(c)
	}
}

func (s *Server) config() *ssh.ServerConfig {
	o := s.opts
	keyOK := func(meta ssh.ConnMetadata, key ssh.PublicKey) bool {
		if o.User != "" && meta.User() != o.User {
			return false
		}
		if len(o.ClientKeys) == 0 {
			return true
		}
		return slices.ContainsFunc(o.ClientKeys, func(k ssh.PublicKey) bool { return bytes.Equal(k.Marshal(), key.Marshal()) })
	}
	cfg := &ssh.ServerConfig{NoClientAuth: o.Auth == AuthNone}
	switch o.Auth {
	case AuthKey:
		cfg.PublicKeyCallback = func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if keyOK(meta, key) {
				return nil, nil
			}
			return nil, ssh.ErrNoAuth
		}
	case AuthGateway:
		cfg.PublicKeyCallback = func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if keyOK(meta, key) {
				s.offered.Store(string(meta.SessionID()), true)
			}
			return nil, ssh.ErrNoAuth
		}
		cfg.KeyboardInteractiveCallback = func(meta ssh.ConnMetadata, challenge ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			if _, ok := s.offered.Load(string(meta.SessionID())); !ok {
				return nil, ssh.ErrNoAuth
			}
			echos := make([]bool, len(o.Questions))
			answers, err := challenge("", "", o.Questions, echos)
			if err != nil {
				return nil, err
			}
			if len(answers) != len(o.Questions) {
				return nil, ssh.ErrNoAuth
			}
			return nil, nil
		}
	case AuthRefuse:
		cfg.PublicKeyCallback = func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
			return nil, ssh.ErrNoAuth
		}
	}
	s.mu.Lock()
	for _, k := range s.hostKeys {
		cfg.AddHostKey(k)
	}
	s.mu.Unlock()
	return cfg
}

func (s *Server) handle(c net.Conn) {
	defer c.Close()
	sc, chans, reqs, err := ssh.NewServerConn(c, s.config())
	if err != nil {
		return
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go s.session(ch, creqs)
	}
}

// session answers the requests of a session channel.
func (s *Server) session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for req := range reqs {
		switch req.Type {
		case "pty-req":
			var p struct {
				Term                      string
				Cols, Rows, Width, Height uint32
				Modes                     string
			}
			ok := ssh.Unmarshal(req.Payload, &p) == nil
			if ok {
				s.record(func() { s.ptys = append(s.ptys, Pty{Term: p.Term, Cols: int(p.Cols), Rows: int(p.Rows)}) })
			}
			_ = req.Reply(ok, nil)
		case "window-change":
			var w struct{ Cols, Rows, Width, Height uint32 }
			if ssh.Unmarshal(req.Payload, &w) == nil {
				s.record(func() { s.resizes = append(s.resizes, Size{Cols: int(w.Cols), Rows: int(w.Rows)}) })
			}
			_ = req.Reply(true, nil)
		case "shell":
			_ = req.Reply(true, nil)
			s.record(func() { s.shells++ })
			go s.shell(ch)
		case "subsystem":
			var sub struct{ Name string }
			if ssh.Unmarshal(req.Payload, &sub) != nil || sub.Name != "sftp" {
				_ = req.Reply(false, nil)
				continue
			}
			_ = req.Reply(true, nil)
			go s.sftp(ch)
		default:
			_ = req.Reply(false, nil)
		}
	}
}

// shell writes the greeting, then records the input, echoes it, and ends
// with ExitStatus at "exit".
func (s *Server) shell(ch ssh.Channel) {
	if s.opts.Greeting != "" {
		_, _ = ch.Write([]byte(s.opts.Greeting))
	}
	buf := make([]byte, 4096)
	for {
		n, err := ch.Read(buf)
		if n > 0 {
			data := append([]byte(nil), buf[:n]...)
			s.record(func() { s.input.Write(data) })
			if strings.Contains(string(data), "exit") {
				_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{s.opts.ExitStatus}))
				_ = ch.Close()
				return
			}
			if !s.opts.NoEcho {
				_, _ = ch.Write(data)
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *Server) sftp(ch ssh.Channel) {
	defer ch.Close()
	switch {
	case s.opts.SubsystemReply != nil:
		_, _ = ch.Write(s.opts.SubsystemReply)
		// Keeps the channel open, like a gateway waiting for something else.
		_, _ = ch.Read(make([]byte, 1))
	case s.opts.SFTPHandlers != nil:
		srv := sftp.NewRequestServer(ch, s.opts.SFTPHandlers())
		_ = srv.Serve()
		_ = srv.Close()
	default:
		var opts []sftp.ServerOption
		if s.opts.SFTPDir != "" {
			opts = append(opts, sftp.WithServerWorkingDirectory(s.opts.SFTPDir))
		}
		srv, err := sftp.NewServer(ch, opts...)
		if err != nil {
			return
		}
		_ = srv.Serve()
		_ = srv.Close()
	}
}

// NewClientKey makes a client key pair: the private key in OpenSSH PEM
// form (the MFA caching key as the platform gives it) and its public key.
func NewClientKey(t testing.TB) (keyPEM []byte, pub ssh.PublicKey) {
	t.Helper()
	p, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	pub, err = ssh.NewPublicKey(p)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(block), pub
}

// NewHostKey makes a host key: "ed25519", "ecdsa" (P-256) or "rsa" (2048).
func NewHostKey(t testing.TB, kind string) ssh.Signer {
	t.Helper()
	var key any
	var err error
	switch kind {
	case "ed25519":
		_, key, err = ed25519.GenerateKey(rand.Reader)
	case "ecdsa":
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case "rsa":
		key, err = rsa.GenerateKey(rand.Reader, 2048)
	default:
		t.Fatalf("unknown host key type %q", kind)
	}
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

// ClosedPort is a port of 127.0.0.1 that refuses every connection: held by
// the test (a port merely closed could be taken by another listener
// meanwhile), each connection is reset at once.
func ClosedPort(t testing.TB) int {
	t.Helper()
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
			if tc, ok := c.(*net.TCPConn); ok {
				_ = tc.SetLinger(0) // RST, not FIN
			}
			_ = c.Close()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}
