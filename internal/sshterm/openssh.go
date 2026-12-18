package sshterm

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aymanbagabas/go-pty"

	"privsock/internal/i18n"
	"privsock/internal/netproxy"
)

type opensshSession struct {
	pty     pty.Pty
	cmd     *pty.Cmd
	cleanup func() // removes the key file, or Command.Cleanup
	once    sync.Once
}

func (s *opensshSession) write(data []byte) error {
	_, err := s.pty.Write(data)
	return err
}

func (s *opensshSession) resize(cols, rows int) error {
	return s.pty.Resize(cols, rows)
}

func (s *opensshSession) close() {
	s.once.Do(func() {
		if s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
		_ = s.pty.Close()
		if s.cleanup != nil {
			s.cleanup()
		}
	})
}

// keyFilePattern names the temporary key files (also used by the external
// terminal launcher, internal/launch).
const keyFilePattern = "pam_ssh_key_*"

// staleKeyAge is the age from which a key file is considered left behind by
// a run that did not end normally: OpenSSH reads the key when it connects,
// and the external terminal's copy is deleted after 2 minutes.
const staleKeyAge = time.Hour

// writeKey stages the key in a private temp file: OpenSSH needs a path for -i.
// os.CreateTemp creates it with mode 0600.
func writeKey(key []byte) (string, error) {
	f, err := os.CreateTemp("", keyFilePattern)
	if err != nil {
		return "", err
	}
	path := f.Name()
	_, werr := f.Write(key)
	if err := errors.Join(werr, f.Close()); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

// keySweepDir is the folder NewManager sweeps of stale key files: the
// temporary folder writeKey uses (replaced in the tests).
var keySweepDir = os.TempDir

// sweepStaleKeys removes the key files of dir older than maxAge.
func sweepStaleKeys(dir string, maxAge time.Duration) {
	paths, _ := filepath.Glob(filepath.Join(dir, keyFilePattern))
	for _, p := range paths {
		if info, err := os.Lstat(p); err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) > maxAge {
			_ = os.Remove(p)
		}
	}
}

// prepareOpenSSH resolves the OpenSSH client and writes the key file;
// cleanup removes it.
func prepareOpenSSH(p Params) (resolved, keyPath string, cleanup func(), err error) {
	sshPath := p.SSHPath
	if sshPath == "" {
		sshPath = "ssh"
	}
	resolved, err = exec.LookPath(sshPath)
	if err != nil {
		return "", "", nil, i18n.Errorf("ssh.openssh_client_not_found", sshPath)
	}
	keyPath, err = writeKey(p.PrivateKey)
	if err != nil {
		return "", "", nil, err
	}
	return resolved, keyPath, func() { _ = os.Remove(keyPath) }, nil
}

// opensshConfigFile, when set, is given to OpenSSH with -F ("none" in the
// tests: no ~/.ssh/config nor system configuration). Empty in the
// application: the user's configuration applies, as with ssh itself.
var opensshConfigFile = ""

// commonOpenSSHArgs are the options shared by terminal and SFTP sessions
// to host:port (through the network proxy when one applies: ProxyCommand).
func commonOpenSSHArgs(keyPath, knownHosts, host string, port int) []string {
	var args []string
	if opensshConfigFile != "" {
		args = append(args, "-F", opensshConfigFile)
	}
	args = append(args,
		"-i", keyPath,
		"-o", "IdentitiesOnly=yes",
		"-o", "IdentityAgent=none",
		// Quoted: the default data dir contains spaces on macOS ("Application Support").
		"-o", `UserKnownHostsFile="`+filepath.ToSlash(knownHosts)+`"`,
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "ServerAliveInterval=30",
		"-p", strconv.Itoa(port),
	)
	if pc := netproxy.OpenSSHProxyCommand(host, port); pc != "" {
		args = append(args, "-o", "ProxyCommand="+pc)
	}
	return args
}

// OpenSSHArgs builds the ssh command line used for embedded sessions.
func OpenSSHArgs(keyPath, knownHosts, user, host string, port int) []string {
	return append(commonOpenSSHArgs(keyPath, knownHosts, host, port), "-t", user+"@"+host)
}

// openCommand runs p.Command in a pseudo-terminal (e.g. the psql client).
func (m *Manager) openCommand(ms *session, p Params) (backend, error) {
	ok := false
	defer func() {
		if !ok && p.Command.Cleanup != nil {
			p.Command.Cleanup()
		}
	}()
	resolved, err := exec.LookPath(p.Command.Path)
	if err != nil {
		return nil, i18n.Errorf("ssh.program_not_found_install", p.Command.Path)
	}
	pt, err := pty.New()
	if err != nil {
		return nil, i18n.Errorf("ssh.unable_to_create_pseudo", err)
	}
	_ = pt.Resize(p.Cols, p.Rows)
	cmd := pt.Command(resolved, p.Command.Args...)
	cmd.Env = append(append(os.Environ(), "TERM=xterm-256color"), p.Command.Env...)
	if err := cmd.Start(); err != nil {
		pt.Close()
		return nil, i18n.Errorf("ssh.cannot_start", p.Command.Path, err)
	}
	s := &opensshSession{pty: pt, cmd: cmd, cleanup: p.Command.Cleanup}
	ok = true
	var out io.Reader = pt
	if p.Command.Prompt != "" {
		out = &promptAnswerer{r: pt, w: pt, prompt: p.Command.Prompt, answer: p.Command.Answer}
	}
	m.watchReader(ms, out, cmd, "")
	return s, nil
}

// promptAnswerer types an answer once the output shows a prompt.
type promptAnswerer struct {
	r              io.Reader
	w              io.Writer
	prompt, answer string
	tail           string
	done           bool
}

func (a *promptAnswerer) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	if !a.done && n > 0 {
		a.tail += string(p[:n])
		if strings.Contains(a.tail, a.prompt) {
			a.done = true
			_, _ = a.w.Write([]byte(a.answer + "\r"))
			a.tail = ""
		} else if len(a.tail) > 512 {
			a.tail = a.tail[len(a.tail)-512:]
		}
	}
	return n, err
}

// watchReader pumps the output of a pseudo-terminal program, read from r (the
// pseudo-terminal, or a reader over it), and reports its end. sshExit names
// the program for the exit code 255 of ssh ("" otherwise).
func (m *Manager) watchReader(ms *session, r io.Reader, cmd *pty.Cmd, sshExit string) {
	pumped := make(chan struct{})
	go func() {
		m.pump(ms, r)
		close(pumped)
	}()
	go func() {
		err := cmd.Wait()
		// Let the last output (typically the program's error message) reach
		// the UI before reporting the end of the session.
		select {
		case <-pumped:
		case <-time.After(500 * time.Millisecond):
		}
		reason := i18n.T("ssh.session_ended")
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if exitErr.ExitCode() == 255 && sshExit != "" {
				reason = i18n.T("ssh.ssh_connection_failed_code")
			} else {
				reason = i18n.Tf("ssh.session_ended_code", exitErr.ExitCode())
			}
		} else if err != nil {
			reason = i18n.Tf("ssh.session_interrupted", err.Error())
		}
		m.finished(ms, reason)
	}()
}

func (m *Manager) openOpenSSH(ms *session, p Params) (backend, error) {
	resolved, keyPath, cleanup, err := prepareOpenSSH(p)
	if err != nil {
		return nil, err
	}
	pt, err := pty.New()
	if err != nil {
		cleanup()
		return nil, i18n.Errorf("ssh.unable_to_create_pseudo", err)
	}
	_ = pt.Resize(p.Cols, p.Rows)
	cmd := pt.Command(resolved, OpenSSHArgs(keyPath, m.knownHosts, p.User, p.Host, p.Port)...)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	if err := cmd.Start(); err != nil {
		pt.Close()
		cleanup()
		return nil, i18n.Errorf("ssh.unable_to_launch_ssh", err)
	}
	s := &opensshSession{pty: pt, cmd: cmd, cleanup: cleanup}
	// The client authenticates on its own: the session is ready at its first
	// output (the remote shell, or the client's error before it exits).
	m.watchReader(ms, &firstOutput{r: pt, fn: func() { p.stage(StageReady) }}, cmd, "ssh")
	return s, nil
}

// firstOutput calls fn once, at the first bytes read from r.
type firstOutput struct {
	r    io.Reader
	fn   func()
	done bool
}

func (f *firstOutput) Read(b []byte) (int, error) {
	n, err := f.r.Read(b)
	if n > 0 && !f.done {
		f.done = true
		f.fn()
	}
	return n, err
}
