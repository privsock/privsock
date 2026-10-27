//go:build freerdp

package rdpembed

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// startSampleServer runs FreeRDP's sample server (sfreerdp-server) with a
// throw-away self-signed certificate.
func startSampleServer(t *testing.T) int {
	bin, err := exec.LookPath("sfreerdp-server")
	if err != nil {
		t.Skip("sfreerdp-server not installed")
	}
	dir := t.TempDir()
	crt, key := filepath.Join(dir, "server.crt"), filepath.Join(dir, "server.key")
	if out, err := exec.Command("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", key, "-out", crt,
		"-days", "1", "-subj", "/CN=localhost").CombinedOutput(); err != nil {
		t.Skipf("openssl: %v %s", err, out)
	}
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	cmd := exec.Command(bin, "--cert="+crt, "--key="+key, fmt.Sprintf("--port=%d", port))
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	for i := 0; i < 50; i++ {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			c.Close()
			return port
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("sample server did not start")
	return 0
}

func TestEmbeddedSessionAgainstSampleServer(t *testing.T) {
	port := startSampleServer(t)
	states := make(chan StateEvent, 8)
	m := NewManager(func(e StateEvent) { states <- e })

	_, err := m.Start("t1", "test", []string{
		fmt.Sprintf("/v:127.0.0.1:%d", port), "/u:test", "/p:test", "/cert:ignore", "/size:800x600",
		"/cache:bitmap:on,offscreen:on", // as in production (legacy bitmap path)
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	url, err := m.URL("t1")
	if err != nil {
		t.Fatal(err)
	}

	// A wrong token must be refused.
	if _, _, err := websocket.DefaultDialer.Dial(url+"x", nil); err == nil {
		t.Fatal("viewer with a wrong token accepted")
	}

	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	deadline := time.Now().Add(20 * time.Second)
	var gotSize, gotConnected, gotFrame bool
	var w, h int
	for time.Now().Before(deadline) && !(gotSize && gotConnected && gotFrame) {
		conn.SetReadDeadline(deadline)
		kind, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read: %v (size=%v connected=%v frame=%v)", err, gotSize, gotConnected, gotFrame)
		}
		if kind == websocket.TextMessage {
			var msg map[string]interface{}
			_ = json.Unmarshal(data, &msg)
			switch msg["t"] {
			case "size":
				gotSize = true
				w, h = int(msg["w"].(float64)), int(msg["h"].(float64))
			case "state":
				if msg["s"] == StateConnected {
					gotConnected = true
				}
				if msg["s"] == StateClosed {
					t.Fatalf("session closed: %v", msg["msg"])
				}
			}
			continue
		}
		for _, r := range parseBundle(t, data) {
			if r.w > 0 && r.h > 0 {
				gotFrame = true
			}
		}
	}
	if !gotSize || !gotConnected || !gotFrame {
		t.Fatalf("size=%v connected=%v frame=%v", gotSize, gotConnected, gotFrame)
	}
	if w != 800 || h != 600 {
		t.Fatalf("unexpected desktop size %dx%d", w, h)
	}

	// Input must not crash the engine.
	_ = conn.WriteJSON(map[string]interface{}{"t": "m", "f": 0x0800, "x": 100, "y": 100})
	_ = conn.WriteJSON(map[string]interface{}{"t": "k", "c": 0x1E, "d": true})
	_ = conn.WriteJSON(map[string]interface{}{"t": "k", "c": 0x1E, "d": false})
	_ = conn.WriteJSON(map[string]interface{}{"t": "type", "s": "héllo\n"})
	time.Sleep(300 * time.Millisecond)

	m.Stop("t1")
	timeout := time.After(15 * time.Second)
	for {
		select {
		case e := <-states:
			if e.State == StateClosed {
				return
			}
		case <-timeout:
			t.Fatal("session did not close")
		}
	}
}

func TestEmbeddedSessionConnectionFailure(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close() // nothing listens there anymore
	states := make(chan StateEvent, 8)
	m := NewManager(func(e StateEvent) { states <- e })
	if _, err := m.Start("t2", "fail", []string{fmt.Sprintf("/v:127.0.0.1:%d", port), "/u:a", "/p:b", "/cert:ignore", "/timeout:3000"}, false); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-states:
		if e.State != StateClosed || e.Message == "" {
			t.Fatalf("unexpected %+v", e)
		}
		t.Logf("failure reported as: %s", e.Message)
	case <-time.After(30 * time.Second):
		t.Fatal("failure not reported")
	}
	if _, err := m.Start("t3", "bad", []string{"/nonexistent-option-xyz"}, false); err == nil {
		t.Fatal("invalid arguments must be rejected")
	}
	_ = os.Getpid()
}

func TestSessionProfile(t *testing.T) {
	base := []string{"/v:gw.example", "/u:secureaccess /i a@b /s t /a srv /m", "/p:x",
		"/gateway:g:gw.example,u:user,p:pass,access-token:token,type:http", "/sec:tls", "+fonts", "/tls:enforce:1.2"}

	// Default profile: auto-detect effects, GFX, no H.264, no NLA.
	p := sessionProfile(append(base, "/gfx:RFX,progressive", "+window-drag", "+menu-anims", "+aero"))
	want := profGFX | profFontSmoothing | profWindowDrag | profMenuAnims | profComposition
	if p != want {
		t.Fatalf("profile = %08b, want %08b", p, want)
	}
	// Light profile.
	if p := sessionProfile(append(base, "/gfx:RFX,progressive")); p != profGFX|profFontSmoothing {
		t.Fatalf("light profile = %08b", p)
	}
	// Caches of the legacy bitmap path: off by default in FreeRDP, enabled as in mstsc / RDM.
	if got := sessionCacheFlags(base); got != 0 {
		t.Fatalf("caches enabled by default: %b", got)
	}
	if got := sessionCacheFlags(append(base, "/cache:bitmap:on,offscreen:on")); got != 3 {
		t.Fatalf("cache flags = %b, want 11", got)
	}
	// Announced keyboard layout (client core data).
	if got := sessionKeyboardLayout(append(base, "/kbd:layout:0x0000040C,unicode:on")); got != 0x040C {
		t.Fatalf("keyboard layout = 0x%08X, want 0x0000040C", got)
	}
	// Unicode keyboard events are only negotiated when requested.
	if p := sessionProfile(base); p&profUnicodeInput != 0 {
		t.Fatal("unicode input enabled without /kbd:unicode:on")
	}
	if p := sessionProfile(append(base, "/kbd:layout:0x0000040C,unicode:on")); p&profUnicodeInput == 0 {
		t.Fatal("unicode input not enabled by /kbd:unicode:on")
	}
	// Redirected folders (exchange folder, shared drives) are accepted by the parser.
	if p := sessionProfile(append(base, "/kbd:layout:0x0000040C", "/drive:Transferts,"+t.TempDir(), "/drive:Mes_documents,"+t.TempDir())); p < 0 {
		t.Fatal("drive redirection rejected")
	}
	// Optional H.264.
	if p := sessionProfile(append(base, "/gfx:AVC444,AVC420,RFX,progressive")); p&(profH264|profAVC444) != profH264|profAVC444 {
		t.Fatalf("h264 profile = %08b", p)
	}
}
