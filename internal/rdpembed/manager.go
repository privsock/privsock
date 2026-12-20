package rdpembed

import (
	"cmp"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"privsock/internal/i18n"
)

// Manager owns the embedded sessions and the local viewer server.
type Manager struct {
	mu        sync.Mutex
	sessions  map[string]*Session
	addr      string
	onState   func(StateEvent)
	clipboard Clipboard
}

// SetClipboard gives the sessions opened afterwards access to the local
// clipboard (shared clipboard channel).
func (m *Manager) SetClipboard(c Clipboard) {
	m.mu.Lock()
	m.clipboard = c
	m.mu.Unlock()
}

// NewManager creates the manager; onState is called from engine goroutines.
func NewManager(onState func(StateEvent)) *Manager {
	return &Manager{sessions: map[string]*Session{}, onState: onState}
}

func (m *Manager) ensureServer() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.addr != "" {
		return nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	m.addr = ln.Addr().String()
	go http.Serve(ln, http.HandlerFunc(m.serveHTTP))
	return nil
}

func (m *Manager) serveHTTP(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/rdp/")
	m.mu.Lock()
	s, ok := m.sessions[id]
	m.mu.Unlock()
	if !ok || subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("token")), []byte(s.token)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	s.serveViewer(w, r)
}

func randomToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// The engine of Start (replaced by a fake engine in the tests).
var (
	engineAvailable    = Available
	startSessionEngine = startEngine
)

// Start opens a session with FreeRDP command line arguments (without argv[0]).
// hiDPI tells viewers the desktop is in physical pixels (drawn 1:1 on HiDPI screens).
// A session already open with the same ID is stopped.
func (m *Manager) Start(id string, args []string, hiDPI bool) (*Session, error) {
	if !engineAvailable() {
		return nil, i18n.Error("rdp.embedded_rdp_engine_not")
	}
	if err := m.ensureServer(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	clipboard := m.clipboard
	m.mu.Unlock()
	s := &Session{
		ID: id, token: randomToken(), state: StateConnecting, stage: StageGateway,
		viewers: map[*viewer]struct{}{}, onState: m.onState, hiDPI: hiDPI, clipboard: clipboard,
	}
	m.mu.Lock()
	old := m.sessions[id]
	m.sessions[id] = s
	m.mu.Unlock()
	if old != nil {
		old.shutdown()
	}
	if err := startSessionEngine(s, args); err != nil {
		m.mu.Lock()
		if m.sessions[id] == s {
			delete(m.sessions, id)
		}
		m.mu.Unlock()
		return nil, err
	}
	// Stopped while the engine was starting: Stop found no engine to stop.
	s.mu.Lock()
	stopped := s.stopped
	s.mu.Unlock()
	if stopped {
		s.stopEngine()
	}
	return s, nil
}

// URL returns the WebSocket URL of a session's viewer stream.
func (m *Manager) URL(id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return "", i18n.Errorf("rdp.rdp_session_not_found", id)
	}
	return fmt.Sprintf("ws://%s/rdp/%s?token=%s", m.addr, id, s.token), nil
}

// Stop disconnects and forgets a session.
func (m *Manager) Stop(id string) {
	m.mu.Lock()
	s, ok := m.sessions[id]
	delete(m.sessions, id)
	m.mu.Unlock()
	if ok {
		s.shutdown()
	}
}

// shutdown stops a session the manager no longer knows: its engine, then,
// after viewerCloseGrace, the viewers still connected.
func (s *Session) shutdown() {
	s.stopEngine()
	s.mu.Lock()
	grace := cmp.Or(s.closeGrace, viewerCloseGrace)
	s.mu.Unlock()
	time.AfterFunc(grace, s.closeViewers)
}

// stopEngine stops the session's engine once. Before the engine is
// attached it only records the request (Start stops the engine then).
func (s *Session) stopEngine() {
	s.mu.Lock()
	s.stopped = true
	e := s.eng
	if s.engStopped {
		e = nil
	} else if e != nil {
		s.engStopped = true
	}
	s.mu.Unlock()
	if e != nil {
		e.stop()
	}
}

// closeViewers closes the connections of the viewers (their loops end).
func (s *Session) closeViewers() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for v := range s.viewers {
		if v.conn != nil {
			_ = v.conn.Close()
		}
	}
}

// StopAll disconnects every session.
func (m *Manager) StopAll() {
	m.mu.Lock()
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.Stop(id)
	}
}
