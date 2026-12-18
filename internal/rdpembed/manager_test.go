package rdpembed

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"privsock/internal/i18n"
)

// Each session started gets its own token and URL on the manager's single
// local server.
func TestStartTokensAndURLs(t *testing.T) {
	withFakeStarter(t, func(s *Session, _ []string) error { attach(s, newFakeEngine()); return nil })
	m := NewManager(func(StateEvent) {})
	seen := map[string]bool{}
	var host string
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("rdp-%d", i)
		if _, err := m.Start(id, "t", nil, false); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { m.Stop(id) })
		raw, err := m.URL(id)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "ws" || u.Path != "/rdp/"+id {
			t.Fatalf("URL %q %v", raw, err)
		}
		if host == "" {
			host = u.Host
		} else if u.Host != host {
			t.Fatalf("second server %s (first %s)", u.Host, host)
		}
		tok := u.Query().Get("token")
		if len(tok) != 48 || seen[tok] {
			t.Fatalf("token %q weak or reused", tok)
		}
		seen[tok] = true
	}
	if _, err := m.URL("nope"); err == nil {
		t.Fatal("URL of an unknown session")
	}
}

// A start that fails leaves nothing registered: no engine compiled in, or
// the engine refusing the arguments.
func TestStartErrorsLeaveNothing(t *testing.T) {
	avail := engineAvailable
	engineAvailable = func() bool { return false }
	m := NewManager(func(StateEvent) {})
	_, err := m.Start("s1", "t", nil, false)
	engineAvailable = avail
	if err == nil || err.Error() != i18n.T("rdp.embedded_rdp_engine_not") {
		t.Fatalf("no engine: %v", err)
	}
	if m.addr != "" {
		t.Fatal("viewer server started without an engine")
	}
	var events []StateEvent
	m = NewManager(func(e StateEvent) { events = append(events, e) })
	withFakeStarter(t, func(*Session, []string) error { return errors.New("invalid settings") })
	if _, err := m.Start("s1", "t", []string{"/bad"}, false); err == nil {
		t.Fatal("start error lost")
	}
	m.mu.Lock()
	n := len(m.sessions)
	m.mu.Unlock()
	if n != 0 || len(events) != 0 {
		t.Fatalf("%d sessions kept, events %+v", n, events)
	}
	m.Stop("s1") // nothing to stop
}

// A viewer arriving after Stop (a detached window opening late) is refused.
func TestViewerAfterStop(t *testing.T) {
	m, s, e, _ := newTestSession(t, 64, 64)
	u, err := m.URL(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	m.Stop(s.ID)
	<-e.stopped
	conn, resp, err := dialURL(u)
	if err == nil {
		conn.Close()
		t.Fatal("viewer accepted after Stop")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("got %v %v, want 403", resp, err)
	}
}

// paddedKey is a key message of exactly n bytes.
func paddedKey(t *testing.T, n int) []byte {
	t.Helper()
	base, _ := json.Marshal(map[string]interface{}{"t": "k", "c": 30, "d": true, "s": ""})
	b, _ := json.Marshal(map[string]interface{}{"t": "k", "c": 30, "d": true, "s": strings.Repeat("a", n-len(base))})
	if len(b) != n {
		t.Fatalf("message of %d bytes, want %d", len(b), n)
	}
	return b
}

// Viewer messages up to 4 MB are read; one byte more ends the viewer's
// stream, without reaching the engine.
func TestViewerMessageLimitBoundary(t *testing.T) {
	t.Parallel()
	m, s, e, _ := newTestSession(t, 64, 64)
	v := dialViewer(t, m, s.ID, true)
	v.nextKind("bundle")
	v.writeRaw(paddedKey(t, maxViewerMessage))
	e.expectEvents(t, "key down=true repeat=false sc=0x1e")
	if s.viewerCount() != 1 {
		t.Fatal("viewer dropped for a message at the limit")
	}
	v.writeRaw(paddedKey(t, maxViewerMessage+1))
	waitFor(t, "viewer removal", func() bool { return s.viewerCount() == 0 })
	e.expectNoEvent(t, 0)
}

// Messages that are not JSON, or not of a known kind, are ignored: the viewer
// stays connected and the next message is handled.
func TestViewerMalformedMessagesIgnored(t *testing.T) {
	t.Parallel()
	m, s, e, _ := newTestSession(t, 64, 64)
	v := dialViewer(t, m, s.ID, true)
	v.nextKind("bundle")
	for _, raw := range []string{`{not json`, ``, `[]`, `{"t":5}`, `{"t":"k","c":"x"}`, `{"t":"unknown"}`, `{"t":"resize","w":100,"h":100}`, `{"t":"resize","w":9000,"h":600}`} {
		v.writeRaw([]byte(raw))
	}
	if err := v.conn.WriteMessage(websocket.BinaryMessage, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	v.write(map[string]interface{}{"t": "k", "c": 0x1c, "d": true})
	e.expectEvents(t, "key down=true repeat=false sc=0x1c")
	if s.viewerCount() != 1 {
		t.Fatal("viewer dropped")
	}
}

// A viewer that never acknowledges gets the next bundle after ackTimeout,
// not before (and is not blocked forever).
func TestAckTimeout(t *testing.T) {
	t.Parallel()
	const timeout = 300 * time.Millisecond
	m, s, _, _ := newTestSession(t, 512, 512)
	s.mu.Lock()
	s.ackTimeout = timeout
	s.mu.Unlock()
	s.texture(0, 0, 512, 512, 5)
	v := dialViewer(t, m, s.ID, false)
	stop := flowProducer(s, 512, 512)
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	var last wsMsg
	for i := 0; i < 4; i++ { // ≈ 1 MB each: the 4 MB window is then full
		last = v.nextKind("bundle")
	}
	next := v.nextKind("bundle")
	if gap := next.at.Sub(last.at); gap < timeout-50*time.Millisecond {
		t.Fatalf("bundle %v after a full window without acknowledgement, want ≥ %v", gap, timeout)
	}
}
