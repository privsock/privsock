package rdpembed

import (
	"cmp"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

type viewer struct {
	conn *websocket.Conn // nil for a viewer registered without connection (tests)

	// Guarded by Session.mu.
	texts    [][]byte // pending control messages (JSON), at most maxPendingTexts
	dirty    []bool   // per tile
	anyDirty bool

	wake chan struct{} // capacity 1: "something to send"
	done chan struct{}

	// Flow control: the viewer acknowledges the bytes it has drawn; no more
	// than flowWindow bytes are left in flight, so neither the socket nor the
	// webview buffers frames (which would add latency).
	sent       int64
	lastBundle int64  // size of the last bundle sent
	buf        []byte // output buffer of the bundles, reused (written by the viewer's writer only)
	acked      atomic.Int64
	ackCh      chan struct{} // capacity 1
	ackTimeout time.Duration // Session.ackTimeout when registered

	writeTimeout time.Duration // Session.writeTimeout when registered
}

// Pacing of the bundles sent to a viewer (see serveViewer).
const (
	frameInterval = 15 * time.Millisecond // just under a 60 Hz display frame
	gatherDelay   = 2 * time.Millisecond
)

const (
	flowWindow = 4 << 20
	ackTimeout = 3 * time.Second // viewers that never acknowledge are not blocked forever
)

// A viewer that does not read (its webview stalled) is not waited for
// forever: each write has viewerWriteTimeout (a full HiDPI bundle, ~20 MB,
// takes milliseconds on the loopback), and its pending control messages are
// bounded (maxPendingTexts).
const (
	viewerWriteTimeout = 10 * time.Second
	// viewerCloseGrace: after Stop, the viewers still connected are closed
	// (the engine reports the closed state when its thread ends, and the
	// viewers get it before; one that never ends does not keep them open).
	viewerCloseGrace = 3 * time.Second
)

const maxPendingTexts = 256

// queue adds a control message for the viewer (Session.mu held). Beyond
// maxPendingTexts the oldest message that only informs (info, cursor,
// clipboard, ping) is dropped; when all are state, size or capabilities, the
// oldest (a newer one of the same kind follows it).
func (v *viewer) queue(payload []byte) {
	v.texts = append(v.texts, payload)
	if len(v.texts) <= maxPendingTexts {
		return
	}
	drop := 0
	for i, t := range v.texts {
		if !essentialText(t) {
			drop = i
			break
		}
	}
	v.texts = append(v.texts[:drop], v.texts[drop+1:]...)
}

// essentialText tells whether a control message describes the session (its
// latest value matters) rather than an event that may be lost.
func essentialText(payload []byte) bool {
	var m struct {
		T string `json:"t"`
	}
	_ = json.Unmarshal(payload, &m)
	switch m.T {
	case "state", "size", "caps":
		return true
	}
	return false
}

// waitWindow blocks until the viewer has drawn enough of what was sent.
func (v *viewer) waitWindow() bool {
	timeout := time.NewTimer(v.ackTimeout)
	defer timeout.Stop()
	// One bundle may be in flight while the viewer draws the previous one
	// (a full HiDPI frame is ~20 MB, more than flowWindow).
	window := max(int64(flowWindow), v.lastBundle+v.lastBundle/2)
	for v.sent-v.acked.Load() > window {
		select {
		case <-v.ackCh:
		case <-v.done:
			return false
		case <-timeout.C:
			return true
		}
	}
	return true
}

func (v *viewer) signal() {
	select {
	case v.wake <- struct{}{}:
	default:
	}
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 1 << 20,
	// Viewers are local webviews (wails:// or http://wails.localhost origins):
	// the per-session token is what authorises the connection.
	CheckOrigin: func(*http.Request) bool { return true },
}

// maxViewerMessage bounds a message from a viewer (the largest is a text to
// type).
const maxViewerMessage = 4 << 20

func (s *Session) serveViewer(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(maxViewerMessage)
	v := s.registerViewer(conn)
	defer func() {
		s.mu.Lock()
		delete(s.viewers, v)
		s.mu.Unlock()
		v.buf = nil // a full HiDPI bundle is ~20 MB
		conn.Close()
	}()
	go s.readLoop(conn, v)
	s.writeLoop(conn, v)
}

// registerViewer adds a viewer, with what it must know first: state,
// capabilities, size, cursor, and the whole screen.
func (s *Session) registerViewer(conn *websocket.Conn) *viewer {
	v := &viewer{conn: conn, wake: make(chan struct{}, 1), done: make(chan struct{}), ackCh: make(chan struct{}, 1)}
	s.mu.Lock()
	v.ackTimeout = cmp.Or(s.ackTimeout, ackTimeout)
	v.writeTimeout = cmp.Or(s.writeTimeout, viewerWriteTimeout)
	v.texts = append(v.texts, s.stateMessageLocked())
	if s.capsKnownLocked() {
		v.texts = append(v.texts, s.capsMessageLocked())
	}
	if s.width > 0 && s.tilesX > 0 {
		v.texts = append(v.texts, s.sizeMessageLocked())
		s.markAllLocked(v)
	}
	if s.cursor != nil {
		v.texts = append(v.texts, s.cursor)
	}
	s.viewers[v] = struct{}{}
	s.mu.Unlock()
	v.signal()
	return v
}

// readLoop handles the viewer's messages (input, acknowledgements) until its
// connection ends.
func (s *Session) readLoop(conn *websocket.Conn, v *viewer) {
	defer close(v.done)
	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var m inputMessage
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		switch m.T {
		case "pong":
			if s.latency != nil {
				s.latency.add(time.Since(time.Unix(0, m.TS)))
			}
		case "ack":
			v.acked.Store(m.B)
			select {
			case v.ackCh <- struct{}{}:
			default:
			}
		default:
			s.handleInput(m)
		}
	}
}

// writeLoop sends the updates to the viewer, paced, until the viewer leaves
// or the session is over.
func (s *Session) writeLoop(conn *websocket.Conn, v *viewer) {
	var lastSend time.Time
	for {
		select {
		case <-v.done:
			return
		case <-v.wake:
		}
		// Gather the updates of one display frame. Without graphics pipeline
		// the server sends each 64×64 bitmap as a separate update, spread
		// over the frame (thousands per second when a window moves): sent one
		// by one, a window would be drawn in pieces over several display
		// frames. At most one bundle per display frame, and a short gathering
		// delay for a burst that starts.
		wait := max(time.Until(lastSend.Add(frameInterval)), gatherDelay)
		select {
		case <-v.done:
			return
		case <-time.After(wait):
		}
		// Wait for the viewer to draw what it has before taking the tiles:
		// the bundle then carries the freshest content.
		if !v.waitWindow() {
			return
		}
		round := time.Now() // the pace counts from the snapshot, not from the end of the send
		sent, closed, err := s.sendRound(conn, v)
		if err != nil {
			return
		}
		if sent {
			lastSend = round
		}
		if closed {
			// The viewer has the final state: nothing more will come.
			_ = conn.WriteControl(websocket.CloseMessage,
				websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
			return
		}
		s.mu.Lock()
		pending := v.anyDirty || len(v.texts) > 0
		s.mu.Unlock()
		if pending {
			v.signal()
		}
	}
}

// sendRound sends the pending control messages, then one bundle of
// everything dirty. Updates arriving meanwhile only mark tiles: the next
// round (paced) picks them up. closed reports that the session was over when
// the messages were taken (its final state is among them, or already sent).
func (s *Session) sendRound(conn *websocket.Conn, v *viewer) (sent, closed bool, err error) {
	var texts [][]byte
	var bundle []byte
	for {
		s.mu.Lock()
		texts = append(texts, v.texts...)
		v.texts = nil
		snap := s.takeDirtyLocked(v)
		closed = s.state == StateClosed
		s.mu.Unlock()
		if snap == nil {
			break
		}
		if bundle = s.encodeInto(snap, v.buf); bundle != nil {
			break
		}
		// Resized meanwhile: take the new size message and content too.
	}
	for _, t := range texts {
		_ = conn.SetWriteDeadline(time.Now().Add(v.writeTimeout))
		if err := conn.WriteMessage(websocket.TextMessage, t); err != nil {
			return false, closed, err
		}
	}
	if bundle == nil {
		return false, closed, nil
	}
	_ = conn.SetWriteDeadline(time.Now().Add(v.writeTimeout))
	if err := conn.WriteMessage(websocket.BinaryMessage, bundle); err != nil {
		return false, closed, err
	}
	v.buf = bundle // sent: reusable for the next one
	v.sent += int64(len(bundle))
	v.lastBundle = int64(len(bundle))
	s.benchSent.Add(1)
	s.benchBytes.Add(int64(len(bundle)))
	s.statSent.Add(1)
	s.statBytes.Add(int64(len(bundle)))
	tracef("bundle bytes=%d", len(bundle))
	return true, closed, nil
}
