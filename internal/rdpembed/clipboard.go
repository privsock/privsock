package rdpembed

import (
	"cmp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

// Shared clipboard (text). The local side is the system clipboard, read only
// when needed: the local text is announced to the server when something is
// copied (the clipboard's change counter, macOS and Windows) and when a viewer
// gets the focus (the user may have copied something elsewhere meanwhile), and
// read again when the server pastes. Text copied in the session is fetched as
// soon as the server announces it and written to the local clipboard.
type clipState struct {
	mu         sync.Mutex
	ready      bool          // channel ready (initial format list sent)
	localOwner bool          // the server was last told about local content
	announced  string        // local text last announced
	fromRemote string        // text last written to the local clipboard from the session
	watching   bool          // change counter watcher started
	ownCount   uint64        // change counter after our own last write (not a local copy)
	writeSeq   uint64        // remote texts received, the last one is written
	writeMu    sync.Mutex    // serializes the local clipboard writes (with their counter read)
	every      time.Duration // change counter period (0: clipWatchInterval; tests)
}

// clipWatchInterval is how often the local clipboard's change counter is read.
const clipWatchInterval = 300 * time.Millisecond

// ChangeCounter is implemented by clipboards that expose a counter
// incremented at each copy (cheap to read, unlike the content).
type ChangeCounter interface {
	ChangeCount() (uint64, bool)
}

// localClipText reads the local clipboard; "" when unavailable.
func (s *Session) localClipText() string {
	if s.clipboard == nil {
		return ""
	}
	text, err := s.clipboard.Text()
	if err != nil {
		tracef("clipboard read: %v", err)
		return ""
	}
	return text
}

// clipReady sends the initial format list: the local text, if any.
func (s *Session) clipReady() {
	go func() {
		text := s.localClipText()
		s.clip.mu.Lock()
		s.clip.ready = true
		s.clip.localOwner = text != ""
		s.clip.announced = text
		s.clip.mu.Unlock()
		if e := s.engine(); e != nil {
			e.clipAnnounce(text != "")
		}
		s.clipWatch()
	}()
}

// clipWatch announces local copies as they happen, while the session lives.
func (s *Session) clipWatch() {
	counter, ok := s.clipboard.(ChangeCounter)
	if !ok {
		return
	}
	last, ok := counter.ChangeCount()
	if !ok {
		return
	}
	s.clip.mu.Lock()
	if s.clip.watching {
		s.clip.mu.Unlock()
		return
	}
	s.clip.watching = true
	every := cmp.Or(s.clip.every, clipWatchInterval)
	s.clip.mu.Unlock()
	go func() {
		tick := time.NewTicker(every)
		defer tick.Stop()
		for range tick.C {
			s.mu.Lock()
			closed := s.state == StateClosed
			s.mu.Unlock()
			if closed {
				return
			}
			if n, _ := counter.ChangeCount(); n != last {
				last = n
				s.clip.mu.Lock()
				own := n == s.clip.ownCount
				s.clip.mu.Unlock()
				if !own {
					s.clipAnnounceLocal()
				}
			}
		}
	}()
}

// clipFocus announces the local text if it changed since the last
// announcement and does not come from the session itself (announcing it back
// would take the clipboard from the server, losing its other formats).
func (s *Session) clipFocus() {
	s.clip.mu.Lock()
	ready := s.clip.ready
	s.clip.mu.Unlock()
	if !ready || s.clipboard == nil {
		return
	}
	go s.clipAnnounceLocal()
}

// clipAnnounceLocal reads the local clipboard and announces its text if new.
func (s *Session) clipAnnounceLocal() {
	text := s.localClipText()
	s.clip.mu.Lock()
	skip := text == "" || text == s.clip.fromRemote || (s.clip.localOwner && text == s.clip.announced)
	if !skip {
		s.clip.localOwner = true
		s.clip.announced = text
	}
	s.clip.mu.Unlock()
	if skip {
		return
	}
	tracef("clipboard announce local text")
	if e := s.engine(); e != nil {
		e.clipAnnounce(true)
	}
}

// clipRemoteOwner: the server announced new content. Its text, if any,
// follows (clipRemoteText); without text (an image, files), the local text
// that came from the session no longer does, and copying it again locally
// must be announced.
func (s *Session) clipRemoteOwner() {
	s.clip.mu.Lock()
	s.clip.localOwner = false
	s.clip.fromRemote = ""
	s.clip.mu.Unlock()
}

// clipRemoteText writes text copied in the session to the local clipboard.
func (s *Session) clipRemoteText(text string) {
	text = strings.TrimRight(text, "\x00")
	if runtime.GOOS != "windows" {
		text = strings.ReplaceAll(text, "\r\n", "\n")
	}
	s.clip.mu.Lock()
	s.clip.fromRemote = text
	s.clip.writeSeq++
	seq := s.clip.writeSeq
	s.clip.mu.Unlock()
	if s.clipboard == nil {
		return
	}
	// Written off FreeRDP's thread, one write at a time: the counter read
	// after a write is that write's, and a text superseded by a newer one
	// is not written after it.
	go func() {
		s.clip.writeMu.Lock()
		defer s.clip.writeMu.Unlock()
		s.clip.mu.Lock()
		stale := seq != s.clip.writeSeq
		s.clip.mu.Unlock()
		if stale {
			return
		}
		if err := s.clipboard.SetText(text); err != nil {
			tracef("clipboard write: %v", err)
			return
		}
		if counter, ok := s.clipboard.(ChangeCounter); ok {
			if n, ok := counter.ChangeCount(); ok {
				s.clip.mu.Lock()
				s.clip.ownCount = n
				s.clip.mu.Unlock()
			}
		}
	}()
}

// clipDataRequest answers the server pasting local content.
func (s *Session) clipDataRequest() {
	go func() {
		text := s.localClipText()
		e := s.engine()
		if e == nil {
			return
		}
		if text == "" {
			e.clipRespond(nil, false)
			return
		}
		e.clipRespond(clipUTF16(text), true)
	}()
}

// clipUTF16 encodes text as CF_UNICODETEXT: UTF-16LE, CRLF line breaks,
// terminated by a NUL character.
func clipUTF16(text string) []byte {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	u := utf16.Encode([]rune(text))
	b := make([]byte, 0, 2*len(u)+2)
	for _, c := range u {
		b = append(b, byte(c), byte(c>>8))
	}
	return append(b, 0, 0)
}

// engine returns the session's engine, whatever the state.
func (s *Session) engine() engine {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.eng
}
