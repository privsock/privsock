// Package rdpembed runs RDP sessions inside the application: libfreerdp (cgo,
// build tag "freerdp") renders the remote desktop into a framebuffer that is
// streamed over a local WebSocket to one or more viewers (the application tab,
// or a detached window). Viewers send keyboard / mouse / resize events back.
package rdpembed

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"github.com/gorilla/websocket"

	"privsock/internal/i18n"
)

// Session states.
const (
	StateConnecting = "connecting"
	StateConnected  = "connected"
	StateClosed     = "closed"
)

// engine is the RDP implementation driving a session.
type engine interface {
	key(down, repeat bool, scancode uint32)
	unicode(code uint16)
	mouse(flags, x, y uint16)
	resize(width, height, scale int) error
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
}

// Rendering model:
// FreeRDP draws straight into a buffer we own; on each frame its callback only
// reports the rectangles that changed, which mark 64×64 tiles dirty — no copy
// on FreeRDP's thread, so frame acknowledgements leave immediately. Each
// viewer's writer then reads the current content of its dirty tiles and sends
// them as one bundle, drawn at once by the viewer on the next display frame.
// Under heavy updates intermediate frames are skipped, never queued.
const tileSize = 64

// Binary records (little endian: type u8, x, y, w, h u16, payload). A WebSocket
// message is a bundle: msgBundle followed by records, presented together.
const (
	msgRaw    = 1 // payload: w*h RGBA pixels
	msgFill   = 2 // payload: one RGBA colour for the whole rectangle
	msgBundle = 3
)

type viewer struct {
	// Guarded by Session.mu.
	texts    [][]byte // pending control messages (JSON)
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

// waitWindow blocks until the viewer has drawn enough of what was sent.
func (v *viewer) waitWindow() bool {
	timeout := time.NewTimer(ackTimeout)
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

// Session is one embedded RDP connection.
type Session struct {
	ID    string
	Title string
	token string
	hiDPI bool // desktop in physical pixels: viewers draw it 1:1 on HiDPI screens

	noUnicode bool   // guarded by mu: Unicode keyboard events not accepted by the server
	graphics  string // guarded by mu: "gfx", "legacy" or "" (not known yet)

	benchSent, benchBytes atomic.Int64 // bundles / bytes sent (benchmark report)
	statSent, statBytes   atomic.Int64 // same, for the trace

	// Update statistics for the trace, guarded by mu.
	statFrames, statRects, statPixels int
	statStart                         time.Time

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
	viewers  map[*viewer]struct{}
	eng      engine
	latency  *latencyStats // synthetic sessions only

	// The pixel buffer (BGRA, written by FreeRDP) is guarded by pixMu: readers
	// are the viewers' encoders, the writer is a desktop resize.
	pixMu     sync.RWMutex
	pix       []byte
	pixStride int
	pixGen    int

	onState func(StateEvent)

	clipboard Clipboard // nil: no shared clipboard
	clip      clipState
}

// ---------------------------------------------------------------- engine callbacks

func (s *Session) setState(state, msg string) {
	s.mu.Lock()
	if s.state == StateClosed {
		s.mu.Unlock()
		return
	}
	s.state = state
	if msg != "" || state != StateConnected {
		s.stateMsg = msg
	}
	s.queueTextLocked(s.stateMessageLocked())
	s.mu.Unlock()
	if s.onState != nil {
		s.onState(StateEvent{ID: s.ID, State: state, Message: msg})
	}
}

// info forwards an informative message (gateway banner, logon info) without a state change.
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

func (s *Session) capsMessageLocked() []byte {
	m := map[string]interface{}{"t": "caps", "unicode": !s.noUnicode}
	if s.graphics != "" {
		m["graphics"] = s.graphics
	}
	b, _ := json.Marshal(m)
	return b
}

func (s *Session) info(msg string) {
	payload, _ := json.Marshal(map[string]string{"t": "info", "msg": msg})
	s.mu.Lock()
	s.queueTextLocked(payload)
	s.mu.Unlock()
}

func (s *Session) queueTextLocked(payload []byte) {
	for v := range s.viewers {
		v.texts = append(v.texts, payload)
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

func (s *Session) markAllLocked(v *viewer) {
	v.dirty = make([]bool, s.tilesX*s.tilesY)
	for i := range v.dirty {
		v.dirty[i] = true
	}
	v.anyDirty = len(v.dirty) > 0
}

// desktopBuffer installs the pixel buffer FreeRDP renders into (BGRA, rows of
// stride bytes); a nil buffer detaches it before FreeRDP frees it.
func (s *Session) desktopBuffer(w, h, stride int, pix []byte) {
	s.pixMu.Lock()
	defer s.pixMu.Unlock()
	s.pix, s.pixStride = pix, stride
	s.pixGen++
	if pix == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.width, s.height = w, h
	s.tilesX, s.tilesY = (w+tileSize-1)/tileSize, (h+tileSize-1)/tileSize
	s.gen = s.pixGen
	size := s.sizeMessageLocked()
	for v := range s.viewers {
		v.texts = append(v.texts, size)
		s.markAllLocked(v)
		v.signal()
	}
}

// desktopSize allocates a Go-owned buffer (synthetic sessions and tests).
func (s *Session) desktopSize(w, h int) {
	s.desktopBuffer(w, h, w*4, make([]byte, w*h*4))
}

// dirty marks rectangles (x, y, w, h quadruples) as changed. Called on
// FreeRDP's thread for every frame: it must stay cheap.
func (s *Session) dirty(rects []int32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Trace: what the server updates, every 3 s (frames, rectangles, pixels),
	// against what reaches the viewers (bundles).
	s.statFrames++
	s.statRects += len(rects) / 4
	if d := time.Since(s.statStart); d >= 3*time.Second {
		tracef("stats server %.0f img/s %.0f rect/s %.1f Mpx/s, sent %.0f img/s %.0f Mo/s",
			float64(s.statFrames)/d.Seconds(), float64(s.statRects)/d.Seconds(), float64(s.statPixels)/d.Seconds()/1e6,
			float64(s.statSent.Swap(0))/d.Seconds(), float64(s.statBytes.Swap(0))/d.Seconds()/1e6)
		s.statFrames, s.statRects, s.statPixels, s.statStart = 0, 0, 0, time.Now()
	}
	for i := 0; i+3 < len(rects); i += 4 {
		x, y, w, h := int(rects[i]), int(rects[i+1]), int(rects[i+2]), int(rects[i+3])
		if x < 0 {
			w += x
			x = 0
		}
		if y < 0 {
			h += y
			y = 0
		}
		w = min(w, s.width-x)
		h = min(h, s.height-y)
		if w <= 0 || h <= 0 {
			continue
		}
		s.statPixels += w * h
		tx0, tx1 := x/tileSize, (x+w-1)/tileSize
		ty0, ty1 := y/tileSize, (y+h-1)/tileSize
		for v := range s.viewers {
			for ty := ty0; ty <= ty1; ty++ {
				row := v.dirty[ty*s.tilesX : (ty+1)*s.tilesX]
				for tx := tx0; tx <= tx1; tx++ {
					row[tx] = true
				}
			}
			v.anyDirty = true
		}
	}
	for v := range s.viewers {
		if v.anyDirty {
			v.signal()
		}
	}
}

// frame copies a BGRA rectangle into the Go-owned buffer and marks it dirty
// (synthetic sessions and tests; FreeRDP renders in place).
func (s *Session) frame(x, y, w, h int, src []byte, stride int) {
	s.pixMu.Lock()
	for row := 0; row < h; row++ {
		off := (y+row)*s.pixStride + x*4
		copy(s.pix[off:off+w*4], src[row*stride:row*stride+w*4])
	}
	s.pixMu.Unlock()
	s.dirty([]int32{int32(x), int32(y), int32(w), int32(h)})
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

// bgraToRGBA swaps the red and blue channels and forces an opaque alpha (the
// GDI does not guarantee one; the canvas needs it). Two pixels per step.
func bgraToRGBA(dst, src []byte) {
	n := len(src) &^ 7
	dst = dst[:len(src)]
	for i := 0; i < n; i += 8 {
		v := binary.LittleEndian.Uint64(src[i:])
		binary.LittleEndian.PutUint64(dst[i:], 0xFF000000FF000000|(v&0x0000FF000000FF00)|
			(v&0x000000FF000000FF)<<16|(v>>16)&0x000000FF000000FF)
	}
	if n+4 <= len(src) {
		v := binary.LittleEndian.Uint32(src[n:])
		binary.LittleEndian.PutUint32(dst[n:], 0xFF000000|(v&0x0000FF00)|(v&0xFF)<<16|(v>>16)&0xFF)
	}
}

func putRecordHeader(b []byte, kind byte, x, y, w, h int) {
	b[0] = kind
	binary.LittleEndian.PutUint16(b[1:], uint16(x))
	binary.LittleEndian.PutUint16(b[3:], uint16(y))
	binary.LittleEndian.PutUint16(b[5:], uint16(w))
	binary.LittleEndian.PutUint16(b[7:], uint16(h))
}

const recordHeader = 9

// dirtySnapshot is the set of tiles to send, taken under Session.mu.
type dirtySnapshot struct {
	gen, width, height, tilesX, tilesY int
	tiles                              []bool
}

// takeDirtyLocked moves the dirty tiles of a viewer into a snapshot.
func (s *Session) takeDirtyLocked(v *viewer) *dirtySnapshot {
	if !v.anyDirty {
		return nil
	}
	snap := &dirtySnapshot{gen: s.gen, width: s.width, height: s.height, tilesX: s.tilesX, tilesY: s.tilesY,
		tiles: append([]bool(nil), v.dirty...)}
	for i := range v.dirty {
		v.dirty[i] = false
	}
	v.anyDirty = false
	return snap
}

// encode builds the bundle of a snapshot from the current pixels: runs of
// adjacent dirty tiles of a row become one raw rectangle, single-colour tiles
// a fill. Returns nil if the desktop was resized meanwhile (everything is
// already marked dirty again in that case).
func (s *Session) encode(snap *dirtySnapshot) []byte { return s.encodeInto(snap, nil) }

// tileRecord is one record of a bundle, planned before being written.
type tileRecord struct {
	kind       byte
	x, y, w, h int
	color      [4]byte // fill: BGRA
}

func (r *tileRecord) size() int {
	if r.kind == msgFill {
		return recordHeader + 4
	}
	return recordHeader + r.w*r.h*4
}

// Encoding of a large update is spread over the processors, by rows of tiles.
const parallelTiles = 32 // dirty tiles from which the encoding is parallel

// encodeInto is encode reusing buf (the previous bundle, already sent) for the
// output: a full HiDPI frame is ~20 MB, allocating and zeroing it each time
// cost as much as converting it.
func (s *Session) encodeInto(snap *dirtySnapshot, buf []byte) []byte {
	s.pixMu.RLock()
	defer s.pixMu.RUnlock()
	if snap.gen != s.pixGen || s.pix == nil {
		return nil
	}
	pix, stride := s.pix, s.pixStride
	dirtyTiles := 0
	for _, d := range snap.tiles {
		if d {
			dirtyTiles++
		}
	}
	if dirtyTiles == 0 {
		return nil
	}
	workers := 1
	if dirtyTiles >= parallelTiles {
		workers = min(runtime.GOMAXPROCS(0), snap.tilesY)
	}

	// 1. Plan the records of each row of tiles (single-colour detection reads
	// every pixel of the dirty tiles).
	rows := make([][]tileRecord, snap.tilesY)
	sizes := make([]int, snap.tilesY)
	forEachRow(snap.tilesY, workers, func(ty int) {
		rows[ty] = planRow(snap, ty, pix, stride)
		for i := range rows[ty] {
			sizes[ty] += rows[ty][i].size()
		}
	})
	offsets := make([]int, snap.tilesY)
	total := 1
	for ty, n := range sizes {
		offsets[ty] = total
		total += n
	}
	if total == 1 {
		return nil
	}

	// 2. Write them, each row of tiles at its offset.
	if cap(buf) < total {
		buf = make([]byte, total, total+total/4)
	}
	out := buf[:total]
	out[0] = msgBundle
	forEachRow(snap.tilesY, workers, func(ty int) {
		o := offsets[ty]
		for i := range rows[ty] {
			r := &rows[ty][i]
			putRecordHeader(out[o:], r.kind, r.x, r.y, r.w, r.h)
			o += recordHeader
			if r.kind == msgFill {
				out[o], out[o+1], out[o+2], out[o+3] = r.color[2], r.color[1], r.color[0], 0xFF
				o += 4
				continue
			}
			rowBytes := r.w * 4
			for row := 0; row < r.h; row++ {
				off := (r.y+row)*stride + r.x*4
				bgraToRGBA(out[o:o+rowBytes], pix[off:off+rowBytes])
				o += rowBytes
			}
		}
	})
	return out
}

// planRow lists the records of one row of tiles.
func planRow(snap *dirtySnapshot, ty int, pix []byte, stride int) []tileRecord {
	y := ty * tileSize
	h := min(tileSize, snap.height-y)
	var recs []tileRecord
	runStart := -1
	flush := func(end int) {
		if runStart < 0 {
			return
		}
		x := runStart * tileSize
		recs = append(recs, tileRecord{kind: msgRaw, x: x, y: y, w: min(end*tileSize, snap.width) - x, h: h})
		runStart = -1
	}
	for tx := 0; tx < snap.tilesX; tx++ {
		if !snap.tiles[ty*snap.tilesX+tx] {
			flush(tx)
			continue
		}
		x := tx * tileSize
		w := min(tileSize, snap.width-x)
		if c, ok := uniformTile(pix, stride, x, y, w, h); ok {
			flush(tx)
			recs = append(recs, tileRecord{kind: msgFill, x: x, y: y, w: w, h: h, color: c})
			continue
		}
		if runStart < 0 {
			runStart = tx
		}
	}
	flush(snap.tilesX)
	return recs
}

// uniformTile reports whether a tile has a single colour: its first row is
// made of its first pixel, and every other row equals the first one.
func uniformTile(pix []byte, stride, x, y, w, h int) ([4]byte, bool) {
	first := pix[y*stride+x*4:][:w*4]
	c := [4]byte{first[0], first[1], first[2], first[3]}
	p := binary.LittleEndian.Uint32(first)
	for i := 4; i < len(first); i += 4 {
		if binary.LittleEndian.Uint32(first[i:]) != p {
			return c, false
		}
	}
	for row := 1; row < h; row++ {
		off := (y+row)*stride + x*4
		if !bytes.Equal(pix[off:off+w*4], first) {
			return c, false
		}
	}
	return c, true
}

// forEachRow runs fn for rows 0..n-1 on up to workers goroutines.
func forEachRow(n, workers int, fn func(row int)) {
	if workers <= 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				fn(i)
			}
		}()
	}
	wg.Wait()
}

// ---------------------------------------------------------------- viewer protocol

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
		s.mu.Lock()
		w, h := s.width, s.height
		s.mu.Unlock()
		tracef("mouse f=%#x x=%d y=%d desk=%dx%d", m.F, m.X, m.Y, w, h)
		e.mouse(m.F, clamp16(m.X, w), clamp16(m.Y, h))
	case "resize":
		if m.W >= 200 && m.H >= 200 && m.W <= 8192 && m.H <= 8192 {
			_ = e.resize(m.W, m.H, min(max(m.SC, 100), 500))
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

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 1 << 20,
	// Viewers are local webviews (wails:// or http://wails.localhost origins):
	// the per-session token is what authorises the connection.
	CheckOrigin: func(*http.Request) bool { return true },
}

func (s *Session) serveViewer(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	v := &viewer{wake: make(chan struct{}, 1), done: make(chan struct{}), ackCh: make(chan struct{}, 1)}
	s.mu.Lock()
	v.texts = append(v.texts, s.stateMessageLocked())
	if s.noUnicode || s.graphics != "" {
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
	defer func() {
		s.mu.Lock()
		delete(s.viewers, v)
		s.mu.Unlock()
		conn.Close()
	}()

	go func() {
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
			if m.T == "pong" {
				if s.latency != nil {
					s.latency.add(time.Since(time.Unix(0, m.TS)))
				}
				continue
			}
			if m.T == "ack" {
				v.acked.Store(m.B)
				select {
				case v.ackCh <- struct{}{}:
				default:
				}
				continue
			}
			s.handleInput(m)
		}
	}()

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
		// One round: control messages, then one bundle of everything dirty.
		// Updates arriving meanwhile only mark tiles: the next round (paced)
		// picks them up.
		for {
			round := time.Now() // the pace counts from the snapshot, not from the end of the send
			s.mu.Lock()
			texts := v.texts
			v.texts = nil
			snap := s.takeDirtyLocked(v)
			s.mu.Unlock()
			var bundle []byte
			if snap != nil {
				bundle = s.encodeInto(snap, v.buf)
				if bundle == nil {
					continue // resized meanwhile: send the new size and content
				}
			}
			for _, t := range texts {
				if conn.WriteMessage(websocket.TextMessage, t) != nil {
					return
				}
			}
			if bundle != nil {
				if conn.WriteMessage(websocket.BinaryMessage, bundle) != nil {
					return
				}
				v.buf = bundle // sent: reusable for the next one
				v.sent += int64(len(bundle))
				v.lastBundle = int64(len(bundle))
				lastSend = round
				s.benchSent.Add(1)
				s.benchBytes.Add(int64(len(bundle)))
				s.statSent.Add(1)
				s.statBytes.Add(int64(len(bundle)))
				tracef("bundle bytes=%d", len(bundle))
			}
			break
		}
		s.mu.Lock()
		pending := v.anyDirty || len(v.texts) > 0
		s.mu.Unlock()
		if pending {
			v.signal()
		}
	}
}

// ---------------------------------------------------------------- manager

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
	if !ok || r.URL.Query().Get("token") != s.token {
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

// Start opens a session with FreeRDP command line arguments (without argv[0]).
// hiDPI tells viewers the desktop is in physical pixels (drawn 1:1 on HiDPI screens).
func (m *Manager) Start(id, title string, args []string, hiDPI bool) (*Session, error) {
	if !Available() {
		return nil, i18n.Error("rdp.embedded_rdp_engine_not")
	}
	if err := m.ensureServer(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	clipboard := m.clipboard
	m.mu.Unlock()
	s := &Session{
		ID: id, Title: title, token: randomToken(), state: StateConnecting,
		viewers: map[*viewer]struct{}{}, onState: m.onState, hiDPI: hiDPI, clipboard: clipboard,
	}
	m.mu.Lock()
	m.sessions[id] = s
	m.mu.Unlock()
	if err := startEngine(s, args); err != nil {
		m.mu.Lock()
		delete(m.sessions, id)
		m.mu.Unlock()
		return nil, err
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
	if !ok {
		return
	}
	s.mu.Lock()
	e := s.eng
	s.mu.Unlock()
	if e != nil {
		e.stop()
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
