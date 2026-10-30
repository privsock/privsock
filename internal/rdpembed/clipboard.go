package rdpembed

import (
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"
)

// Shared clipboard (text). The local side is the system clipboard, read only
// when needed (pbpaste on macOS is a process): the local text is announced to
// the server when a viewer gets the focus, the user having possibly copied
// something elsewhere meanwhile, and read again when the server pastes. Text
// copied in the session is fetched as soon as the server announces it and
// written to the local clipboard.
type clipState struct {
	mu         sync.Mutex
	ready      bool   // channel ready (initial format list sent)
	localOwner bool   // the server was last told about local content
	announced  string // local text last announced
	fromRemote string // text last written to the local clipboard from the session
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
	go func() {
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
	}()
}

func (s *Session) clipRemoteOwner() {
	s.clip.mu.Lock()
	s.clip.localOwner = false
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
	s.clip.mu.Unlock()
	if s.clipboard == nil {
		return
	}
	go func() {
		if err := s.clipboard.SetText(text); err != nil {
			tracef("clipboard write: %v", err)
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
