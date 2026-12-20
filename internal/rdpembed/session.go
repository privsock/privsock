// Package rdpembed runs RDP sessions inside the application: libfreerdp (cgo,
// build tag "freerdp") renders the remote desktop into a framebuffer that is
// streamed over a local WebSocket to one or more viewers (the application tab,
// or a detached window). Viewers send keyboard / mouse / resize events back.
package rdpembed

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"sync"
	"sync/atomic"
	"time"

	"privsock/internal/i18n"
)

// Session states.
const (
	StateConnecting = "connecting"
	StateConnected  = "connected"
	StateClosed     = "closed"
)

// Connection stages of a connecting session (StateEvent.Stage): connecting to
// the PAM gateway (TCP, TLS, gateway tunnel and the first negotiation with the
// target through it), then opening the remote session (security, licensing,
// capabilities, until the desktop shows).
const (
	StageGateway = "gateway"
	StageSession = "session"
)

// engine is the RDP implementation driving a session.
type engine interface {
	key(down, repeat bool, scancode uint32)
	unicode(code uint16)
	mouse(flags, x, y uint16)
	resize(width, height, scale int) bool // false: refused (no display channel)
	clipAnnounce(text bool)
	clipRespond(data []byte, ok bool)
	stop()
}

// Clipboard is the local system clipboard (text), shared with the sessions.
type Clipboard interface {
	Text() (string, error)
	SetText(text string) error
}

// StateEvent is reported to the application when a session changes state.
type StateEvent struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Message string `json:"message"`
	// Stage is the connection stage reached: with StateConnecting when it
	// changes, with StateClosed when the session ends before connecting
	// (the stage that failed).
	Stage string `json:"stage,omitempty"`
}

// Session is one embedded RDP connection.
type Session struct {
	ID    string
	token string
	hiDPI bool // desktop in physical pixels: viewers draw it 1:1 on HiDPI screens

	noUnicode bool   // guarded by mu: Unicode keyboard events not accepted by the server
	graphics  string // guarded by mu: "gfx", "legacy" or "" (not known yet)
	display   string // guarded by mu: display control channel "on", "off" or "" (not known yet)

	connectedAt  time.Time // guarded by mu
	resizeInfoAt time.Time // guarded by mu: last "dynamic resolution unavailable" info

	benchSent, benchBytes atomic.Int64 // bundles / bytes sent (benchmark report)
	statSent, statBytes   atomic.Int64 // same, for the trace

	// Update statistics for the trace, guarded by mu.
	statFrames, statRects, statPixels, statMouse int
	statStart                                    time.Time

	// Guarded by mu (cheap operations only: FreeRDP's thread takes it per frame).
	mu       sync.Mutex
	width    int
	height   int
	tilesX   int
	tilesY   int
	gen      int    // incremented on each desktop resize
	cursor   []byte // last cursor message (JSON)
	state    string
	stateMsg string
	stage    string // connection stage while connecting (StageGateway, StageSession)
	viewers  map[*viewer]struct{}
	eng      engine
	latency  *latencyStats // synthetic sessions only

	// Guarded by mu. stopped: Stop was asked (an engine attached later is
	// stopped by Start); engStopped: eng.stop was called.
	stopped, engStopped bool

	// The pixel buffer (BGRA, written by FreeRDP) is guarded by pixMu: readers
	// are the viewers' encoders, the writer is a desktop resize.
	pixMu     sync.RWMutex
	pix       []byte
	pixStride int
	pixGen    int

	onState func(StateEvent)

	clipboard Clipboard // nil: no shared clipboard
	clip      clipState

	// Guarded by mu; 0: the constants ackTimeout, viewerWriteTimeout and
	// viewerCloseGrace (tests set them).
	ackTimeout, writeTimeout, closeGrace time.Duration
}

// ---------------------------------------------------------------- engine callbacks

func (s *Session) setState(state, msg string) {
	s.mu.Lock()
	if s.state == StateClosed {
		s.mu.Unlock()
		return
	}
	if state == StateConnected && s.state != StateConnected {
		s.connectedAt = time.Now()
	}
	ev := StateEvent{ID: s.ID, State: state, Message: msg}
	if state == StateClosed && s.state == StateConnecting {
		// Ended before connecting: the stage that failed.
		ev.Stage = s.stage
		if ev.Stage == "" {
			ev.Stage = StageGateway
		}
	}
	s.state = state
	if msg != "" || state != StateConnected {
		s.stateMsg = msg
	}
	s.queueTextLocked(s.stateMessageLocked())
	s.mu.Unlock()
	if s.onState != nil {
		s.onState(ev)
	}
}

// setStage records the connection stage reached by a connecting session and
// reports it when it changes.
func (s *Session) setStage(stage string) {
	s.mu.Lock()
	if s.state != StateConnecting || s.stage == stage {
		s.mu.Unlock()
		return
	}
	s.stage = stage
	s.mu.Unlock()
	if s.onState != nil {
		s.onState(StateEvent{ID: s.ID, State: StateConnecting, Stage: stage})
	}
}

// setUnicode records whether the server accepts Unicode keyboard events;
// viewers then type characters with the remote layout instead.
func (s *Session) setUnicode(ok bool) {
	s.mu.Lock()
	s.noUnicode = !ok
	s.queueTextLocked(s.capsMessageLocked())
	s.mu.Unlock()
}

// setGraphics records whether the server uses the graphics pipeline: without
// it (legacy bitmap updates), viewers in automatic resolution switch the
// session to logical points, four times fewer pixels for the server to encode.
func (s *Session) setGraphics(gfx bool) {
	mode := map[bool]string{true: "gfx", false: "legacy"}[gfx]
	s.mu.Lock()
	s.graphics = mode
	s.queueTextLocked(s.capsMessageLocked())
	s.mu.Unlock()
	tracef("graphics %s", mode)
}

// setDisplay records whether the display control channel (dynamic
// resolution) is open: without it, resizes are not possible.
func (s *Session) setDisplay(ok bool) {
	mode := map[bool]string{true: "on", false: "off"}[ok]
	s.mu.Lock()
	s.display = mode
	s.queueTextLocked(s.capsMessageLocked())
	s.mu.Unlock()
	tracef("display channel %s", mode)
}

// capsKnownLocked reports whether the viewers must be told the capabilities
// (they assume Unicode input and unknown graphics and display otherwise).
func (s *Session) capsKnownLocked() bool {
	return s.noUnicode || s.graphics != "" || s.display != ""
}

func (s *Session) capsMessageLocked() []byte {
	m := map[string]interface{}{"t": "caps", "unicode": !s.noUnicode}
	if s.graphics != "" {
		m["graphics"] = s.graphics
	}
	if s.display != "" {
		m["display"] = s.display == "on"
	}
	b, _ := json.Marshal(m)
	return b
}

// Dynamic resolution unavailable: the display channel opens shortly after the
// connection (a resize asked meanwhile is not reported), and the viewers ask
// for resizes as their window changes (reported at most every resizeInfoEvery).
const (
	resizeGrace     = 5 * time.Second
	resizeInfoEvery = 10 * time.Second
)

// resizeRefused tells the viewers that a resize could not be sent (no
// display control channel): the "Resolution" button would do nothing silently.
func (s *Session) resizeRefused() {
	now := time.Now()
	s.mu.Lock()
	notify := s.display != "on" && now.Sub(s.connectedAt) >= resizeGrace && now.Sub(s.resizeInfoAt) >= resizeInfoEvery
	if notify {
		s.resizeInfoAt = now
	}
	s.mu.Unlock()
	tracef("resize refused: no display channel")
	if notify {
		s.info(i18n.T("rdp.dynamic_resolution_unavailable"))
	}
}

// certRejected reports a server certificate refused by the engine.
func (s *Session) certRejected(changed bool, host string, port int, fingerprint string) {
	tracef("certificate rejected %s:%d changed=%v", host, port, changed)
	if changed {
		s.info(i18n.Tf("rdp.certificate_changed_refused", host, port))
		return
	}
	if fingerprint == "" {
		fingerprint = "?"
	}
	s.info(i18n.Tf("rdp.certificate_refused", host, port, fingerprint))
}

// info forwards an informative message (gateway banner, logon info) without a state change.
func (s *Session) info(msg string) {
	payload, _ := json.Marshal(map[string]string{"t": "info", "msg": msg})
	s.mu.Lock()
	s.queueTextLocked(payload)
	s.mu.Unlock()
}

func (s *Session) queueTextLocked(payload []byte) {
	for v := range s.viewers {
		v.queue(payload)
		v.signal()
	}
}

func (s *Session) stateMessageLocked() []byte {
	b, _ := json.Marshal(map[string]string{"t": "state", "s": s.state, "msg": s.stateMsg})
	return b
}

func (s *Session) sizeMessageLocked() []byte {
	b, _ := json.Marshal(map[string]interface{}{"t": "size", "w": s.width, "h": s.height, "hd": s.hiDPI})
	return b
}

// pointer updates the cursor shape: kind is "image", "hidden" or "default".
func (s *Session) pointer(kind string, w, h, hx, hy int, rgba []byte) {
	m := map[string]interface{}{"t": "cursor", "kind": kind}
	if kind == "image" && w > 0 && h > 0 {
		img := &image.NRGBA{Pix: append([]byte(nil), rgba[:w*h*4]...), Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err == nil {
			m["png"] = base64.StdEncoding.EncodeToString(buf.Bytes())
			m["x"], m["y"] = hx, hy
		}
	}
	payload, _ := json.Marshal(m)
	s.mu.Lock()
	s.cursor = payload
	s.queueTextLocked(payload)
	s.mu.Unlock()
}
