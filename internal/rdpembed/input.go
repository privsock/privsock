package rdpembed

import "unicode/utf16"

type inputMessage struct {
	T  string `json:"t"`
	C  uint32 `json:"c"` // scancode / unicode code point
	D  bool   `json:"d"` // key down
	R  bool   `json:"r"` // repeat
	F  uint16 `json:"f"` // mouse flags
	X  int    `json:"x"`
	Y  int    `json:"y"`
	W  int    `json:"w"`
	H  int    `json:"h"`
	SC int    `json:"sc"` // resize: display scaling in percent
	S  string `json:"s"`  // text to type
	B  int64  `json:"b"`  // ack: bytes drawn so far
	TS int64  `json:"ts"` // pong: timestamp of the ping
}

func (s *Session) connectedEngine() engine {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != StateConnected {
		return nil
	}
	return s.eng
}

func clamp16(v, max int) uint16 {
	if v < 0 {
		return 0
	}
	if max > 0 && v >= max {
		v = max - 1
	}
	return uint16(v)
}

// Scancodes used for key sequences sent on behalf of the user.
const (
	scCtrl   = 0x1D
	scAlt    = 0x38
	scDelete = 0x153 // extended
)

func (s *Session) handleInput(m inputMessage) {
	e := s.connectedEngine()
	if e == nil {
		return
	}
	switch m.T {
	case "k":
		e.key(m.D, m.R, m.C)
	case "m":
		// Counted only (stats line of the trace): one line per event would
		// flood it.
		s.mu.Lock()
		w, h := s.width, s.height
		s.statMouse++
		s.mu.Unlock()
		e.mouse(m.F, clamp16(m.X, w), clamp16(m.Y, h))
	case "resize":
		if m.W >= 200 && m.H >= 200 && m.W <= 8192 && m.H <= 8192 {
			if !e.resize(m.W, m.H, min(max(m.SC, 100), 500)) {
				s.resizeRefused()
			}
		}
	case "cad":
		for _, sc := range []uint32{scCtrl, scAlt, scDelete} {
			e.key(true, false, sc)
		}
		for _, sc := range []uint32{scDelete, scAlt, scCtrl} {
			e.key(false, false, sc)
		}
	case "clip":
		s.clipFocus()
	case "type":
		for _, r := range m.S {
			if r == '\r' {
				continue
			}
			if r == '\n' {
				e.key(true, false, 0x1C) // Enter
				e.key(false, false, 0x1C)
				continue
			}
			// Characters outside the BMP (emoji…) go as a UTF-16 surrogate pair.
			for _, u := range utf16.Encode([]rune{r}) {
				e.unicode(u)
			}
		}
	}
}
