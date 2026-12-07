package rdpembed

import (
	"bytes"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"
)

// fakeClipboard is the local clipboard of the clipboard tests.
type fakeClipboard struct {
	mu    sync.Mutex
	text  string
	count uint64 // change counter, incremented at each copy
	reads int
	wrote chan string
	delay func(text string) // before a write (tests of the write order)
}

func (c *fakeClipboard) ChangeCount() (uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.count, true
}

func newFakeClipboard(text string) *fakeClipboard {
	return &fakeClipboard{text: text, wrote: make(chan string, 8)}
}

func (c *fakeClipboard) Text() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reads++
	return c.text, nil
}

func (c *fakeClipboard) SetText(text string) error {
	if c.delay != nil {
		c.delay(text)
	}
	c.mu.Lock()
	c.text = text
	c.count++
	c.mu.Unlock()
	c.wrote <- text
	return nil
}

func (c *fakeClipboard) set(text string) {
	c.mu.Lock()
	c.text = text
	c.count++
	c.mu.Unlock()
}

func newClipSession(t *testing.T, local string) (*Manager, *Session, *fakeEngine, *fakeClipboard) {
	t.Helper()
	m, s, e, _ := newTestSession(t, 0, 0)
	clip := newFakeClipboard(local)
	s.clipboard = clip
	return m, s, e, clip
}

func TestClipboardInitialAnnouncement(t *testing.T) {
	t.Parallel()
	_, s, e, _ := newClipSession(t, "hello")
	s.clipReady()
	e.expectEvents(t, "clip announce true")

	_, s, e, _ = newClipSession(t, "")
	s.clipReady()
	e.expectEvents(t, "clip announce false")
}

func TestClipboardLocalToRemote(t *testing.T) {
	t.Parallel()
	m, s, e, clip := newClipSession(t, "")
	s.clipReady()
	e.expectEvents(t, "clip announce false")
	v := dialViewer(t, m, s.ID, true)

	// Copied elsewhere, then back in the session: announced once.
	clip.set("ligne 1\nété 😀")
	v.write(map[string]interface{}{"t": "clip"})
	e.expectEvents(t, "clip announce true")
	v.write(map[string]interface{}{"t": "clip"})
	e.expectNoEvent(t, 50*time.Millisecond)

	// The server pastes: current local text, CF_UNICODETEXT.
	s.clipDataRequest()
	e.expectEvents(t, "clip respond ok=true "+quoteBytes(clipUTF16("ligne 1\nété 😀")))

	// Nothing to paste: failure response.
	clip.set("")
	s.clipDataRequest()
	e.expectEvents(t, "clip respond ok=false \"\"")
}

func TestClipboardRemoteToLocal(t *testing.T) {
	t.Parallel()
	m, s, e, clip := newClipSession(t, "local")
	s.clipReady()
	e.expectEvents(t, "clip announce true")
	v := dialViewer(t, m, s.ID, true)

	s.clipRemoteOwner()
	s.clipRemoteText("a\r\nb\x00")
	want := "a\nb"
	if runtime.GOOS == "windows" {
		want = "a\r\nb"
	}
	select {
	case got := <-clip.wrote:
		if got != want {
			t.Fatalf("local clipboard %q, want %q", got, want)
		}
	case <-time.After(waitTimeout):
		t.Fatal("local clipboard not written")
	}

	// Focus back on the session: the text comes from it, it is not announced
	// back (the server keeps its formats).
	v.write(map[string]interface{}{"t": "clip"})
	e.expectNoEvent(t, 50*time.Millisecond)

	// The same text as before copied again locally after a remote copy: announced.
	s.clipRemoteOwner()
	clip.set("local")
	v.write(map[string]interface{}{"t": "clip"})
	e.expectEvents(t, "clip announce true")
}

func TestClipboardNotReady(t *testing.T) {
	t.Parallel()
	m, s, e, clip := newClipSession(t, "text")
	v := dialViewer(t, m, s.ID, true)
	v.write(map[string]interface{}{"t": "clip"})
	e.expectNoEvent(t, 50*time.Millisecond)
	clip.mu.Lock()
	defer clip.mu.Unlock()
	if clip.reads != 0 {
		t.Fatalf("clipboard read %d times before the channel is ready", clip.reads)
	}
}

func TestClipUTF16(t *testing.T) {
	t.Parallel()
	got := clipUTF16("a\nb\r\né😀")
	want := []byte{'a', 0, '\r', 0, '\n', 0, 'b', 0, '\r', 0, '\n', 0, 0xE9, 0, 0x3D, 0xD8, 0x00, 0xDE, 0, 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("clipUTF16 = % x, want % x", got, want)
	}
}

func quoteBytes(b []byte) string { return fmt.Sprintf("%q", b) }

// A copy made in another application is announced without waiting for the
// session to get the focus back (change counter); writing text copied in the
// session to the local clipboard is not announced back.
func TestClipboardCopyNoticedWithoutFocus(t *testing.T) {
	_, s, e, clip := newClipSession(t, "")
	s.clip.every = 5 * time.Millisecond
	s.clipReady()
	e.expectEvents(t, "clip announce false")

	clip.set("copié ailleurs")
	e.expectEvents(t, "clip announce true")

	s.clipRemoteOwner()
	s.clipRemoteText("copié dans la session")
	<-clip.wrote
	e.expectNoEvent(t, 50*time.Millisecond)
}

// The server announced content without text (an image): the local text that
// came from the session, copied again locally, must be offered again.
func TestClipboardRemoteContentWithoutText(t *testing.T) {
	m, s, e, clip := newClipSession(t, "")
	s.clipReady()
	e.expectEvents(t, "clip announce false")
	v := dialViewer(t, m, s.ID, true)

	s.clipRemoteOwner()
	s.clipRemoteText("abc")
	<-clip.wrote
	s.clipRemoteOwner() // then an image copied in the session

	v.write(map[string]interface{}{"t": "clip"})
	e.expectEvents(t, "clip announce true")
}

// Our own write of the session's text is not taken for a local copy, even
// when the server announced other content meanwhile.
func TestClipboardOwnWriteIgnored(t *testing.T) {
	_, s, e, clip := newClipSession(t, "")
	s.clip.every = 20 * time.Millisecond
	s.clipReady()
	e.expectEvents(t, "clip announce false")

	s.clipRemoteOwner()
	s.clipRemoteText("abc")
	<-clip.wrote
	s.clipRemoteOwner() // an image, before the watcher's next look
	e.expectNoEvent(t, 100*time.Millisecond)
}
