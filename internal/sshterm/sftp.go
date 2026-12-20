package sshterm

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"

	"privsock/internal/i18n"
	"privsock/internal/osutil"
)

// SFTP is an SFTP session through the gateway.
type SFTP struct {
	*sftp.Client
	closeFn func()
}

// Close ends the session (and the ssh process with the OpenSSH engine).
func (s *SFTP) Close() { s.closeFn() }

var sftpOptions = []sftp.ClientOption{sftp.UseConcurrentWrites(true), sftp.UseConcurrentReads(true)}

// OpenSFTP starts the "sftp" subsystem with the same engine and key as the
// terminal sessions. With OpenSSH, the system client carries the protocol
// over its standard input / output (ssh -s ... sftp).
func (m *Manager) OpenSFTP(p Params) (*SFTP, error) {
	if p.Engine == EngineNative {
		return m.openSFTPNative(p)
	}
	return m.openSFTPOpenSSH(p)
}

// openSSHSFTPArgs builds the ssh command line of an SFTP session.
func openSSHSFTPArgs(keyPath, knownHosts, user, host string, port int) []string {
	// No BatchMode: the gateway completes the MFA caching key authentication
	// with a keyboard-interactive round (without questions), which BatchMode
	// disables.
	return append(commonOpenSSHArgs(keyPath, knownHosts, host, port),
		"-o", "PreferredAuthentications=publickey,keyboard-interactive",
		"-o", "NumberOfPasswordPrompts=1",
		"-s", user+"@"+host, "sftp")
}

// sshWaitDelay bounds how long closing an SFTP session waits for ssh's
// output pipes once ssh has exited.
const sshWaitDelay = 2 * time.Second

// sftpOpenTimeout bounds the SFTP handshake: a gateway that accepts the
// subsystem but never answers it must not leave the tab waiting forever.
var sftpOpenTimeout = 30 * time.Second

func (m *Manager) openSFTPOpenSSH(p Params) (*SFTP, error) {
	resolved, keyPath, cleanup, err := prepareOpenSSH(p)
	if err != nil {
		return nil, err
	}
	args := openSSHSFTPArgs(keyPath, m.knownHosts, p.User, p.Host, p.Port)
	if m.diagnostics.Load() {
		args = append([]string{"-v"}, args...) // ssh's details for the diagnostic log
	}
	cmd := exec.Command(resolved, args...)
	osutil.HideWindow(cmd)
	stderr := &capped{max: 64 << 10}
	cmd.Stderr = stderr
	// A child of ssh (the network proxy's ProxyCommand) may keep its error
	// output open once ssh is gone: Wait does not wait for it longer.
	cmd.WaitDelay = sshWaitDelay
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cleanup()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cleanup()
		return nil, err
	}
	started := time.Now()
	if err := cmd.Start(); err != nil {
		cleanup()
		return nil, i18n.Errorf("ssh.unable_to_launch_ssh", err)
	}
	var once sync.Once
	stop := func() {
		once.Do(func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			cleanup()
		})
	}
	// The first bytes the gateway sends tell what went wrong when they are
	// not an SFTP version packet (a banner or a shell, for instance).
	head := &capped{max: 512}
	type result struct {
		c   *sftp.Client
		err error
	}
	done := make(chan result, 1)
	go func() {
		c, err := sftp.NewClientPipe(io.TeeReader(stdout, head), stdin, sftpOptions...)
		done <- result{c, err}
	}()
	var res result
	select {
	case res = <-done:
	case <-time.After(sftpOpenTimeout):
		stop() // unblocks NewClientPipe
		<-done
		res.err = i18n.Errorf("ssh.no_sftp_response_after", sftpOpenTimeout)
	}
	if res.err != nil {
		// The SFTP client stopped at the first 4 bytes: read a little more
		// of the reply for the diagnostic.
		drained := make(chan struct{})
		go func() {
			_, _ = io.CopyN(head, stdout, 512)
			close(drained)
		}()
		select {
		case <-drained:
		case <-time.After(time.Second):
		}
		stop()
		m.logSFTP(p, args, started, res.err, stderr.String(), head.Bytes())
		return nil, sftpError(res.err, stderr.String(), head.Bytes())
	}
	m.logSFTP(p, args, started, nil, stderr.String(), nil)
	stderr.Stop() // the session is up: stop collecting ssh's debug output
	p.stage(StageReady)
	return &SFTP{Client: res.c, closeFn: func() {
		res.c.Close()
		stop()
	}}, nil
}

// sftpError explains a failed SFTP start: ssh's own error lines first.
func sftpError(err error, stderr string, head []byte) error {
	var lines []string
	for _, l := range strings.Split(stderr, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "debug") && !strings.HasPrefix(l, "OpenSSH_") &&
			!strings.HasPrefix(l, "Warning: Permanently added") && !strings.HasPrefix(l, "Authenticated to") &&
			!strings.HasPrefix(l, "Transferred:") && !strings.HasPrefix(l, "Bytes per second") {
			lines = append(lines, l)
		}
	}
	msg := err.Error()
	if len(lines) > 0 {
		msg = strings.Join(lines, " · ")
	}
	if len(head) > 0 {
		msg += i18n.Tf("ssh.server_replied_instead_sftp", printable(head, 160))
	}
	return i18n.Errorf("ssh.cannot_open_sftp_session", msg)
}

func printable(b []byte, max int) string {
	s := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' || (r >= 0x20 && r != 0x7f && r != 0xfffd) {
			return r
		}
		return '.'
	}, string(b))
	if len(s) > max {
		s = s[:max] + "…"
	}
	return s
}

func (m *Manager) sftpLogPath() string { return filepath.Join(filepath.Dir(m.knownHosts), SFTPLogName) }

// SFTPLogName is the diagnostic log of SFTP starts, in the data directory.
const SFTPLogName = "sftp.log"

// SetDiagnostics enables the SFTP diagnostic log (settings → Diagnostic).
func (m *Manager) SetDiagnostics(on bool) { m.diagnostics.Store(on) }

// logSFTP appends the outcome of an SFTP start (never the key) to sftp.log,
// when diagnostics are enabled.
func (m *Manager) logSFTP(p Params, args []string, started time.Time, err error, stderr string, head []byte) {
	if !m.diagnostics.Load() {
		return
	}
	f, ferr := os.OpenFile(m.sftpLogPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if ferr != nil {
		return
	}
	defer f.Close()
	status := "OK"
	if err != nil {
		status = "FAILED: " + err.Error()
	}
	fmt.Fprintf(f, "==== %s  %s (%s)\nssh %s\n", started.Format(time.RFC3339), status, time.Since(started).Round(time.Millisecond), strings.Join(args, " "))
	if len(head) > 0 {
		fmt.Fprintf(f, "--- first bytes received: %q\n", head)
	}
	fmt.Fprintf(f, "--- ssh error output:\n%s\n", stderr)
}

// capped keeps the first max bytes written (thread safe).
type capped struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	max     int
	stopped bool
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.stopped && c.buf.Len() < c.max {
		c.buf.Write(p[:min(len(p), c.max-c.buf.Len())])
	}
	return len(p), nil
}

func (c *capped) Stop() {
	c.mu.Lock()
	c.stopped = true
	c.buf = bytes.Buffer{}
	c.mu.Unlock()
}

func (c *capped) String() string { return string(c.Bytes()) }

func (c *capped) Bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return bytes.Clone(c.buf.Bytes())
}

func (m *Manager) openSFTPNative(p Params) (*SFTP, error) {
	conn, err := m.dialNative(p)
	if err != nil {
		return nil, err
	}
	type result struct {
		c   *sftp.Client
		err error
	}
	done := make(chan result, 1)
	go func() {
		c, err := sftp.NewClient(conn, sftpOptions...)
		done <- result{c, err}
	}()
	var res result
	select {
	case res = <-done:
	case <-time.After(sftpOpenTimeout):
		conn.Close() // unblocks NewClient
		<-done
		res.err = i18n.Errorf("ssh.no_sftp_response_after", sftpOpenTimeout)
	}
	client, err := res.c, res.err
	if err != nil {
		conn.Close()
		return nil, i18n.Errorf("ssh.sftp_session_refused", err)
	}
	p.stage(StageReady)
	return &SFTP{Client: client, closeFn: func() {
		client.Close()
		conn.Close()
	}}, nil
}
