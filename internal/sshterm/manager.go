// Package sshterm runs SSH sessions inside the application (rendered by
// xterm.js in the UI) using the PAM MFA caching key.
//
// Two engines are available:
//   - "openssh" (default): the system OpenSSH client runs in a pseudo-terminal
//     (PTY on Unix, ConPTY on Windows). Same behaviour as the vendor SDK.
//   - "native": golang.org/x/crypto/ssh, no external dependency.
package sshterm

import (
	"path/filepath"
	"sync"
	"sync/atomic"

	"pam-desktop-manager/internal/i18n"
)

// Engines.
const (
	EngineOpenSSH = "openssh"
	EngineNative  = "native"
)

// Events receives the session output and lifecycle notifications.
type Events interface {
	Data(sessionID string, data []byte)
	Closed(sessionID string, reason string)
}

// Params describe an SSH connection through the PAM gateway.
type Params struct {
	Engine     string
	SSHPath    string // OpenSSH client, "ssh" by default
	Host       string
	Port       int
	User       string
	PrivateKey []byte
	Cols, Rows int
	// Command runs another terminal program instead of ssh (e.g. psql).
	Command *Command
}

// Command is a program run in a pseudo-terminal.
type Command struct {
	Path string // looked up in the PATH
	Args []string
	Env  []string // added to the environment (secrets: never on the command line)
}

// backend is one running session, whatever the engine.
type backend interface {
	write(data []byte) error
	resize(cols, rows int) error
	// close terminates the session; it must be idempotent.
	close()
}

type session struct {
	b    backend
	once sync.Once
}

// Manager owns the embedded SSH sessions.
type Manager struct {
	mu         sync.Mutex
	sessions   map[string]*session
	events     Events
	knownHosts string
	// diagnostics enables the SFTP log (see SetDiagnostics).
	diagnostics atomic.Bool
}

// NewManager creates a manager storing gateway host keys in dataDir/known_hosts.
func NewManager(dataDir string, events Events) *Manager {
	return &Manager{
		sessions:   map[string]*session{},
		events:     events,
		knownHosts: filepath.Join(dataDir, "known_hosts"),
	}
}

// Open connects and starts an interactive shell. Output is delivered through Events.
func (m *Manager) Open(id string, p Params) error {
	if p.Cols <= 0 {
		p.Cols = 120
	}
	if p.Rows <= 0 {
		p.Rows = 32
	}
	// The backend is registered before it starts producing output so that an
	// immediate exit (e.g. authentication refused) is reported as Closed.
	s := &session{}
	m.mu.Lock()
	m.sessions[id] = s
	m.mu.Unlock()

	var b backend
	var err error
	if p.Command != nil {
		b, err = m.openCommand(id, p)
	} else if p.Engine == EngineNative {
		b, err = m.openNative(id, p)
	} else {
		b, err = m.openOpenSSH(id, p)
	}
	if err != nil {
		m.mu.Lock()
		delete(m.sessions, id)
		m.mu.Unlock()
		return err
	}
	m.mu.Lock()
	s.b = b
	m.mu.Unlock()
	return nil
}

func (m *Manager) get(id string) (backend, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok || s.b == nil {
		return nil, false
	}
	return s.b, true
}

// Write sends user input to the session.
func (m *Manager) Write(id string, data []byte) error {
	b, ok := m.get(id)
	if !ok {
		return i18n.Error("ssh.session_closed_2")
	}
	return b.write(data)
}

// Resize propagates the terminal size.
func (m *Manager) Resize(id string, cols, rows int) error {
	b, ok := m.get(id)
	if !ok {
		return nil
	}
	return b.resize(cols, rows)
}

// finished is called by the backends when the session ends on its own.
func (m *Manager) finished(id, reason string) {
	m.mu.Lock()
	s, ok := m.sessions[id]
	delete(m.sessions, id)
	m.mu.Unlock()
	if !ok {
		return
	}
	s.once.Do(func() {
		if s.b != nil {
			s.b.close()
		}
		m.events.Closed(id, reason)
	})
}

// Close terminates a session.
func (m *Manager) Close(id string) {
	m.finished(id, i18n.T("ssh.session_closed"))
}

// Count returns the number of open sessions.
func (m *Manager) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// CloseAll terminates every session.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.Close(id)
	}
}
