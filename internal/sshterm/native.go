package sshterm

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"privsock/internal/i18n"
	"privsock/internal/netproxy"
)

type nativeSession struct {
	client  *ssh.Client
	session *ssh.Session
	stdin   io.WriteCloser
	done    chan struct{}
	once    sync.Once
}

func (s *nativeSession) write(data []byte) error {
	_, err := s.stdin.Write(data)
	return err
}

func (s *nativeSession) resize(cols, rows int) error {
	return s.session.WindowChange(rows, cols)
}

func (s *nativeSession) close() {
	s.once.Do(func() {
		close(s.done)
		s.session.Close()
		s.client.Close()
	})
}

// gatewayAuth offers the MFA caching key, then answers the keyboard-interactive
// round the gateway uses to complete it (OpenSSH does the same). Questions
// cannot be answered without a user: they make the authentication fail.
func gatewayAuth(signer ssh.Signer) []ssh.AuthMethod {
	return []ssh.AuthMethod{
		ssh.PublicKeys(signer),
		ssh.KeyboardInteractive(func(_, instruction string, questions []string, _ []bool) ([]string, error) {
			if len(questions) > 0 {
				return nil, i18n.Errorf("ssh.gateway_requesting_input", instruction, strings.Join(questions, " "))
			}
			return []string{}, nil
		}),
	}
}

// hostKeyCallback implements trust-on-first-use against a private known_hosts
// file: unknown hosts are recorded, changed keys are rejected. algos are the
// host key algorithms of the keys pinned for addr (nil: none pinned).
func (m *Manager) hostKeyCallback(addr string) (cb ssh.HostKeyCallback, algos []string, err error) {
	if _, err := os.Stat(m.knownHosts); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(m.knownHosts, nil, 0o600); err != nil {
			return nil, nil, err
		}
	}
	check, err := knownhosts.New(m.knownHosts)
	if err != nil {
		return nil, nil, err
	}
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		err := check(hostname, remote, key)
		var keyErr *knownhosts.KeyError
		if errors.As(err, &keyErr) && len(keyErr.Want) == 0 {
			f, ferr := os.OpenFile(m.knownHosts, os.O_APPEND|os.O_WRONLY, 0o600)
			if ferr != nil {
				return ferr
			}
			defer f.Close()
			_, ferr = f.WriteString(knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key) + "\n")
			return ferr
		}
		if errors.As(err, &keyErr) {
			return i18n.Errorf("ssh.host_key_has_changed", hostname, m.knownHosts)
		}
		return err
	}, pinnedAlgorithms(check, addr), nil
}

// pinnedAlgorithms lists the host key algorithms of the keys pinned for addr
// (nil when none is). OpenSSH pins ed25519 when the server has it, while
// x/crypto prefers ECDSA, then RSA: asking the server for the pinned types
// keeps a key pinned with one engine valid with the other.
func pinnedAlgorithms(check ssh.HostKeyCallback, addr string) []string {
	// A key never pinned: the answer lists the keys pinned for addr.
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil
	}
	probe, err := ssh.NewPublicKey(pub)
	if err != nil {
		return nil
	}
	var keyErr *knownhosts.KeyError
	if !errors.As(check(addr, &net.TCPAddr{IP: net.IPv4zero}, probe), &keyErr) {
		return nil
	}
	var algos []string
	for _, k := range keyErr.Want {
		formats := []string{k.Key.Type()}
		if formats[0] == ssh.KeyAlgoRSA {
			formats = []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
		}
		for _, a := range formats {
			if !slices.Contains(algos, a) {
				algos = append(algos, a)
			}
		}
	}
	return algos
}

// refusedAuth tells whether a failed handshake is the gateway refusing the
// key (or the user of the connection string). x/crypto says "unable to
// authenticate … no supported methods remain", or, when the
// keyboard-interactive round gets a failure at once, "unexpected message
// type 51" (51 = SSH_MSG_USERAUTH_FAILURE).
func refusedAuth(err error) bool {
	s := err.Error()
	return strings.Contains(s, "unable to authenticate") || strings.Contains(s, "no supported methods remain") ||
		strings.Contains(s, "unexpected message type 51 ")
}

// dialNative connects to the gateway with the native engine (terminal and
// SFTP sessions).
func (m *Manager) dialNative(p Params) (*ssh.Client, error) {
	signer, err := ssh.ParsePrivateKey(p.PrivateKey)
	if err != nil {
		return nil, i18n.Errorf("ssh.invalid_mfa_caching_ssh", err)
	}
	addr := net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
	hostKeys, algos, err := m.hostKeyCallback(addr)
	if err != nil {
		return nil, err
	}
	cfg := &ssh.ClientConfig{
		User:              p.User,
		Auth:              gatewayAuth(signer),
		HostKeyCallback:   hostKeys,
		HostKeyAlgorithms: algos,
		Timeout:           20 * time.Second,
	}
	client, err := dialSSH(addr, cfg)
	if err != nil {
		if refusedAuth(err) {
			return nil, i18n.Errorf("ssh.connection_to_refused_key", addr, signer.PublicKey().Type(), err)
		}
		return nil, i18n.Errorf("ssh.unable_to_connect_to", addr, err)
	}
	p.stage(StageSession)
	return client, nil
}

func (m *Manager) openNative(ms *session, p Params) (backend, error) {
	client, err := m.dialNative(p)
	if err != nil {
		return nil, err
	}
	sess, err := client.NewSession()
	if err != nil {
		client.Close()
		return nil, err
	}
	fail := func(err error) (backend, error) {
		sess.Close()
		client.Close()
		return nil, err
	}
	modes := ssh.TerminalModes{ssh.ECHO: 1, ssh.TTY_OP_ISPEED: 115200, ssh.TTY_OP_OSPEED: 115200}
	if err := sess.RequestPty("xterm-256color", p.Rows, p.Cols, modes); err != nil {
		return fail(i18n.Errorf("ssh.terminal_allocation_refused", err))
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		return fail(err)
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		return fail(err)
	}
	stderr, err := sess.StderrPipe()
	if err != nil {
		return fail(err)
	}
	if err := sess.Shell(); err != nil {
		return fail(i18n.Errorf("ssh.shell_request_refused", err))
	}
	p.stage(StageReady)

	s := &nativeSession{client: client, session: sess, stdin: stdin, done: make(chan struct{})}
	go m.pump(ms, stdout)
	go m.pump(ms, stderr)

	// Keepalives prevent idle disconnections by NAT/firewalls.
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-s.done:
				return
			case <-t.C:
				if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
					return
				}
			}
		}
	}()

	go func() {
		err := sess.Wait()
		reason := i18n.T("ssh.session_ended")
		var exitErr *ssh.ExitError
		if errors.As(err, &exitErr) {
			reason = i18n.Tf("ssh.session_ended_code", exitErr.ExitStatus())
		} else if err != nil {
			reason = i18n.Tf("ssh.connection_lost", err.Error())
		}
		m.finished(ms, reason)
	}()
	return s, nil
}

// pump forwards a stream to the UI until it ends. Output of a session that
// is no longer the live one of its ID (closed, or replaced) is dropped.
func (m *Manager) pump(s *session, r io.Reader) {
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 && m.current(s) {
			m.output(s, buf[:n])
		}
		if err != nil {
			return
		}
	}
}

// dialSSH is ssh.Dial through the network proxy when one applies.
func dialSSH(addr string, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	conn, err := netproxy.Dial(ctx, "tcp", addr)
	cancel()
	if err != nil {
		return nil, err
	}
	// The handshake has the same time limit as ssh.Dial's.
	_ = conn.SetDeadline(time.Now().Add(cfg.Timeout))
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}
