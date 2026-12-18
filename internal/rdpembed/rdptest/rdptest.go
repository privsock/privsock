// Package rdptest is a fake embedded RDP engine for the tests of the packages
// driving an rdpembed.Manager: Install makes Manager.Start open its sessions
// with a fake engine that records the input it gets, and lets the test report
// the session's progress (stages, connected, closed, desktop, capabilities).
// Imported by tests only.
package rdptest

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"privsock/internal/rdpembed"
)

// Timeout bounds every wait of the package.
const Timeout = 5 * time.Second

// Fake is the engine factory installed by Install.
type Fake struct {
	started chan *Engine

	mu       sync.Mutex
	startErr error
	onStart  func(*Engine)
	engines  map[string]*Engine
}

// Install replaces libfreerdp with fake engines for the test (restored at its
// end). Not for parallel tests: the engine is a package setting of rdpembed.
func Install(t testing.TB) *Fake {
	t.Helper()
	f := &Fake{started: make(chan *Engine, 64), engines: map[string]*Engine{}}
	restore := rdpembed.SetEngine(f.start)
	t.Cleanup(restore)
	return f
}

// FailStart makes the next starts fail with err (nil: they succeed again).
func (f *Fake) FailStart(err error) {
	f.mu.Lock()
	f.startErr = err
	f.mu.Unlock()
}

// OnStart runs fn in Manager.Start, once the engine exists and before Start
// returns (as libfreerdp reads its arguments: an .rdp file is read then).
func (f *Fake) OnStart(fn func(*Engine)) {
	f.mu.Lock()
	f.onStart = fn
	f.mu.Unlock()
}

func (f *Fake) start(h rdpembed.Host, args []string) (rdpembed.Engine, error) {
	f.mu.Lock()
	err, onStart := f.startErr, f.onStart
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	e := &Engine{Host: h, Args: append([]string(nil), args...), events: make(chan string, 4096), stopped: make(chan struct{})}
	f.mu.Lock()
	f.engines[h.ID()] = e
	f.mu.Unlock()
	if onStart != nil {
		onStart(e)
	}
	f.started <- e
	return e, nil
}

// Next waits for the next engine started.
func (f *Fake) Next(t testing.TB) *Engine {
	t.Helper()
	select {
	case e := <-f.started:
		return e
	case <-time.After(Timeout):
		t.Fatal("no embedded RDP session started")
	}
	return nil
}

// Count is the number of engines started.
func (f *Fake) Count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.engines)
}

// Engine returns the engine of a session (nil if none started).
func (f *Fake) Engine(id string) *Engine {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.engines[id]
}

// Engine is a fake RDP engine: it records its input as text events
// ("key down=true repeat=false sc=0x1e", "unicode 0xe9", "mouse f=0x800 x=1
// y=2", "resize 1280x800 scale=100", "clip announce true", "clip respond
// ok=true …") and, when stopped, reports the end of its session (no message)
// unless KeepOnStop was called.
type Engine struct {
	Host rdpembed.Host
	Args []string // FreeRDP arguments of the session

	events   chan string
	stopped  chan struct{}
	stopOnce sync.Once

	mu         sync.Mutex
	resizeErr  error
	keepOnStop bool
}

// ResizeFails makes resizes fail with err (no display channel).
func (e *Engine) ResizeFails(err error) {
	e.mu.Lock()
	e.resizeErr = err
	e.mu.Unlock()
}

// KeepOnStop: Stop does not report the end of the session (a hung engine).
func (e *Engine) KeepOnStop() {
	e.mu.Lock()
	e.keepOnStop = true
	e.mu.Unlock()
}

func (e *Engine) Key(down, repeat bool, sc uint32) {
	e.events <- fmt.Sprintf("key down=%v repeat=%v sc=%#x", down, repeat, sc)
}
func (e *Engine) Unicode(code uint16) { e.events <- fmt.Sprintf("unicode %#x", code) }
func (e *Engine) Mouse(flags, x, y uint16) {
	e.events <- fmt.Sprintf("mouse f=%#x x=%d y=%d", flags, x, y)
}
func (e *Engine) Resize(w, h, scale int) error {
	e.events <- fmt.Sprintf("resize %dx%d scale=%d", w, h, scale)
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.resizeErr
}
func (e *Engine) ClipAnnounce(text bool) { e.events <- fmt.Sprintf("clip announce %v", text) }
func (e *Engine) ClipRespond(data []byte, ok bool) {
	e.events <- fmt.Sprintf("clip respond ok=%v %q", ok, data)
}

// Stop ends the session, like libfreerdp: the session thread ends, then
// reports the closed state (on another goroutine).
func (e *Engine) Stop() {
	e.stopOnce.Do(func() {
		close(e.stopped)
		e.mu.Lock()
		keep := e.keepOnStop
		e.mu.Unlock()
		if !keep {
			go e.Host.Closed("")
		}
	})
}

// Stopped reports whether Stop was called.
func (e *Engine) Stopped() bool {
	select {
	case <-e.stopped:
		return true
	default:
		return false
	}
}

// WaitStopped waits for Stop.
func (e *Engine) WaitStopped(t testing.TB) {
	t.Helper()
	select {
	case <-e.stopped:
	case <-time.After(Timeout):
		t.Fatal("embedded RDP engine not stopped")
	}
}

// Expect waits for exactly the given input events, in order.
func (e *Engine) Expect(t testing.TB, want ...string) {
	t.Helper()
	var got []string
	timeout := time.After(Timeout)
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

// NoEvent fails if an input event is pending.
func (e *Engine) NoEvent(t testing.TB) {
	t.Helper()
	select {
	case ev := <-e.events:
		t.Fatalf("unexpected engine event %q", ev)
	default:
	}
}

// Arg returns the value of the first argument with the given prefix
// ("/proxy:" → "http://…"), and whether there is one.
func (e *Engine) Arg(prefix string) (string, bool) {
	for _, a := range e.Args {
		if len(a) >= len(prefix) && a[:len(prefix)] == prefix {
			return a[len(prefix):], true
		}
	}
	return "", false
}
