package sshterm

import (
	"errors"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"pam-desktop-manager/internal/i18n"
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
				return nil, i18n.Errorf("la passerelle demande une saisie : %s %s", instruction, strings.Join(questions, " "))
			}
			return []string{}, nil
		}),
	}
}

// hostKeyCallback implements trust-on-first-use against a private known_hosts
// file: unknown hosts are recorded, changed keys are rejected.
func (m *Manager) hostKeyCallback() (ssh.HostKeyCallback, error) {
	if _, err := os.Stat(m.knownHosts); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(m.knownHosts, nil, 0o600); err != nil {
			return nil, err
		}
	}
	check, err := knownhosts.New(m.knownHosts)
	if err != nil {
		return nil, err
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
			return i18n.Errorf("la clé d'hôte de %s a changé ! Connexion refusée (vérifiez %s)", hostname, m.knownHosts)
		}
		return err
	}, nil
}

func (m *Manager) openNative(id string, p Params) (backend, error) {
	signer, err := ssh.ParsePrivateKey(p.PrivateKey)
	if err != nil {
		return nil, i18n.Errorf("clé SSH MFA caching invalide : %w", err)
	}
	hostKeys, err := m.hostKeyCallback()
	if err != nil {
		return nil, err
	}
	cfg := &ssh.ClientConfig{
		User:            p.User,
		Auth:            gatewayAuth(signer),
		HostKeyCallback: hostKeys,
		Timeout:         20 * time.Second,
	}
	addr := net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
	client, err := ssh.Dial("tcp", addr, cfg)
	if err != nil {
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, i18n.Errorf("connexion à %s refusée (clé %s) : %w — essayez le moteur OpenSSH dans les paramètres SSH", addr, signer.PublicKey().Type(), err)
		}
		return nil, i18n.Errorf("connexion à %s impossible : %w", addr, err)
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
		return fail(i18n.Errorf("allocation du terminal refusée : %w", err))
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
		return fail(i18n.Errorf("ouverture du shell refusée : %w", err))
	}

	s := &nativeSession{client: client, session: sess, stdin: stdin, done: make(chan struct{})}
	go m.pump(id, stdout)
	go m.pump(id, stderr)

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
		reason := i18n.T("Session terminée")
		var exitErr *ssh.ExitError
		if errors.As(err, &exitErr) {
			reason = i18n.Tf("Session terminée (code %d)", exitErr.ExitStatus())
		} else if err != nil {
			reason = i18n.Tf("Connexion perdue : %s", err.Error())
		}
		m.finished(id, reason)
	}()
	return s, nil
}

// pump forwards a stream to the UI until it ends.
func (m *Manager) pump(id string, r io.Reader) {
	buf := make([]byte, 32*1024)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			m.events.Data(id, append([]byte(nil), buf[:n]...))
		}
		if err != nil {
			return
		}
	}
}
