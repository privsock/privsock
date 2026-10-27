package sshterm

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/aymanbagabas/go-pty"

	"pam-desktop-manager/internal/i18n"
)

type opensshSession struct {
	pty     pty.Pty
	cmd     *pty.Cmd
	keyPath string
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
		if s.keyPath != "" {
			_ = os.Remove(s.keyPath)
		}
	})
}

// writeKey stages the key in a private temp file: OpenSSH needs a path for -i.
func writeKey(key []byte) (string, error) {
	f, err := os.CreateTemp("", "pam_ssh_key_*")
	if err != nil {
		return "", err
	}
	path := f.Name()
	_, werr := f.Write(key)
	cerr := f.Close()
	if err := errors.Join(werr, cerr, os.Chmod(path, 0o600)); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

// commonOpenSSHArgs are the options shared by terminal and SFTP sessions.
func commonOpenSSHArgs(keyPath, knownHosts string, port int) []string {
	return []string{
		"-i", keyPath,
		"-o", "IdentitiesOnly=yes",
		"-o", "IdentityAgent=none",
		// Quoted: the default data dir contains spaces on macOS ("Application Support").
		"-o", `UserKnownHostsFile="` + filepath.ToSlash(knownHosts) + `"`,
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "ServerAliveInterval=30",
		"-p", strconv.Itoa(port),
	}
}

// OpenSSHArgs builds the ssh command line used for embedded sessions.
func OpenSSHArgs(keyPath, knownHosts, user, host string, port int) []string {
	return append(commonOpenSSHArgs(keyPath, knownHosts, port), "-t", user+"@"+host)
}

// openCommand runs p.Command in a pseudo-terminal (e.g. the psql client).
func (m *Manager) openCommand(id string, p Params) (backend, error) {
	resolved, err := exec.LookPath(p.Command.Path)
	if err != nil {
		return nil, i18n.Errorf("programme introuvable (%s) : installez-le ou indiquez son chemin dans les paramètres", p.Command.Path)
	}
	pt, err := pty.New()
	if err != nil {
		return nil, i18n.Errorf("création du pseudo-terminal impossible : %w", err)
	}
	_ = pt.Resize(p.Cols, p.Rows)
	cmd := pt.Command(resolved, p.Command.Args...)
	cmd.Env = append(append(os.Environ(), "TERM=xterm-256color"), p.Command.Env...)
	if err := cmd.Start(); err != nil {
		pt.Close()
		return nil, i18n.Errorf("lancement de %s impossible : %w", p.Command.Path, err)
	}
	s := &opensshSession{pty: pt, cmd: cmd}
	m.watch(id, pt, cmd, "")
	return s, nil
}

// watch pumps the output of a pseudo-terminal program and reports its end.
// sshExit names the program for the exit code 255 of ssh ("" otherwise).
func (m *Manager) watch(id string, pt pty.Pty, cmd *pty.Cmd, sshExit string) {
	pumped := make(chan struct{})
	go func() {
		m.pump(id, pt)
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
		reason := i18n.T("Session terminée")
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if exitErr.ExitCode() == 255 && sshExit != "" {
				reason = i18n.T("Échec de la connexion SSH (code 255) : voir le message de ssh ci-dessus")
			} else {
				reason = i18n.Tf("Session terminée (code %d)", exitErr.ExitCode())
			}
		} else if err != nil {
			reason = i18n.Tf("Session interrompue : %s", err.Error())
		}
		m.finished(id, reason)
	}()
}

func (m *Manager) openOpenSSH(id string, p Params) (backend, error) {
	sshPath := p.SSHPath
	if sshPath == "" {
		sshPath = "ssh"
	}
	resolved, err := exec.LookPath(sshPath)
	if err != nil {
		return nil, i18n.Errorf("client OpenSSH introuvable (%s) : installez-le ou choisissez le moteur natif dans les paramètres SSH", sshPath)
	}
	keyPath, err := writeKey(p.PrivateKey)
	if err != nil {
		return nil, err
	}
	pt, err := pty.New()
	if err != nil {
		os.Remove(keyPath)
		return nil, i18n.Errorf("création du pseudo-terminal impossible : %w", err)
	}
	_ = pt.Resize(p.Cols, p.Rows)
	cmd := pt.Command(resolved, OpenSSHArgs(keyPath, m.knownHosts, p.User, p.Host, p.Port)...)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	if err := cmd.Start(); err != nil {
		pt.Close()
		os.Remove(keyPath)
		return nil, i18n.Errorf("lancement de ssh impossible : %w", err)
	}
	s := &opensshSession{pty: pt, cmd: cmd, keyPath: keyPath}
	m.watch(id, pt, cmd, "ssh")
	return s, nil
}
