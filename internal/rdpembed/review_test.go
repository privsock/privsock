package rdpembed

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"privsock/internal/i18n"
)

// infoText returns the text of an info control message.
func infoText(t *testing.T, m wsMsg) string {
	t.Helper()
	var j map[string]interface{}
	if err := json.Unmarshal(m.text, &j); err != nil {
		t.Fatal(err)
	}
	return j["msg"].(string)
}

// Control messages taken in a round whose bundle is dropped (desktop resized
// meanwhile) must still be sent.
func TestControlMessagesKeptAcrossStaleRound(t *testing.T) {
	t.Parallel()
	m, s, _, _ := newTestSession(t, 128, 64)
	v := dialViewer(t, m, s.ID, true)
	v.nextKind("bundle")

	payload, _ := json.Marshal(map[string]string{"t": "info", "msg": "kept"})
	s.pixMu.Lock()
	s.mu.Lock()
	s.pixGen++ // the snapshot taken next is stale: encodeInto returns nil
	for sv := range s.viewers {
		s.markAllLocked(sv)
	}
	s.queueTextLocked(payload)
	s.mu.Unlock()
	s.pixMu.Unlock()

	if got := infoText(t, v.nextKind("info")); got != "kept" {
		t.Fatalf("info %q", got)
	}
}

// After the closed state, the server closes the viewers' streams itself.
func TestViewerStreamClosedAfterSessionEnd(t *testing.T) {
	t.Parallel()
	m, s, e, _ := newTestSession(t, 64, 64)
	v := dialViewer(t, m, s.ID, true)
	v.nextKind("bundle")
	m.Stop(s.ID)
	<-e.stopped
	var j map[string]interface{}
	_ = json.Unmarshal(v.nextKind("state").text, &j)
	if j["s"] != StateClosed {
		t.Fatalf("state %v", j)
	}
	select {
	case _, ok := <-v.msgs:
		for ok {
			_, ok = <-v.msgs
		}
	case <-time.After(waitTimeout):
		t.Fatal("stream not closed by the server")
	}
	waitFor(t, "viewer removal", func() bool { return s.viewerCount() == 0 })
}

// A viewer message above the limit ends that viewer's stream.
func TestViewerReadLimit(t *testing.T) {
	t.Parallel()
	m, s, e, _ := newTestSession(t, 64, 64)
	v := dialViewer(t, m, s.ID, true)
	v.nextKind("bundle")
	big, _ := json.Marshal(map[string]string{"t": "type", "s": strings.Repeat("a", maxViewerMessage)})
	v.writeRaw(big)
	waitFor(t, "viewer removal", func() bool { return s.viewerCount() == 0 })
	e.expectNoEvent(t, 0)
}

// A resize the engine cannot send (no display channel) is reported to the
// viewers, at most every resizeInfoEvery, and not right after the connection.
func TestResizeUnavailableReported(t *testing.T) {
	t.Parallel()
	m, s, e, _ := newTestSession(t, 64, 64)
	e.resizeErr = errors.New("no display channel")
	v := dialViewer(t, m, s.ID, true)
	v.nextKind("bundle")
	resize := map[string]interface{}{"t": "resize", "w": 1024, "h": 768, "sc": 100}

	s.mu.Lock()
	s.connectedAt = time.Now() // the display channel may still be opening
	s.mu.Unlock()
	v.write(resize)
	e.expectEvents(t, "resize 1024x768 scale=100")
	v.expectQuiet(100 * time.Millisecond)

	s.mu.Lock()
	s.connectedAt = time.Now().Add(-time.Minute)
	s.mu.Unlock()
	v.write(resize)
	e.expectEvents(t, "resize 1024x768 scale=100")
	if got, want := infoText(t, v.nextKind("info")), i18n.T("rdp.dynamic_resolution_unavailable"); got != want {
		t.Fatalf("info %q, want %q", got, want)
	}
	v.write(resize) // again: not repeated right away
	e.expectEvents(t, "resize 1024x768 scale=100")
	v.expectQuiet(100 * time.Millisecond)

	// The channel state reaches the viewers in the capabilities.
	s.setDisplay(false)
	var j map[string]interface{}
	_ = json.Unmarshal(v.nextKind("caps").text, &j)
	if j["display"] != false {
		t.Fatalf("caps %v", j)
	}
	texts, _ := dialViewer(t, m, s.ID, true).untilBundle()
	if len(texts) < 2 || texts[1]["t"] != "caps" || texts[1]["display"] != false {
		t.Fatalf("late viewer control messages %v", texts)
	}
}

// Certificate rejections are worded in Go, in the interface's language.
func TestCertRejectedMessage(t *testing.T) {
	t.Parallel()
	m, s, _, _ := newTestSession(t, 64, 64)
	v := dialViewer(t, m, s.ID, true)
	v.nextKind("bundle")
	s.certRejected(false, "gw.example", 443, "ab:cd")
	if got, want := infoText(t, v.nextKind("info")), i18n.Tf("rdp.certificate_refused", "gw.example", 443, "ab:cd"); got != want {
		t.Fatalf("info %q, want %q", got, want)
	}
	s.certRejected(true, "gw.example", 443, "")
	if got, want := infoText(t, v.nextKind("info")), i18n.Tf("rdp.certificate_changed_refused", "gw.example", 443); got != want {
		t.Fatalf("info %q, want %q", got, want)
	}
}

// Remote texts are written to the local clipboard in order: the last one
// wins, and the counter recorded as our own write is that write's.
func TestClipboardRemoteWritesOrdered(t *testing.T) {
	t.Parallel()
	_, s, _, clip := newClipSession(t, "")
	clip.delay = func(text string) {
		if text == "first" {
			time.Sleep(100 * time.Millisecond)
		}
	}
	s.clipRemoteText("first")
	s.clipRemoteText("second")
	time.Sleep(300 * time.Millisecond)
	text, _ := clip.Text()
	count, _ := clip.ChangeCount()
	s.clip.mu.Lock()
	own := s.clip.ownCount
	s.clip.mu.Unlock()
	if text != "second" || own != count {
		t.Fatalf("clipboard %q, own count %d, counter %d", text, own, count)
	}
}

// Stopping a synthetic session ends its frame generator.
func TestSyntheticStop(t *testing.T) {
	t.Parallel()
	m := NewManager(func(StateEvent) {})
	s, err := m.StartSynthetic("synthetic-stop", 128, 128, false, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	m.Stop(s.ID)
	waitFor(t, "end of the generator", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.state == StateClosed
	})
}
