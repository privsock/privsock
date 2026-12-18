package rdpembed

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// withFakeStarter makes Manager.Start use start instead of libfreerdp for
// the test (not parallel: package variables).
func withFakeStarter(t *testing.T, start func(s *Session, args []string) error) {
	t.Helper()
	avail, starter := engineAvailable, startSessionEngine
	engineAvailable = func() bool { return true }
	startSessionEngine = start
	t.Cleanup(func() { engineAvailable, startSessionEngine = avail, starter })
}

// attach gives a session its engine, as startEngine does.
func attach(s *Session, e *fakeEngine) {
	e.onStop = func() { s.setState(StateClosed, "") }
	s.mu.Lock()
	s.eng = e
	s.mu.Unlock()
}

func isStopped(e *fakeEngine) bool {
	select {
	case <-e.stopped:
		return true
	default:
		return false
	}
}

// Stop while Start is creating the engine (it finds no engine yet): the
// engine is stopped once attached, not left running orphaned.
func TestStopDuringStart(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	e := newFakeEngine()
	withFakeStarter(t, func(s *Session, _ []string) error {
		close(entered)
		<-release
		attach(s, e)
		return nil
	})
	m := NewManager(func(StateEvent) {})
	started := make(chan error, 1)
	go func() { _, err := m.Start("s1", "t", nil, false); started <- err }()
	<-entered
	m.Stop("s1")
	close(release)
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if !isStopped(e) {
		t.Fatal("the engine attached after Stop keeps running")
	}
	if _, err := m.URL("s1"); err == nil {
		t.Fatal("the stopped session is still known")
	}
}

// Start with the ID of a running session stops that session first.
func TestStartReplacesSession(t *testing.T) {
	var engines []*fakeEngine
	withFakeStarter(t, func(s *Session, _ []string) error {
		e := newFakeEngine()
		engines = append(engines, e)
		attach(s, e)
		return nil
	})
	m := NewManager(func(StateEvent) {})
	first, err := m.Start("s1", "t", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Start("s1", "t", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Stop("s1") })
	if !isStopped(engines[0]) || isStopped(engines[1]) {
		t.Fatalf("first stopped %v, second stopped %v", isStopped(engines[0]), isStopped(engines[1]))
	}
	m.mu.Lock()
	current := m.sessions["s1"]
	m.mu.Unlock()
	if current != second || current == first {
		t.Fatal("the new session is not the one kept")
	}
	// A failed start does not forget the session that replaced it meanwhile.
	withFakeStarter(t, func(*Session, []string) error { return fmt.Errorf("boom") })
	if _, err := m.Start("s2", "t", nil, false); err == nil {
		t.Fatal("start error lost")
	}
	if _, err := m.URL("s2"); err == nil {
		t.Fatal("failed session kept")
	}
}

// Stop closes the viewers' connections even when the engine never reports
// its end.
func TestStopClosesViewers(t *testing.T) {
	defer func(d time.Duration) { viewerCloseGrace = d }(viewerCloseGrace)
	viewerCloseGrace = 10 * time.Millisecond
	m, s, e, _ := newTestSession(t, 128, 64)
	e.onStop = nil // a hung engine: no closed state
	v := dialViewer(t, m, s.ID, true)
	v.nextKind("bundle")
	m.Stop(s.ID)
	timeout := time.After(waitTimeout)
	for {
		select {
		case _, ok := <-v.msgs:
			if !ok {
				waitFor(t, "viewer unregistered", func() bool { return s.viewerCount() == 0 })
				return
			}
		case <-timeout:
			t.Fatal("viewer connection still open after Stop")
		}
	}
}

// A viewer that does not read is dropped after the write timeout instead of
// blocking its writer forever.
func TestViewerWriteTimeout(t *testing.T) {
	defer func(d time.Duration) { viewerWriteTimeout = d }(viewerWriteTimeout)
	viewerWriteTimeout = 200 * time.Millisecond
	m, s, _, _ := newTestSession(t, 2560, 1600)
	s.texture(0, 0, 2560, 1600, 7) // ~16 MB of raw tiles: more than the socket buffers
	u, err := m.URL(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	conn, _, err := dialURL(u) // never read
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	waitFor(t, "viewer registered", func() bool { return s.viewerCount() == 1 })
	waitFor(t, "stalled viewer dropped", func() bool { return s.viewerCount() == 0 })
}

// The control messages waiting for a viewer are bounded: the oldest
// informative ones go first, the state, size and capabilities stay.
func TestViewerTextQueueBounded(t *testing.T) {
	s := &Session{ID: "q", state: StateConnected, viewers: map[*viewer]struct{}{}}
	s.desktopSize(64, 64)
	v := s.registerViewer(nil)
	for i := 0; i < 3*maxPendingTexts; i++ {
		s.info(fmt.Sprintf("info %d", i))
	}
	s.setUnicode(false)
	s.mu.Lock()
	texts := append([][]byte(nil), v.texts...)
	s.mu.Unlock()
	if len(texts) != maxPendingTexts {
		t.Fatalf("%d pending messages, want %d", len(texts), maxPendingTexts)
	}
	kind := func(b []byte) (string, string) {
		var m struct{ T, Msg string }
		_ = json.Unmarshal(b, &m)
		return m.T, m.Msg
	}
	if k, _ := kind(texts[0]); k != "state" {
		t.Fatalf("first message %q, want the state", texts[0])
	}
	if k, _ := kind(texts[1]); k != "size" {
		t.Fatalf("second message %q, want the size", texts[1])
	}
	if k, _ := kind(texts[len(texts)-1]); k != "caps" {
		t.Fatalf("last message %q, want the caps", texts[len(texts)-1])
	}
	if k, msg := kind(texts[len(texts)-2]); k != "info" || msg != fmt.Sprintf("info %d", 3*maxPendingTexts-1) {
		t.Fatalf("latest info lost: %q", texts[len(texts)-2])
	}
	// Only essential messages: the oldest goes.
	for i := 0; i < maxPendingTexts+5; i++ {
		s.setUnicode(i%2 == 0)
	}
	s.mu.Lock()
	n := len(v.texts)
	s.mu.Unlock()
	if n != maxPendingTexts {
		t.Fatalf("%d pending messages, want %d", n, maxPendingTexts)
	}
}
