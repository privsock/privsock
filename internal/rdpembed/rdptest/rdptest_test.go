package rdptest_test

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"privsock/internal/rdpembed"
	"privsock/internal/rdpembed/rdptest"
)

type events struct {
	mu   sync.Mutex
	list []rdpembed.StateEvent
}

func (e *events) add(ev rdpembed.StateEvent) {
	e.mu.Lock()
	e.list = append(e.list, ev)
	e.mu.Unlock()
}

func (e *events) last() rdpembed.StateEvent {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.list) == 0 {
		return rdpembed.StateEvent{}
	}
	return e.list[len(e.list)-1]
}

type clip struct {
	mu   sync.Mutex
	text string
}

func (c *clip) Text() (string, error) { c.mu.Lock(); defer c.mu.Unlock(); return c.text, nil }
func (c *clip) SetText(s string) error {
	c.mu.Lock()
	c.text = s
	c.mu.Unlock()
	return nil
}

func readUntil(t *testing.T, conn *websocket.Conn, kind string) map[string]interface{} {
	t.Helper()
	for {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("waiting for %q: %v", kind, err)
		}
		if mt != websocket.TextMessage {
			continue
		}
		var m map[string]interface{}
		_ = json.Unmarshal(data, &m)
		if m["t"] == kind {
			return m
		}
	}
}

func waitState(t *testing.T, ev *events, state string) {
	t.Helper()
	for i := 0; ev.last().State != state; i++ {
		if i > 2500 {
			t.Fatalf("state %q never reported (last %+v)", state, ev.last())
		}
		waitABit()
	}
}

// The fake engine through a real Manager: the session reports what the test
// says, the input of a viewer reaches the engine, Stop ends the session.
func TestFakeEngineThroughManager(t *testing.T) {
	f := rdptest.Install(t)
	if !rdpembed.EngineAvailable() {
		t.Fatal("engine not available once installed")
	}
	ev := &events{}
	m := rdpembed.NewManager(ev.add)
	cb := &clip{text: "local\ntext"}
	m.SetClipboard(cb)

	f.FailStart(errors.New("bad arguments"))
	if _, err := m.Start("s0", "t", nil, false); err == nil {
		t.Fatal("start error lost")
	}
	f.FailStart(nil)
	var argsSeen []string
	f.OnStart(func(e *rdptest.Engine) { argsSeen = e.Args })
	if _, err := m.Start("s1", "Win", []string{"/v:gw", "/size:640x400"}, true); err != nil {
		t.Fatal(err)
	}
	e := f.Next(t)
	if e != f.Engine("s1") || e.Host.ID() != "s1" || len(argsSeen) != 2 || f.Count() != 1 {
		t.Fatalf("engine %+v, args %q, count %d", e, argsSeen, f.Count())
	}
	if v, ok := e.Arg("/size:"); !ok || v != "640x400" {
		t.Fatalf("Arg = %q %v", v, ok)
	}
	if _, ok := e.Arg("/proxy:"); ok {
		t.Fatal("absent argument found")
	}

	e.Host.Stage(rdpembed.StageSession)
	waitState(t, ev, rdpembed.StateConnecting)
	if got := ev.last(); got.Stage != rdpembed.StageSession {
		t.Fatalf("stage event %+v", got)
	}
	u, _ := m.URL("s1")
	conn, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	e.Host.Connected()
	e.Host.Desktop(64, 64)
	e.Host.Paint(0, 0, 2, 1, []byte{1, 2, 3, 0, 4, 5, 6, 0}, 8)
	e.Host.Unicode(false)
	e.Host.Graphics(true)
	e.Host.Display(false)
	e.Host.Info("hello")
	if m := readUntil(t, conn, "info"); m["msg"] != "hello" {
		t.Fatalf("info %v", m)
	}
	_ = conn.WriteJSON(map[string]interface{}{"t": "k", "c": 30, "d": true})
	_ = conn.WriteJSON(map[string]interface{}{"t": "type", "s": "é"})
	_ = conn.WriteJSON(map[string]interface{}{"t": "m", "f": 0x800, "x": 3, "y": 4})
	e.ResizeFails(errors.New("no display channel"))
	_ = conn.WriteJSON(map[string]interface{}{"t": "resize", "w": 800, "h": 600, "sc": 100})
	e.Expect(t, "key down=true repeat=false sc=0x1e", "unicode 0xe9", "mouse f=0x800 x=3 y=4", "resize 800x600 scale=100")

	// Clipboard: the local text announced, then sent when the server pastes
	// (CRLF, NUL-terminated); text copied in the session written locally.
	e.Host.ClipReady()
	e.Expect(t, "clip announce true")
	e.Host.ClipDataRequest()
	e.Expect(t, `clip respond ok=true "l\x00o\x00c\x00a\x00l\x00\r\x00\n\x00t\x00e\x00x\x00t\x00\x00\x00"`)
	e.Host.ClipRemoteText("remote\r\ncopy\x00")
	for i := 0; ; i++ {
		if txt, _ := cb.Text(); txt == "remote\ncopy" || txt == "remote\r\ncopy" {
			break
		}
		if i > 2500 {
			t.Fatal("remote text not written locally")
		}
		waitABit()
	}
	e.NoEvent(t)

	m.Stop("s1")
	e.WaitStopped(t)
	if !e.Stopped() {
		t.Fatal("Stopped false after Stop")
	}
	waitState(t, ev, rdpembed.StateClosed)

	// A hung engine: Stop reports nothing.
	if _, err := m.Start("s2", "t", nil, false); err != nil {
		t.Fatal(err)
	}
	e2 := f.Next(t)
	e2.KeepOnStop()
	e2.Host.Connected()
	waitState(t, ev, rdpembed.StateConnected)
	m.Stop("s2")
	e2.WaitStopped(t)
	e2.Host.Closed("gone")
	waitState(t, ev, rdpembed.StateClosed)
	if got := ev.last(); got.ID != "s2" || got.Message != "gone" {
		t.Fatalf("closed event %+v", got)
	}
}

func waitABit() { time.Sleep(2 * time.Millisecond) }
