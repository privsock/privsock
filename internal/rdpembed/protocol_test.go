package rdpembed

// End-to-end tests of the viewer protocol: a session driven by a fake engine
// (no libfreerdp) is served by the manager's local WebSocket server, and test
// viewers speak the same protocol as frontend/src/rdp/RdpView.tsx.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const waitTimeout = 5 * time.Second

// ---------------------------------------------------------------- fake engine

type fakeEngine struct {
	resizeRefused bool // resize fails (no display channel)
	events        chan string
	stopped       chan struct{}
	stopOnce      sync.Once
	onStop        func()
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{events: make(chan string, 1024), stopped: make(chan struct{})}
}

func (e *fakeEngine) key(down, repeat bool, sc uint32) {
	e.events <- fmt.Sprintf("key down=%v repeat=%v sc=%#x", down, repeat, sc)
}
func (e *fakeEngine) unicode(code uint16) { e.events <- fmt.Sprintf("unicode %#x", code) }
func (e *fakeEngine) mouse(flags, x, y uint16) {
	e.events <- fmt.Sprintf("mouse f=%#x x=%d y=%d", flags, x, y)
}
func (e *fakeEngine) resize(w, h, scale int) bool {
	e.events <- fmt.Sprintf("resize %dx%d scale=%d", w, h, scale)
	return !e.resizeRefused
}
func (e *fakeEngine) clipAnnounce(text bool) { e.events <- fmt.Sprintf("clip announce %v", text) }
func (e *fakeEngine) clipRespond(data []byte, ok bool) {
	e.events <- fmt.Sprintf("clip respond ok=%v %q", ok, data)
}
func (e *fakeEngine) stop() {
	e.stopOnce.Do(func() {
		close(e.stopped)
		if e.onStop != nil {
			// Like libfreerdp: the session thread ends, then reports the state.
			go e.onStop()
		}
	})
}

// expectEvents waits for exactly the given engine events, in order.
func (e *fakeEngine) expectEvents(t *testing.T, want ...string) {
	t.Helper()
	var got []string
	timeout := time.After(waitTimeout)
	for len(got) < len(want) {
		select {
		case ev := <-e.events:
			got = append(got, ev)
		case <-timeout:
			t.Fatalf("engine events: got %q, want %q", got, want)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("engine events:\n got  %q\n want %q", got, want)
	}
}

func (e *fakeEngine) expectNoEvent(t *testing.T, d time.Duration) {
	t.Helper()
	if len(e.events) > 0 {
		t.Fatalf("unexpected engine event %q", <-e.events)
	}
	if d == 0 {
		return
	}
	select {
	case ev := <-e.events:
		t.Fatalf("unexpected engine event %q", ev)
	case <-time.After(d):
	}
}

// ---------------------------------------------------------------- sessions

var sessionSeq atomic.Int64

type stateRecorder struct {
	mu     sync.Mutex
	events []StateEvent
}

func (r *stateRecorder) add(e StateEvent) {
	r.mu.Lock()
	r.events = append(r.events, e)
	r.mu.Unlock()
}

func (r *stateRecorder) list() []StateEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]StateEvent(nil), r.events...)
}

// newTestSession registers a connected session driven by a fake engine on a
// manager of its own (desktop w×h, uniform, when w > 0).
func newTestSession(t *testing.T, w, h int) (*Manager, *Session, *fakeEngine, *stateRecorder) {
	t.Helper()
	rec := &stateRecorder{}
	m := NewManager(rec.add)
	if err := m.ensureServer(); err != nil {
		t.Fatal(err)
	}
	s, e := addTestSession(t, m)
	if w > 0 {
		s.desktopSize(w, h)
	}
	return m, s, e, rec
}

func addTestSession(t *testing.T, m *Manager) (*Session, *fakeEngine) {
	t.Helper()
	e := newFakeEngine()
	id := fmt.Sprintf("test-%d", sessionSeq.Add(1))
	s := &Session{ID: id, token: randomToken(), state: StateConnected,
		viewers: map[*viewer]struct{}{}, eng: e, onState: m.onState}
	e.onStop = func() { s.setState(StateClosed, "") }
	m.mu.Lock()
	m.sessions[id] = s
	m.mu.Unlock()
	t.Cleanup(func() { m.Stop(id) })
	return s, e
}

func (s *Session) viewerCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.viewers)
}

// waitFor polls a condition (state that has no event to wait on).
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// fill paints a rectangle of the desktop with a BGRA colour (no dirty marking).
func (s *Session) fill(x, y, w, h int, b, g, r byte) {
	s.pixMu.Lock()
	defer s.pixMu.Unlock()
	for row := y; row < y+h; row++ {
		for col := x; col < x+w; col++ {
			o := row*s.pixStride + col*4
			s.pix[o], s.pix[o+1], s.pix[o+2], s.pix[o+3] = b, g, r, 0
		}
	}
}

// texture paints a non-uniform pattern (no dirty marking).
func (s *Session) texture(x, y, w, h int, seed byte) {
	s.pixMu.Lock()
	defer s.pixMu.Unlock()
	for row := y; row < y+h; row++ {
		for col := x; col < x+w; col++ {
			o := row*s.pixStride + col*4
			s.pix[o], s.pix[o+1], s.pix[o+2] = byte(col)+seed, byte(row), byte(col^row)
		}
	}
}

// rgba returns the desktop as the viewer should draw it.
func (s *Session) rgba() (w, h int, out []byte) {
	s.pixMu.RLock()
	defer s.pixMu.RUnlock()
	s.mu.Lock()
	w, h = s.width, s.height
	s.mu.Unlock()
	out = make([]byte, w*h*4)
	for row := 0; row < h; row++ {
		bgraToRGBA(out[row*w*4:(row+1)*w*4], s.pix[row*s.pixStride:row*s.pixStride+w*4])
	}
	return w, h, out
}

// ---------------------------------------------------------------- test viewer

type wsMsg struct {
	text []byte    // control message (JSON)
	bin  []byte    // bundle
	at   time.Time // arrival
}

func (m wsMsg) kind() string {
	if m.bin != nil {
		return "bundle"
	}
	var v struct{ T string }
	_ = json.Unmarshal(m.text, &v)
	return v.T
}

type testViewer struct {
	t        *testing.T
	conn     *websocket.Conn
	msgs     chan wsMsg
	wmu      sync.Mutex
	received atomic.Int64 // bundle bytes received ("drawn")
}

func dialURL(u string) (*websocket.Conn, *http.Response, error) {
	d := websocket.Dialer{HandshakeTimeout: waitTimeout}
	return d.Dial(u, nil)
}

// dialViewer connects a viewer; with autoAck it acknowledges every bundle
// right away, as a viewer that draws instantly.
func dialViewer(t *testing.T, m *Manager, id string, autoAck bool) *testViewer {
	t.Helper()
	u, err := m.URL(id)
	if err != nil {
		t.Fatal(err)
	}
	conn, _, err := dialURL(u)
	if err != nil {
		t.Fatal(err)
	}
	v := &testViewer{t: t, conn: conn, msgs: make(chan wsMsg, 4096)}
	t.Cleanup(func() { conn.Close() })
	go func() {
		defer close(v.msgs)
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if kind == websocket.BinaryMessage {
				n := v.received.Add(int64(len(data)))
				if autoAck {
					v.write(map[string]interface{}{"t": "ack", "b": n})
				}
				v.msgs <- wsMsg{bin: data, at: time.Now()}
			} else {
				v.msgs <- wsMsg{text: data, at: time.Now()}
			}
		}
	}()
	return v
}

func (v *testViewer) write(msg interface{}) {
	b, _ := json.Marshal(msg)
	v.writeRaw(b)
}

func (v *testViewer) writeRaw(b []byte) {
	v.wmu.Lock()
	defer v.wmu.Unlock()
	_ = v.conn.WriteMessage(websocket.TextMessage, b)
}

func (v *testViewer) ack() { v.write(map[string]interface{}{"t": "ack", "b": v.received.Load()}) }

func (v *testViewer) next() wsMsg {
	v.t.Helper()
	select {
	case m, ok := <-v.msgs:
		if !ok {
			v.t.Fatal("viewer stream closed")
		}
		return m
	case <-time.After(waitTimeout):
		v.t.Fatal("timed out waiting for a viewer message")
	}
	return wsMsg{}
}

// nextKind skips messages up to the next one of the given kind.
func (v *testViewer) nextKind(kind string) wsMsg {
	v.t.Helper()
	for {
		if m := v.next(); m.kind() == kind {
			return m
		}
	}
}

// texts returns the control messages received before the next bundle, and that bundle.
func (v *testViewer) untilBundle() ([]map[string]interface{}, []byte) {
	v.t.Helper()
	var texts []map[string]interface{}
	for {
		m := v.next()
		if m.bin != nil {
			return texts, m.bin
		}
		var j map[string]interface{}
		if err := json.Unmarshal(m.text, &j); err != nil {
			v.t.Fatalf("bad control message %q", m.text)
		}
		texts = append(texts, j)
	}
}

func (v *testViewer) expectQuiet(d time.Duration) {
	v.t.Helper()
	select {
	case m, ok := <-v.msgs:
		if ok {
			v.t.Fatalf("unexpected message %s %q", m.kind(), m.text)
		}
	case <-time.After(d):
	}
}

func kinds(texts []map[string]interface{}) []string {
	var out []string
	for _, t := range texts {
		out = append(out, fmt.Sprint(t["t"]))
	}
	return out
}

// checkFullFrame draws a bundle on a blank canvas and compares it with the desktop.
func checkFullFrame(t *testing.T, s *Session, bundle []byte) []record {
	t.Helper()
	w, h, want := s.rgba()
	recs := parseBundle(t, bundle)
	canvas := make([]byte, w*h*4)
	covered := make([]int, w*h)
	for _, r := range recs {
		for row := 0; row < r.h; row++ {
			for col := 0; col < r.w; col++ {
				i := (r.y+row)*w + r.x + col
				covered[i]++
				if r.kind == msgRaw {
					copy(canvas[i*4:i*4+4], r.payload[(row*r.w+col)*4:])
				} else {
					copy(canvas[i*4:i*4+4], r.payload)
				}
			}
		}
	}
	for i, c := range covered {
		if c != 1 {
			t.Fatalf("pixel (%d,%d) drawn %d times", i%w, i/w, c)
		}
	}
	if string(canvas) != string(want) {
		t.Fatal("drawn frame differs from the desktop")
	}
	return recs
}

// ---------------------------------------------------------------- tests

func TestViewerAuthorization(t *testing.T) {
	t.Parallel()
	m, s, _, _ := newTestSession(t, 128, 64)
	other, _ := addTestSession(t, m)

	host, port, err := net.SplitHostPort(m.addr)
	if err != nil {
		t.Fatal(err)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		t.Fatalf("stream listens on %s, want a loopback address", m.addr)
	}
	if len(s.token) != 48 || s.token == other.token {
		t.Fatalf("weak or shared tokens %q %q", s.token, other.token)
	}
	// The listener is bound to the loopback interface only: another local
	// address of this machine does not answer on that port.
	if ip := nonLoopbackIP(); ip != "" {
		if c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, port), time.Second); err == nil {
			c.Close()
			t.Fatalf("stream reachable on %s", ip)
		}
	}

	good, _ := m.URL(s.ID)
	base := "ws://" + m.addr + "/rdp/" + s.ID
	for name, u := range map[string]string{
		"no token":      base,
		"empty token":   base + "?token=",
		"wrong token":   base + "?token=" + strings.Repeat("0", 48),
		"token prefix":  base + "?token=" + s.token[:47],
		"other session": base + "?token=" + other.token,
		"unknown id":    "ws://" + m.addr + "/rdp/nope?token=" + s.token,
		"other path":    "ws://" + m.addr + "/?token=" + s.token,
	} {
		conn, resp, err := dialURL(u)
		if err == nil {
			conn.Close()
			t.Fatalf("%s: connection accepted", name)
		}
		if resp == nil || resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s: got %v %v, want 403", name, resp, err)
		}
	}
	if s.viewerCount() != 0 {
		t.Fatal("rejected connections registered as viewers")
	}

	parsed, _ := url.Parse(good)
	if parsed.Query().Get("token") != s.token {
		t.Fatalf("URL %s does not carry the session token", good)
	}
	v := dialViewer(t, m, s.ID, true)
	if m := v.next(); m.kind() != "state" {
		t.Fatalf("first message %s, want state", m.kind())
	}
}

func nonLoopbackIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
			return n.IP.String()
		}
	}
	return ""
}

func TestFirstFrameIsFullScreen(t *testing.T) {
	t.Parallel()
	m, s, _, _ := newTestSession(t, 200, 130) // partial tiles on the right and bottom edges
	s.hiDPI = true
	s.fill(0, 0, 200, 130, 0x80, 0x50, 0x20)
	s.texture(10, 10, 40, 40, 0)             // tile (0,0) textured
	s.fill(128, 64, 64, 64, 0, 0, 0xFF)      // tile (2,1) red
	s.fill(192, 128, 8, 2, 0xFF, 0xFF, 0xFF) // bottom-right partial tile (8×2) white

	v := dialViewer(t, m, s.ID, true)
	texts, bundle := v.untilBundle()
	if got := kinds(texts); !reflect.DeepEqual(got, []string{"state", "size"}) {
		t.Fatalf("control messages before the first frame: %v", got)
	}
	if texts[0]["s"] != StateConnected {
		t.Fatalf("state %v", texts[0])
	}
	if texts[1]["w"] != 200.0 || texts[1]["h"] != 130.0 || texts[1]["hd"] != true {
		t.Fatalf("size %v", texts[1])
	}
	recs := checkFullFrame(t, s, bundle)
	var raw, fills int
	for _, r := range recs {
		if r.kind == msgRaw {
			raw++
			if r.x != 0 || r.y != 0 || r.w != 64 || r.h != 64 {
				t.Fatalf("raw record %+v, want tile (0,0) only", r)
			}
		} else {
			fills++
		}
	}
	if raw != 1 || fills != 4*3-1 {
		t.Fatalf("%d raw and %d fill records, want 1 and 11", raw, fills)
	}
	v.expectQuiet(50 * time.Millisecond) // nothing changed: nothing more is sent
}

func TestDirtyTilesBundledPerRound(t *testing.T) {
	t.Parallel()
	m, s, _, _ := newTestSession(t, 320, 192)
	v := dialViewer(t, m, s.ID, true)
	checkFullFrame(t, s, v.nextKind("bundle").bin)

	// Several updates of one engine frame: two adjacent textured tiles of a
	// row, a single-colour tile, and a textured tile on another row.
	s.texture(64, 0, 128, 64, 1)
	s.fill(256, 64, 64, 64, 0, 0xFF, 0)
	s.texture(0, 128, 10, 10, 2)
	s.dirty([]int32{64, 0, 128, 64, 256, 64, 64, 64, 0, 128, 10, 10})

	recs := parseBundle(t, v.nextKind("bundle").bin)
	want := []record{
		{kind: msgRaw, x: 64, y: 0, w: 128, h: 64}, // a run of two tiles: one rectangle
		{kind: msgFill, x: 256, y: 64, w: 64, h: 64},
		{kind: msgRaw, x: 0, y: 128, w: 64, h: 64},
	}
	if len(recs) != len(want) {
		t.Fatalf("records %+v, want %+v", recs, want)
	}
	for i, r := range recs {
		w := want[i]
		if r.kind != w.kind || r.x != w.x || r.y != w.y || r.w != w.w || r.h != w.h {
			t.Fatalf("record %d = %+v, want %+v", i, r, w)
		}
	}
	if fill := recs[1].payload; fill[0] != 0 || fill[1] != 0xFF || fill[2] != 0 || fill[3] != 0xFF {
		t.Fatalf("fill colour %v, want opaque green", fill)
	}
	v.expectQuiet(50 * time.Millisecond) // one round, one message
}

func TestDesktopResize(t *testing.T) {
	t.Parallel()
	m, s, _, _ := newTestSession(t, 128, 128)
	v := dialViewer(t, m, s.ID, true)
	v.nextKind("bundle")
	s.dirty([]int32{0, 0, 10, 10}) // pending update of the old desktop
	s.desktopSize(300, 150)
	s.texture(0, 0, 300, 150, 3)
	s.dirty([]int32{0, 0, 300, 150})
	size := v.nextKind("size")
	var j map[string]interface{}
	_ = json.Unmarshal(size.text, &j)
	if j["w"] != 300.0 || j["h"] != 150.0 {
		t.Fatalf("size %v", j)
	}
	// Bundles after the size message cover the new desktop entirely.
	waitFor(t, "full frame of the new size", func() bool {
		m := v.next()
		if m.bin == nil {
			return false
		}
		w, h, want := s.rgba()
		canvas := make([]byte, w*h*4)
		covered := 0
		for _, r := range parseBundle(t, m.bin) {
			if r.kind == msgRaw {
				for row := 0; row < r.h; row++ {
					copy(canvas[((r.y+row)*w+r.x)*4:], r.payload[row*r.w*4:(row+1)*r.w*4])
				}
			}
			covered += r.w * r.h
		}
		return covered == w*h && string(canvas) == string(want)
	})
}

func TestPacingSkipsIntermediateFrames(t *testing.T) {
	t.Parallel()
	const w, h = 256, 128
	m, s, _, _ := newTestSession(t, w, h)
	v := dialViewer(t, m, s.ID, true)
	v.nextKind("bundle")

	// The engine repaints the whole desktop with a new colour as fast as it
	// can (many frames per display frame) for 300 ms.
	frame := make([]byte, w*h*4)
	var last int
	start := time.Now()
	for k := 1; time.Since(start) < 300*time.Millisecond; k++ {
		for i := 0; i < len(frame); i += 4 {
			frame[i], frame[i+1] = byte(k), byte(k>>8)
		}
		s.frame(0, 0, w, h, frame, w*4)
		last = k
		runtime.Gosched()
	}

	var times []time.Time
	for {
		m := v.nextKind("bundle")
		times = append(times, m.at)
		recs := parseBundle(t, m.bin)
		if len(recs) != (w/tileSize)*(h/tileSize) {
			t.Fatalf("bundle of %d records: a frame was sent in pieces", len(recs))
		}
		// Every tile of a bundle comes from the same engine frame.
		k := int(recs[0].payload[2]) | int(recs[0].payload[1])<<8
		for _, r := range recs {
			if r.kind != msgFill || int(r.payload[2])|int(r.payload[1])<<8 != k {
				t.Fatalf("bundle mixes frames: %+v", r)
			}
		}
		if k == last {
			break // the freshest frame is always delivered
		}
	}
	n := len(times)
	// At most one bundle per frameInterval. Arrival times are measured by
	// the viewer and may be late, never early: the span from the start of
	// the updates to the last arrival bounds the server-side span.
	span := times[n-1].Sub(start)
	if max := int(span/frameInterval) + 2; n > max {
		t.Fatalf("%d bundles in %s: more than one per %s", n, span, frameInterval)
	}
	// Engine frames beyond that pace were skipped, not queued (on a loaded
	// machine the engine may itself be slower than the pace).
	if last > int(span/frameInterval)+2 && n >= last {
		t.Fatalf("%d bundles for %d engine frames: intermediate frames were not skipped", n, last)
	}
	t.Logf("%d engine frames → %d bundles in %s", last, n, span)
}

// flowProducer repaints the whole (textured) desktop until stopped, with the
// frame number in the first pixel; it returns the last frame number.
func flowProducer(s *Session, w, h int) (stop func() int) {
	frame := make([]byte, w*h*4)
	for i := 0; i < len(frame); i += 4 {
		frame[i], frame[i+1], frame[i+2] = byte(i), byte(i>>10), byte(i>>4)
	}
	quit, done := make(chan struct{}), make(chan int)
	go func() {
		k := 0
		for {
			select {
			case <-quit:
				done <- k
				return
			default:
			}
			k++
			frame[0], frame[1] = byte(k), byte(k>>8) // B, G: bytes 2 and 1 of the viewer's RGBA
			s.frame(0, 0, w, h, frame, w*4)
			time.Sleep(2 * time.Millisecond)
		}
	}()
	return func() int { close(quit); return <-done }
}

func frameNumber(t *testing.T, bundle []byte) int {
	r := parseBundle(t, bundle)[0]
	if r.kind != msgRaw || r.x != 0 || r.y != 0 {
		t.Fatalf("first record %+v", r)
	}
	return int(r.payload[2]) | int(r.payload[1])<<8
}

func TestFlowControlWindow(t *testing.T) {
	t.Parallel()
	// 512×512 textured frames are ≈ 1 MB: without acknowledgements, bundles
	// stop once 4 MB are in flight, i.e. after the fourth one.
	m, s, _, _ := newTestSession(t, 512, 512)
	s.texture(0, 0, 512, 512, 5) // the first frame is as large as the next ones
	v := dialViewer(t, m, s.ID, false)
	stop := flowProducer(s, 512, 512)
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	for i := 0; i < 4; i++ {
		v.nextKind("bundle")
	}
	if sent := v.received.Load(); sent <= flowWindow || sent-sent/4 > flowWindow {
		t.Fatalf("%d bytes received, want just over the %d window", sent, flowWindow)
	}
	v.expectQuiet(300 * time.Millisecond) // well below ackTimeout
	last := stop()
	stop = nil

	// Once the viewer has drawn everything, the next bundle carries the
	// freshest frame: the frames produced meanwhile were skipped, not queued.
	v.ack()
	if k := frameNumber(t, v.nextKind("bundle").bin); k != last {
		t.Fatalf("bundle after the stall shows frame %d, want the last one (%d)", k, last)
	}
	v.ack()
	v.expectQuiet(50 * time.Millisecond)
}

func TestFlowControlLargeFrames(t *testing.T) {
	t.Parallel()
	// Frames larger than 4 MB (≈ 4.2 MB here, 20 MB for a HiDPI screen): the
	// window is 1.5 × the last bundle, so one bundle may be in flight while
	// the viewer draws the previous one, and no more.
	m, s, _, _ := newTestSession(t, 1024, 1024)
	s.texture(0, 0, 1024, 1024, 6)
	v := dialViewer(t, m, s.ID, false)
	stop := flowProducer(s, 1024, 1024)
	defer stop()
	first := len(v.nextKind("bundle").bin)
	if first <= flowWindow {
		t.Fatalf("bundle of %d bytes, test needs more than %d", first, flowWindow)
	}
	v.nextKind("bundle")
	v.expectQuiet(300 * time.Millisecond)

	// The viewer has drawn the first bundle: exactly one more may leave.
	v.write(map[string]interface{}{"t": "ack", "b": first})
	v.nextKind("bundle")
	v.expectQuiet(300 * time.Millisecond)
}

func TestInputReachesEngineInOrder(t *testing.T) {
	t.Parallel()
	m, s, e, _ := newTestSession(t, 800, 600)
	v := dialViewer(t, m, s.ID, true)
	v.nextKind("bundle")

	for _, msg := range []interface{}{
		map[string]interface{}{"t": "m", "f": 0x0800, "x": 10, "y": 20},
		map[string]interface{}{"t": "k", "c": 0x1E, "d": true},
		map[string]interface{}{"t": "k", "c": 0x1E, "d": true, "r": true},
		map[string]interface{}{"t": "ack", "b": 1}, // flow control: not input
		map[string]interface{}{"t": "pong", "ts": 1},
		map[string]interface{}{"t": "k", "c": 0x1E, "d": false},
		map[string]interface{}{"t": "type", "s": "aé\r\n😀"},
		map[string]interface{}{"t": "m", "f": 0x9000, "x": 5000, "y": -3}, // clamped to the desktop
		map[string]interface{}{"t": "resize", "w": 1024, "h": 768, "sc": 200},
		map[string]interface{}{"t": "resize", "w": 100, "h": 100, "sc": 100}, // too small: ignored
		map[string]interface{}{"t": "resize", "w": 9000, "h": 768},           // too large: ignored
		map[string]interface{}{"t": "resize", "w": 1024, "h": 768, "sc": 50}, // scale clamped to 100..500
		map[string]interface{}{"t": "resize", "w": 1024, "h": 768, "sc": 900},
		map[string]interface{}{"t": "cad"},
		map[string]interface{}{"t": "unknown", "c": 1},
	} {
		v.write(msg)
	}
	v.writeRaw([]byte("not json"))
	v.write(map[string]interface{}{"t": "k", "c": 0x2A, "d": true})

	e.expectEvents(t,
		"mouse f=0x800 x=10 y=20",
		"key down=true repeat=false sc=0x1e",
		"key down=true repeat=true sc=0x1e",
		"key down=false repeat=false sc=0x1e",
		"unicode 0x61",
		"unicode 0xe9",
		"key down=true repeat=false sc=0x1c", // \n is Enter, \r is dropped
		"key down=false repeat=false sc=0x1c",
		"unicode 0xd83d", // outside the BMP: surrogate pair
		"unicode 0xde00",
		"mouse f=0x9000 x=799 y=0",
		"resize 1024x768 scale=200",
		"resize 1024x768 scale=100",
		"resize 1024x768 scale=500",
		"key down=true repeat=false sc=0x1d", // Ctrl+Alt+Del
		"key down=true repeat=false sc=0x38",
		"key down=true repeat=false sc=0x153",
		"key down=false repeat=false sc=0x153",
		"key down=false repeat=false sc=0x38",
		"key down=false repeat=false sc=0x1d",
		"key down=true repeat=false sc=0x2a",
	)
	e.expectNoEvent(t, 20*time.Millisecond)
}

func TestInputOnlyWhileConnected(t *testing.T) {
	t.Parallel()
	e := newFakeEngine()
	s := &Session{state: StateConnecting, viewers: map[*viewer]struct{}{}, eng: e}
	s.desktopSize(100, 100)
	key := inputMessage{T: "k", C: 0x10, D: true}
	s.handleInput(key)
	e.expectNoEvent(t, 0)
	s.setState(StateConnected, "")
	s.handleInput(key)
	e.expectEvents(t, "key down=true repeat=false sc=0x10")
	s.setState(StateClosed, "")
	s.handleInput(key)
	e.expectNoEvent(t, 0)
	s.setState(StateConnected, "") // a closed session stays closed
	s.handleInput(key)
	e.expectNoEvent(t, 0)
}

func TestCapsReachViewers(t *testing.T) {
	t.Parallel()
	m, s, _, _ := newTestSession(t, 128, 64)
	a := dialViewer(t, m, s.ID, true)
	texts, _ := a.untilBundle()
	if got := kinds(texts); !reflect.DeepEqual(got, []string{"state", "size"}) {
		t.Fatalf("no caps expected before they are known, got %v", got)
	}

	caps := func(v *testViewer) map[string]interface{} {
		t.Helper()
		var j map[string]interface{}
		_ = json.Unmarshal(v.nextKind("caps").text, &j)
		return j
	}
	s.setUnicode(false) // SRDP_EVENT_NO_UNICODE
	if got := caps(a); !reflect.DeepEqual(got, map[string]interface{}{"t": "caps", "unicode": false}) {
		t.Fatalf("caps %v", got)
	}
	s.setGraphics(false) // SRDP_EVENT_GRAPHICS "legacy"
	if got := caps(a); got["graphics"] != "legacy" || got["unicode"] != false {
		t.Fatalf("caps %v", got)
	}
	s.info("gateway banner")
	s.pointer("hidden", 0, 0, 0, 0, nil)

	// A viewer connecting later (detached window) learns everything at once.
	b := dialViewer(t, m, s.ID, true)
	texts, _ = b.untilBundle()
	if got := kinds(texts); !reflect.DeepEqual(got, []string{"state", "caps", "size", "cursor"}) {
		t.Fatalf("late viewer control messages %v", got)
	}
	if texts[1]["graphics"] != "legacy" || texts[1]["unicode"] != false || texts[3]["kind"] != "hidden" {
		t.Fatalf("late viewer state %v", texts)
	}

	s.setGraphics(true)
	for _, v := range []*testViewer{a, b} {
		if got := caps(v); got["graphics"] != "gfx" {
			t.Fatalf("caps %v", got)
		}
	}

	// Graphics known, Unicode accepted: a late viewer still gets the caps.
	m2, s2, _, _ := newTestSession(t, 64, 64)
	s2.setGraphics(true)
	texts, _ = dialViewer(t, m2, s2.ID, true).untilBundle()
	if len(texts) < 2 || texts[1]["t"] != "caps" || texts[1]["unicode"] != true || texts[1]["graphics"] != "gfx" {
		t.Fatalf("late viewer control messages %v", texts)
	}
}

func TestCursorImage(t *testing.T) {
	t.Parallel()
	m, s, _, _ := newTestSession(t, 64, 64)
	v := dialViewer(t, m, s.ID, true)
	v.nextKind("bundle")
	rgba := make([]byte, 4*4*4)
	for i := range rgba {
		rgba[i] = 0xFF
	}
	s.pointer("image", 4, 4, 1, 2, rgba)
	var j map[string]interface{}
	_ = json.Unmarshal(v.nextKind("cursor").text, &j)
	if j["kind"] != "image" || j["x"] != 1.0 || j["y"] != 2.0 || !strings.HasPrefix(fmt.Sprint(j["png"]), "iVBOR") {
		t.Fatalf("cursor %v", j)
	}
}

func TestDetachAndReattach(t *testing.T) {
	t.Parallel()
	m, s, e, _ := newTestSession(t, 192, 128)
	s.texture(0, 0, 192, 128, 4)
	tab := dialViewer(t, m, s.ID, true)
	checkFullFrame(t, s, tab.nextKind("bundle").bin)

	// Detached window: a second viewer on the same stream gets a full frame,
	// the first one gets nothing more.
	win := dialViewer(t, m, s.ID, true)
	texts, bundle := win.untilBundle()
	if got := kinds(texts); !reflect.DeepEqual(got, []string{"state", "size"}) {
		t.Fatalf("detached window control messages %v", got)
	}
	checkFullFrame(t, s, bundle)
	tab.expectQuiet(50 * time.Millisecond)

	// Updates reach both; input from both reaches the engine.
	s.fill(0, 0, 64, 64, 1, 2, 3)
	s.dirty([]int32{0, 0, 64, 64})
	for _, v := range []*testViewer{tab, win} {
		if recs := parseBundle(t, v.nextKind("bundle").bin); len(recs) != 1 || recs[0].kind != msgFill {
			t.Fatalf("update %+v", recs)
		}
	}
	tab.write(map[string]interface{}{"t": "k", "c": 1, "d": true})
	e.expectEvents(t, "key down=true repeat=false sc=0x1")
	win.write(map[string]interface{}{"t": "k", "c": 2, "d": true})
	e.expectEvents(t, "key down=true repeat=false sc=0x2")

	// The tab closes its viewer: the session goes on in the window.
	tab.conn.Close()
	waitFor(t, "viewer removal", func() bool { return s.viewerCount() == 1 })
	select {
	case <-e.stopped:
		t.Fatal("closing a viewer stopped the session")
	default:
	}
	s.fill(64, 0, 64, 64, 4, 5, 6)
	s.dirty([]int32{64, 0, 64, 64})
	if recs := parseBundle(t, win.nextKind("bundle").bin); len(recs) != 1 || recs[0].x != 64 {
		t.Fatalf("update after detach %+v", recs)
	}

	// Re-attached in a tab: full frame again, without reconnecting.
	again := dialViewer(t, m, s.ID, true)
	checkFullFrame(t, s, again.nextKind("bundle").bin)
	win.conn.Close()
	waitFor(t, "viewer removal", func() bool { return s.viewerCount() == 1 })
	again.write(map[string]interface{}{"t": "k", "c": 3, "d": true})
	e.expectEvents(t, "key down=true repeat=false sc=0x3")
}

func TestSessionClose(t *testing.T) {
	t.Parallel()
	m, s, e, rec := newTestSession(t, 64, 64)
	a := dialViewer(t, m, s.ID, true)
	b := dialViewer(t, m, s.ID, true)
	a.nextKind("bundle")
	b.nextKind("bundle")
	u, _ := m.URL(s.ID)

	s.info("logon")
	m.Stop(s.ID)
	<-e.stopped
	for _, v := range []*testViewer{a, b} {
		var j map[string]interface{}
		_ = json.Unmarshal(v.nextKind("state").text, &j)
		if j["s"] != StateClosed {
			t.Fatalf("state %v, want closed", j)
		}
	}
	waitFor(t, "closed state event", func() bool {
		ev := rec.list()
		return len(ev) > 0 && ev[len(ev)-1].State == StateClosed && ev[len(ev)-1].ID == s.ID
	})

	// Input after the end is dropped; the stream can no longer be opened.
	a.write(map[string]interface{}{"t": "k", "c": 1, "d": true})
	e.expectNoEvent(t, 50*time.Millisecond)
	if _, err := m.URL(s.ID); err == nil {
		t.Fatal("URL of a stopped session")
	}
	if conn, resp, err := dialURL(u); err == nil {
		conn.Close()
		t.Fatal("viewer accepted on a stopped session")
	} else if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("got %v %v, want 403", resp, err)
	}
	// The viewers close their connection on the closed state: the session
	// keeps no viewer.
	a.conn.Close()
	b.conn.Close()
	waitFor(t, "viewers removal", func() bool { return s.viewerCount() == 0 })

	// StopAll stops every session; the shared server keeps serving others.
	s2, e2 := addTestSession(t, m)
	s3, e3 := addTestSession(t, m)
	m.StopAll()
	<-e2.stopped
	<-e3.stopped
	for _, id := range []string{s2.ID, s3.ID} {
		if _, err := m.URL(id); err == nil {
			t.Fatalf("session %s still registered", id)
		}
	}
	s4, _ := addTestSession(t, m)
	s4.desktopSize(64, 64)
	dialViewer(t, m, s4.ID, true).nextKind("bundle")
}

// The trace is written only while enabled and never contains typed text.
// Not parallel: the trace file is global.
func TestTrace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rdp-trace.log")
	e := newFakeEngine()
	s := &Session{state: StateConnected, viewers: map[*viewer]struct{}{}, eng: e}
	s.desktopSize(100, 100)
	activity := func() {
		s.handleInput(inputMessage{T: "type", S: "Secret-Pa55"})
		s.handleInput(inputMessage{T: "k", C: 0x1E, D: true})
		s.handleInput(inputMessage{T: "m", F: 0x800, X: 12, Y: 34})
		s.setGraphics(true)
		// Next stats line now: the mouse is counted there, not traced per event.
		s.mu.Lock()
		s.statStart = time.Now().Add(-4 * time.Second)
		s.mu.Unlock()
		s.dirty([]int32{0, 0, 10, 10})
		for len(e.events) > 0 {
			<-e.events
		}
	}

	if err := SetTrace(""); err != nil {
		t.Fatal(err)
	}
	activity()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("trace written while disabled: %v", err)
	}

	if err := SetTrace(path); err != nil {
		t.Fatal(err)
	}
	activity()
	if err := SetTrace(""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	log := string(data)
	for _, want := range []string{"mouse/s", "graphics gfx"} {
		if !strings.Contains(log, want) {
			t.Fatalf("trace lacks %q:\n%s", want, log)
		}
	}
	for _, secret := range []string{"Secret", "Pa55", "0x53", "x=12"} {
		if strings.Contains(log, secret) {
			t.Fatalf("trace contains typed text %q:\n%s", secret, log)
		}
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("trace file mode %v %v, want 0600", info.Mode(), err)
		}
	}

	activity() // disabled again: the file no longer grows
	if after, _ := os.ReadFile(path); len(after) != len(data) {
		t.Fatal("trace written after being disabled")
	}
	if err := SetTrace(filepath.Join(dir, "missing", "trace.log")); err == nil {
		SetTrace("")
		t.Fatal("expected an error for an unwritable trace path")
	}
}
