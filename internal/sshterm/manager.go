// Package sshterm runs SSH sessions inside the application (rendered by
// xterm.js in the UI) using the PAM MFA caching key.
//
// Two engines are available:
//   - "openssh" (default): the system OpenSSH client runs in a pseudo-terminal
//     (PTY on Unix, ConPTY on Windows). Same behaviour as the vendor SDK.
//   - "native": golang.org/x/crypto/ssh, no external dependency.
package sshterm

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"privsock/internal/i18n"
)

// Engines.
const (
	EngineOpenSSH = "openssh"
	EngineNative  = "native"
)

// Events receives the session output and lifecycle notifications.
type Events interface {
	// Data delivers output; end is the session's output offset just after
	// it (see Scrollback).
	Data(sessionID string, data []byte, end int64)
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
	// OnStage (optional) reports the progress of the connection:
	// StageSession once the gateway accepted the key (native engine only:
	// OpenSSH authenticates inside the client), then StageReady once the
	// shell or the SFTP subsystem is usable (with OpenSSH, at the first
	// output of the terminal). Not called for Command.
	OnStage func(stage string)
}

// Connection stages reported through Params.OnStage.
const (
	StageSession = "session"
	StageReady   = "ready"
)

func (p Params) stage(s string) {
	if p.OnStage != nil {
		p.OnStage(s)
	}
}

// Command is a program run in a pseudo-terminal.
type Command struct {
	Path string // looked up in the PATH
	Args []string
	Env  []string // added to the environment (secrets: never on the command line)
	// Answer is typed once when the program prints Prompt (a password asked
	// by a client that reads no environment variable, e.g. sqlplus): typed
	// after the prompt, when the program has turned the echo off.
	Prompt, Answer string
	// Cleanup runs when the session ends (e.g. removes a temporary wallet).
	Cleanup func()
}

// backend is one running session, whatever the engine.
type backend interface {
	write(data []byte) error
	resize(cols, rows int) error
	// close terminates the session; it must be idempotent.
	close()
}

// session is one entry of Manager.sessions. An ID can be reused by a new
// session once the previous one ended: backends report on their own session
// (pointer), never on the ID.
type session struct {
	id   string
	b    backend // guarded by Manager.mu; nil while opening
	done bool    // guarded by Manager.mu: closed or ended
	once sync.Once
	out  *ring // recent output (Scrollback)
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
// It removes the key files left behind by a previous run that did not end
// normally.
func NewManager(dataDir string, events Events) *Manager {
	sweepStaleKeys(os.TempDir(), staleKeyAge)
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
	// The session is registered before its backend starts producing output
	// so that an immediate exit (e.g. authentication refused) is reported as
	// Closed.
	s := &session{id: id, out: newRing(ScrollbackSize)}
	m.mu.Lock()
	old := m.sessions[id]
	m.sessions[id] = s
	m.mu.Unlock()
	if old != nil {
		// The ID now belongs to the new session: the old one ends silently.
		m.finished(old, "")
	}

	var b backend
	var err error
	if p.Command != nil {
		b, err = m.openCommand(s, p)
	} else if p.Engine == EngineNative {
		b, err = m.openNative(s, p)
	} else {
		b, err = m.openOpenSSH(s, p)
	}
	if err != nil {
		m.mu.Lock()
		if m.sessions[id] == s {
			delete(m.sessions, id)
		}
		s.done = true
		m.mu.Unlock()
		return err
	}
	if testHookOpened != nil {
		testHookOpened(id)
	}
	m.mu.Lock()
	alive := !s.done
	if alive {
		s.b = b
	}
	m.mu.Unlock()
	if !alive {
		// Closed while opening (or already ended, its end reported): the
		// backend must not outlive it (process, connection, key file,
		// Command.Cleanup).
		b.close()
	}
	return nil
}

// testHookOpened runs between the creation of a backend and its
// registration (tests: a session closed while opening).
var testHookOpened func(id string)

// closeBackend closes the backend of a session that is done.
func (m *Manager) closeBackend(s *session) {
	m.mu.Lock()
	b := s.b
	m.mu.Unlock()
	if b != nil {
		b.close()
	}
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

// current reports whether s is still the live session of its ID.
func (m *Manager) current(s *session) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !s.done && m.sessions[s.id] == s
}

// Scrollback returns the recent output of a live session (false when there
// is none).
func (m *Manager) Scrollback(id string) (Scrollback, bool) {
	m.mu.Lock()
	s, ok := m.sessions[id]
	m.mu.Unlock()
	if !ok {
		return Scrollback{}, false
	}
	return s.out.snapshot(), true
}

// Alive reports whether a session of that ID is open.
func (m *Manager) Alive(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.sessions[id]
	return ok
}

// output keeps a chunk of output in the session's scrollback and delivers
// it. Both happen under the scrollback lock, so that events go out in the
// order of their offsets (the native engine pumps stdout and stderr).
func (m *Manager) output(s *session, p []byte) {
	data := append([]byte(nil), p...)
	s.out.mu.Lock()
	defer s.out.mu.Unlock()
	end := s.out.writeLocked(data)
	m.events.Data(s.id, data, end)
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

// finished ends a session: closes its backend and reports its end, once.
// Backends call it when the session ends on its own.
func (m *Manager) finished(s *session, reason string) {
	m.mu.Lock()
	// Not the live session of its ID any more: replaced by a newer session
	// (whose tab must not receive this end), or already ended.
	live := m.sessions[s.id] == s
	if live {
		delete(m.sessions, s.id)
	}
	s.done = true
	m.mu.Unlock()
	s.once.Do(func() {
		m.closeBackend(s)
		if live {
			m.events.Closed(s.id, reason)
		}
	})
}

// Close terminates a session.
func (m *Manager) Close(id string) {
	m.mu.Lock()
	s, ok := m.sessions[id]
	m.mu.Unlock()
	if ok {
		m.finished(s, i18n.T("ssh.session_closed"))
	}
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
	all := make([]*session, 0, len(m.sessions))
	for _, s := range m.sessions {
		all = append(all, s)
	}
	m.mu.Unlock()
	for _, s := range all {
		m.finished(s, i18n.T("ssh.session_closed"))
	}
}
