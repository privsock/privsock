package app

// RDP use cases through the bindings the interface calls (Connect /
// ConnectTo, RDPDetach, RDPClose…), with fakes at the edges only: the
// embedded engine (rdpembed/rdptest instead of libfreerdp), the PAM platform
// (MFA caching password, .rdp file, vault details), the external FreeRDP
// client (a shell script) and the system opener.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"privsock/internal/i18n"
	"privsock/internal/netproxy"
	"privsock/internal/pam"
	"privsock/internal/rdpembed"
	"privsock/internal/rdpembed/rdptest"
	"privsock/internal/store"
)

const rdpTestPassword = "mfa-cache-S3cr3t"

// rdpLog records the events sent to the interface: the "connect:stage" ones
// (stageLog) and the others, as "name json".
type rdpLog struct {
	*stageLog
	mu     sync.Mutex
	events []string
}

func recordRDP(a *App) *rdpLog {
	l := &rdpLog{stageLog: &stageLog{}}
	a.onEmit = func(name string, data ...interface{}) {
		raw, _ := json.Marshal(data)
		l.mu.Lock()
		l.events = append(l.events, name+" "+string(raw))
		l.mu.Unlock()
		if name == "connect:stage" {
			l.stageLog.mu.Lock()
			l.stageLog.events = append(l.stageLog.events, data[0].(ConnectStage))
			l.stageLog.mu.Unlock()
		}
	}
	return l
}

func (l *rdpLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.events...)
}

// has reports whether an event starting with prefix was sent.
func (l *rdpLog) has(prefix string) bool {
	return slices.ContainsFunc(l.all(), func(e string) bool { return strings.HasPrefix(e, prefix) })
}

// waitEvent waits for an event starting with prefix.
func (l *rdpLog) waitEvent(t *testing.T, prefix string) {
	t.Helper()
	waitUntil(t, "event "+prefix, func() bool { return l.has(prefix) })
}

// waitStages waits for exactly the given stages (events of the engine come
// from its goroutines).
func (l *rdpLog) waitStages(t *testing.T, want ...string) {
	t.Helper()
	deadline := time.Now().Add(rdptest.Timeout)
	for !slices.Equal(l.stages(), want) {
		if time.Now().After(deadline) || len(l.stages()) > len(want) {
			t.Fatalf("stages %v, want %v (%+v)", l.stages(), want, l.stageLog.all())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// noSecret fails if the MFA caching password reached the interface.
func (l *rdpLog) noSecret(t *testing.T) {
	t.Helper()
	for _, e := range l.all() {
		if strings.Contains(e, rdpTestPassword) {
			t.Fatalf("password sent to the interface: %s", e)
		}
	}
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(rdptest.Timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// noFreeRDP makes the external client lookup fail (the machine running the
// tests may have one installed).
func noFreeRDP(t *testing.T) {
	old := findFreeRDP
	findFreeRDP = func(custom string) (string, error) {
		if custom != "" {
			return old(custom)
		}
		return "", errors.New("no FreeRDP client")
	}
	t.Cleanup(func() { findFreeRDP = old })
}

// rdpApp is a signed-in App with the interface (fakeShell), the fake
// embedded engine, the MFA caching password and a local RDP entry.
func rdpApp(t *testing.T) (*App, *rdptest.Fake, *fakeShell, string) {
	t.Helper()
	a := newTestApp(t)
	fakeLogin(t, a)
	ui := &fakeShell{viewers: map[string]func(){}}
	a.start(ui)
	f := rdptest.Install(t)
	noFreeRDP(t)
	useSecrets(t, fakeSecrets{password: rdpTestPassword})
	e, err := a.SaveEntry(store.Entry{Protocol: "rdp", Name: "Win", Address: "win1.corp.test"})
	if err != nil {
		t.Fatal(err)
	}
	return a, f, ui, e.ID
}

func rdpConnsLen(a *App) int {
	n := 0
	a.rdpConns.Range(func(any, any) bool { n++; return true })
	return n
}

// An embedded session from the click to the end: the tab gets the stream URL,
// the stages go credentials (connection only) → gateway (with the tab) →
// session (the engine's) → done (connected); detached then closed, its window
// goes with it. The password goes to the engine only.
func TestRDPEmbeddedLifecycle(t *testing.T) {
	a, f, ui, id := rdpApp(t)
	log := recordRDP(a)
	res, err := a.ConnectTo(id, "", 1440, 900, 200)
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != "rdp-embedded" || !strings.HasPrefix(res.SessionID, "rdp-") || res.Name != "Win" {
		t.Fatalf("result %+v", res)
	}
	u, err := url.Parse(res.URL)
	if err != nil || u.Scheme != "ws" || u.Path != "/rdp/"+res.SessionID || len(u.Query().Get("token")) != 48 {
		t.Fatalf("stream URL %q %v", res.URL, err)
	}
	if host, _, _ := net.SplitHostPort(u.Host); host != "127.0.0.1" {
		t.Fatalf("stream on %s", u.Host)
	}
	if got, _ := a.rdp.URL(res.SessionID); got != res.URL {
		t.Fatalf("viewer URL %q, want %q", got, res.URL)
	}
	e := f.Engine(res.SessionID)
	if e == nil {
		t.Fatal("no engine for the session")
	}
	// Embedded arguments: the tab's physical size at 200 %, the PAM strings.
	for _, want := range []string{"/v:acme.rdp.example.test", "/p:" + rdpTestPassword, "/size:1440x900", "/scale-desktop:200", "/scale-device:180"} {
		if !slices.Contains(e.Args, want) {
			t.Errorf("argument %q missing from %q", want, e.Args)
		}
	}
	if user, _ := e.Arg("/u:"); user != "secureaccess /i alice@corp.test /s acme /a win1.corp.test /m" {
		t.Errorf("connection string %q", user)
	}
	if _, ok := e.Arg("/proxy:"); ok {
		t.Error("proxy without a network proxy")
	}
	if _, ok := e.Arg("/t:"); ok {
		t.Error("window title for an embedded session")
	}

	log.want(t, "credentials", "gateway")
	ev := log.stageLog.all()
	if ev[0].TabID != "" || ev[0].ConnectionID != id || ev[1].TabID != res.SessionID || ev[1].ConnectionID != id {
		t.Fatalf("stage events %+v", ev)
	}
	e.Host.Stage(rdpembed.StageGateway) // already reported
	e.Host.Stage(rdpembed.StageSession)
	log.waitStages(t, "credentials", "gateway", "session")
	e.Host.Connected()
	log.waitStages(t, "credentials", "gateway", "session", "done")
	for _, s := range log.stageLog.all()[2:] {
		if s.TabID != res.SessionID || s.ConnectionID != id {
			t.Fatalf("engine stage %+v", s)
		}
	}
	log.waitEvent(t, `rdp:state [{"id":"`+res.SessionID+`","state":"connected"`)

	// Detached into a window, then closed: the window closes, the tab is told.
	if err := a.RDPDetach(res.SessionID, "Win", 1280, 800); err != nil {
		t.Fatal(err)
	}
	if info, err := a.ViewerInfo(res.SessionID); err != nil || info.URL != res.URL || info.Kind != detachRDP {
		t.Fatalf("viewer info %+v %v", info, err)
	}
	a.RDPClose(res.SessionID)
	e.WaitStopped(t)
	ui.mu.Lock()
	open := len(ui.viewers)
	attached := slices.Contains(ui.events, `rdp:attached ["`+res.SessionID+`"]`)
	ui.mu.Unlock()
	if open != 0 || !attached {
		t.Fatalf("detached window left open (%d) or tab not told (%v)", open, attached)
	}
	log.waitEvent(t, `rdp:state [{"id":"`+res.SessionID+`","state":"closed"`)
	if _, err := a.rdp.URL(res.SessionID); err == nil {
		t.Fatal("closed session still has a stream")
	}
	if n := rdpConnsLen(a); n != 0 {
		t.Fatalf("%d sessions still mapped to their connection", n)
	}
	// Closing after the end is harmless.
	a.RDPClose(res.SessionID)
	log.noSecret(t)
	if _, ok := a.store.LastUsed(id); !ok {
		t.Fatal("the opened connection is not a recent one")
	}
}

// A session that ends before connecting fails at the stage reached, with the
// engine's message, and forgets its connection.
func TestRDPEmbeddedFailsWhileConnecting(t *testing.T) {
	a, f, _, id := rdpApp(t)
	for _, c := range []struct {
		name   string
		stage  string
		stages []string
	}{
		{"gateway", "", []string{"credentials", "gateway", "gateway!"}},
		{"session", rdpembed.StageSession, []string{"credentials", "gateway", "session", "session!"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			log := recordRDP(a)
			res, err := a.ConnectTo(id, "", 1280, 800, 100)
			if err != nil {
				t.Fatal(err)
			}
			e := f.Engine(res.SessionID)
			if c.stage != "" {
				e.Host.Stage(c.stage)
			}
			e.Host.Closed("ERRCONNECT_CONNECT_TRANSPORT_FAILED (0x0002000D)")
			log.waitStages(t, c.stages...)
			last := log.stageLog.all()[len(c.stages)-1]
			if last.TabID != res.SessionID || last.ConnectionID != id || !strings.Contains(last.Error, "0x0002000D") {
				t.Fatalf("failure %+v", last)
			}
			if n := rdpConnsLen(a); n != 0 {
				t.Fatalf("%d sessions still mapped to their connection", n)
			}
			// Logical resolution at 100 %: no scale arguments.
			if slices.ContainsFunc(e.Args, func(s string) bool { return strings.HasPrefix(s, "/scale") }) {
				t.Fatalf("scale arguments at 100 %%: %q", e.Args)
			}
			a.RDPClose(res.SessionID) // the tab closes
		})
	}
}

// The engine refusing to start: the failure is at the gateway stage, of the
// tab; nothing is left registered and the connection is not a recent one.
func TestRDPEmbeddedStartRefused(t *testing.T) {
	a, f, _, id := rdpApp(t)
	log := recordRDP(a)
	f.FailStart(errors.New("invalid FreeRDP settings"))
	_, err := a.ConnectTo(id, "", 1280, 800, 100)
	wantErr(t, err, "invalid FreeRDP settings")
	log.want(t, "credentials", "gateway", "gateway!")
	if ev := log.stageLog.all()[2]; ev.TabID == "" || ev.ConnectionID != id {
		t.Fatalf("failure %+v", ev)
	}
	if n := rdpConnsLen(a); n != 0 {
		t.Fatalf("%d sessions still mapped to their connection", n)
	}
	if _, ok := a.store.LastUsed(id); ok {
		t.Fatal("a failed connection became a recent one")
	}
	// The MFA caching password refused: credentials stage, no engine.
	useSecrets(t, fakeSecrets{err: errors.New("platform down")})
	f.FailStart(nil)
	log = recordRDP(a)
	_, err = a.ConnectTo(id, "", 1280, 800, 100)
	wantErr(t, err, "platform down")
	log.want(t, "credentials", "credentials!")
}

// Through a proxy refusing the gateway, the failure says what the proxy
// answered (the relay's reason), not FreeRDP's generic proxy error.
func TestRDPEmbeddedProxyRefused(t *testing.T) {
	a, f, _, id := rdpApp(t)
	withProxy(t, netproxy.Config{Mode: netproxy.ModeManual, URL: refusingProxy(t)})
	log := recordRDP(a)
	res, err := a.ConnectTo(id, "", 1280, 800, 100)
	if err != nil {
		t.Fatal(err)
	}
	e := f.Engine(res.SessionID)
	proxy, ok := e.Arg("/proxy:")
	if !ok || !strings.HasPrefix(proxy, "http://127.0.0.1:") {
		t.Fatalf("proxy argument %q in %q", proxy, e.Args)
	}
	gateway, _ := e.Arg("/v:")
	// What FreeRDP does: CONNECT to the gateway through the relay, refused.
	c, err := net.Dial("tcp", strings.TrimPrefix(proxy, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(c, "CONNECT %s:443 HTTP/1.1\r\nHost: %s:443\r\n\r\n", gateway, gateway)
	resp, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: http.MethodConnect})
	c.Close()
	if err != nil || resp.StatusCode == http.StatusOK {
		t.Fatalf("relay answer %v %v", resp, err)
	}
	e.Host.Closed("HTTP proxy error (0x00020012)")
	log.waitStages(t, "credentials", "gateway", "gateway!")
	msg := log.stageLog.all()[2].Error
	if !strings.Contains(msg, "403") || !strings.Contains(msg, gateway+":443") {
		t.Fatalf("failure %q, want the proxy's refusal", msg)
	}
	log.waitEvent(t, `rdp:state [{"id":"`+res.SessionID+`","state":"closed"`)
	if !slices.ContainsFunc(log.all(), func(s string) bool { return strings.HasPrefix(s, "rdp:state") && strings.Contains(s, "403") }) {
		t.Fatalf("the session's closed state does not carry the proxy's reason: %v", log.all())
	}
	if _, ok := a.rdpVia.Load(res.SessionID); ok {
		t.Fatal("session still followed through the relay")
	}
	a.RDPClose(res.SessionID)
}

// ---------------------------------------------------------------- viewer protocol

type appViewer struct {
	conn    *websocket.Conn
	msgs    chan []byte  // control messages
	bundles atomic.Int64 // bundles received (acknowledged at once)
	wmu     sync.Mutex   // one writer at a time (acknowledgements, input)
}

// send writes a text message (JSON).
func (v *appViewer) send(t *testing.T, raw string) {
	t.Helper()
	v.wmu.Lock()
	defer v.wmu.Unlock()
	if err := v.conn.WriteMessage(websocket.TextMessage, []byte(raw)); err != nil {
		t.Fatal(err)
	}
}

func dialAppViewer(t *testing.T, u string) *appViewer {
	t.Helper()
	conn, _, err := (&websocket.Dialer{HandshakeTimeout: rdptest.Timeout}).Dial(u, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	v := &appViewer{conn: conn, msgs: make(chan []byte, 256)}
	go func() {
		defer close(v.msgs)
		var drawn int
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if kind == websocket.BinaryMessage {
				drawn += len(data)
				v.wmu.Lock()
				_ = conn.WriteJSON(map[string]interface{}{"t": "ack", "b": drawn})
				v.wmu.Unlock()
				v.bundles.Add(1)
				continue
			}
			v.msgs <- data
		}
	}()
	return v
}

// next returns the next control message of the given type, decoded.
func (v *appViewer) next(t *testing.T, kind string) map[string]interface{} {
	t.Helper()
	timeout := time.After(rdptest.Timeout)
	for {
		select {
		case m, ok := <-v.msgs:
			if !ok {
				t.Fatalf("stream closed waiting for %q", kind)
			}
			var msg map[string]interface{}
			_ = json.Unmarshal(m, &msg)
			if msg["t"] == kind {
				return msg
			}
		case <-timeout:
			t.Fatalf("no %q message", kind)
		}
	}
}

// The tab's viewer on the URL Connect returned: it gets the state, the
// capabilities (no graphics pipeline: the automatic resolution goes to
// logical points), the desktop; its input reaches the engine in order. A
// wrong token is refused.
func TestRDPEmbeddedViewer(t *testing.T) {
	a, f, _, id := rdpApp(t)
	res, err := a.ConnectTo(id, "", 1280, 800, 200)
	if err != nil {
		t.Fatal(err)
	}
	e := f.Engine(res.SessionID)
	t.Cleanup(func() { a.RDPClose(res.SessionID) })

	u, _ := url.Parse(res.URL)
	q := u.Query()
	q.Set("token", strings.Repeat("0", 48))
	u.RawQuery = q.Encode()
	if conn, resp, err := websocket.DefaultDialer.Dial(u.String(), nil); err == nil {
		conn.Close()
		t.Fatal("wrong token accepted")
	} else if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong token: %v %v, want 403", resp, err)
	}

	v := dialAppViewer(t, res.URL)
	if st := v.next(t, "state"); st["s"] != rdpembed.StateConnecting {
		t.Fatalf("first state %v", st)
	}
	e.Host.Connected()
	e.Host.Desktop(256, 128)
	e.Host.Graphics(false)
	e.Host.Display(true)
	if st := v.next(t, "state"); st["s"] != rdpembed.StateConnected {
		t.Fatalf("state %v", st)
	}
	if sz := v.next(t, "size"); sz["w"] != 256.0 || sz["h"] != 128.0 || sz["hd"] != true {
		t.Fatalf("size %v (HiDPI session)", sz)
	}
	waitUntil(t, "first frame", func() bool { return v.bundles.Load() > 0 })
	caps := v.next(t, "caps")
	for caps["display"] == nil {
		caps = v.next(t, "caps")
	}
	if caps["graphics"] != "legacy" || caps["display"] != true || caps["unicode"] != true {
		t.Fatalf("caps %v", caps)
	}
	// The viewer switches to logical points, then types and clicks.
	for _, m := range []string{
		`{"t":"resize","w":640,"h":400,"sc":100}`,
		`{"t":"k","c":30,"d":true}`,
		`{"t":"k","c":30,"d":false}`,
		`not json`,
		`{"t":"m","f":4096,"x":300,"y":900}`,
		`{"t":"cad"}`,
	} {
		v.send(t, m)
	}
	e.Expect(t,
		"resize 640x400 scale=100",
		"key down=true repeat=false sc=0x1e",
		"key down=false repeat=false sc=0x1e",
		"mouse f=0x1000 x=255 y=127", // clamped to the desktop
		"key down=true repeat=false sc=0x1d", "key down=true repeat=false sc=0x38", "key down=true repeat=false sc=0x153",
		"key down=false repeat=false sc=0x153", "key down=false repeat=false sc=0x38", "key down=false repeat=false sc=0x1d",
	)
	// A detached window is a second viewer of the same stream.
	if err := a.RDPDetach(res.SessionID, "Win", 800, 600); err != nil {
		t.Fatal(err)
	}
	info, _ := a.ViewerInfo(res.SessionID)
	w2 := dialAppViewer(t, info.URL)
	if st := w2.next(t, "state"); st["s"] != rdpembed.StateConnected {
		t.Fatalf("detached window state %v", st)
	}
	waitUntil(t, "first frame of the window", func() bool { return w2.bundles.Load() > 0 })
	a.RDPClose(res.SessionID)
	if st := v.next(t, "state"); st["s"] != rdpembed.StateClosed {
		t.Fatalf("state after close %v", st)
	}
}

// ---------------------------------------------------------------- .rdp file mode

// fakeRDPFiles generates .rdp files like the platform: a private folder with
// one file.
type fakeRDPFiles struct {
	mu   sync.Mutex
	reqs []pam.RDPFileRequest
	dirs []string
	err  error
}

func (f *fakeRDPFiles) RDPFile(req pam.RDPFileRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return "", f.err
	}
	dir, err := os.MkdirTemp("", "pam-rdp-*")
	if err != nil {
		return "", err
	}
	f.dirs = append(f.dirs, dir)
	path := filepath.Join(dir, "target.rdp")
	return path, os.WriteFile(path, []byte("full address:s:"+req.Address+"\r\n"), 0o600)
}

func useRDPFiles(t *testing.T, f *fakeRDPFiles) {
	old := rdpFiles
	rdpFiles = func(*pam.Client) rdpFileSource { return f }
	t.Cleanup(func() { rdpFiles = old })
}

func setRDP(t *testing.T, a *App, edit func(s *store.Settings)) {
	t.Helper()
	s := a.GetSettings()
	edit(&s)
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
}

func gone(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist)
}

// "RDP file generated by the PAM" with the external client: the client gets
// the file, which is removed with its folder when the client exits; no
// MFA caching password is asked.
func TestRDPFileExternalClient(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script as the FreeRDP client")
	}
	a, _, _, id := rdpApp(t)
	useSecrets(t, fakeSecrets{err: errors.New("the password must not be asked")})
	files := &fakeRDPFiles{}
	useRDPFiles(t, files)
	dir := t.TempDir()
	out := filepath.Join(dir, "seen.txt")
	client := filepath.Join(dir, "sdl-freerdp")
	script := "#!/bin/sh\ncat \"$1\" > " + out + ".tmp && mv " + out + ".tmp " + out + "\n"
	if err := os.WriteFile(client, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	setRDP(t, a, func(s *store.Settings) {
		s.RDPMode, s.RDPClient, s.FreeRDPPath, s.RDPElevated = "rdpfile", "external", client, true
	})
	log := recordRDP(a)
	res, err := a.ConnectTo(id, "", 1280, 800, 100)
	if err != nil || res.Action != "rdp" || res.SessionID == "" {
		t.Fatalf("connect %+v %v", res, err)
	}
	log.want(t, "credentials", "gateway", "done")
	log.waitEvent(t, "rdp:exit")
	if b, err := os.ReadFile(out); err != nil || string(b) != "full address:s:win1.corp.test\r\n" {
		t.Fatalf("client read %q %v", b, err)
	}
	if len(files.dirs) != 1 || !gone(files.dirs[0]) {
		t.Fatalf("folder of the .rdp file not removed when the client exited: %v", files.dirs)
	}
	if r := files.reqs[0]; r.Address != "win1.corp.test" || !r.Elevated || r.VaultedAccountID != "" {
		t.Fatalf("request %+v", r)
	}
}

// Without FreeRDP the .rdp file goes to the system's RDP client: done once
// handed over (no session to follow).
func TestRDPFileSystemClient(t *testing.T) {
	a, _, _, id := rdpApp(t)
	files := &fakeRDPFiles{}
	useRDPFiles(t, files)
	var opened []string
	old := openWithSystem
	openWithSystem = func(path string) error {
		if gone(path) {
			return fmt.Errorf("%s handed over after its removal", path)
		}
		opened = append(opened, path)
		return nil
	}
	t.Cleanup(func() { openWithSystem = old })
	setRDP(t, a, func(s *store.Settings) { s.RDPMode = "rdpfile" })
	log := recordRDP(a)
	res, err := a.ConnectTo(id, "", 0, 0, 100)
	if err != nil || res.Action != "rdp" || res.SessionID != "" {
		t.Fatalf("connect %+v %v", res, err)
	}
	log.want(t, "credentials", "gateway", "done")
	if len(opened) != 1 || filepath.Dir(opened[0]) != files.dirs[0] {
		t.Fatalf("opened %v, files %v", opened, files.dirs)
	}
	// Removed at the latest when the application quits.
	a.shutdown()
	if !gone(files.dirs[0]) {
		t.Fatal(".rdp file left behind at shutdown")
	}

	// The platform refusing the file: failure at the credentials stage.
	a2, _, _, id2 := rdpApp(t)
	useRDPFiles(t, &fakeRDPFiles{err: errors.New("vault down")})
	setRDP(t, a2, func(s *store.Settings) { s.RDPMode = "rdpfile" })
	log = recordRDP(a2)
	_, err = a2.ConnectTo(id2, "", 0, 0, 100)
	wantErr(t, err, "vault down")
	wantErr(t, err, strings.TrimSpace(strings.SplitN(i18n.T("app.unable_to_generate_pam"), "%", 2)[0]))
	log.want(t, "credentials", "credentials!")
}

// The .rdp file in the embedded engine: read while the session starts, then
// removed with its folder.
func TestRDPFileEmbedded(t *testing.T) {
	a, f, _, id := rdpApp(t)
	files := &fakeRDPFiles{}
	useRDPFiles(t, files)
	setRDP(t, a, func(s *store.Settings) { s.RDPMode = "rdpfile" })
	var read string
	f.OnStart(func(e *rdptest.Engine) {
		b, _ := os.ReadFile(e.Args[0])
		read = string(b)
	})
	res, err := a.ConnectTo(id, "", 1280, 800, 100)
	if err != nil || res.Action != "rdp-embedded" {
		t.Fatalf("connect %+v %v", res, err)
	}
	t.Cleanup(func() { a.RDPClose(res.SessionID) })
	if read != "full address:s:win1.corp.test\r\n" {
		t.Fatalf("engine read %q", read)
	}
	if !gone(files.dirs[0]) {
		t.Fatal(".rdp file kept after the engine read it")
	}
	e := f.Engine(res.SessionID)
	if _, ok := e.Arg("/p:"); ok {
		t.Fatalf("password argument with an .rdp file: %q", e.Args)
	}
}

// ---------------------------------------------------------------- domain accounts

// A domain account on the machine chosen: the machine replaces the address
// (/a), the vaulted account stays (/v); refused machines never reach the
// engine.
func TestRDPConnectToMachine(t *testing.T) {
	a, f, _, _ := rdpApp(t)
	setAssets(a, "acme",
		pam.Asset{ID: "31_6", Name: "CORP.LOCAL", Protocol: "rdp", Address: "CORP.LOCAL", TargetUser: "adm-alice", Domain: "CORP",
			AccessMethod: "vaulted", PlatformID: "WinDomain"},
		pam.Asset{ID: "31_7", Name: "restricted", Protocol: "rdp", Address: "CORP.LOCAL", TargetUser: "adm-bob", Domain: "CORP",
			AccessMethod: "vaulted", PlatformID: "WinDomain"},
		pam.Asset{ID: "40_1", Name: "linux", Protocol: "ssh", Address: "lx.corp.local", TargetUser: "root", AccessMethod: "vaulted", PlatformID: "Unix"},
		pam.Asset{ID: "zsp-1", Name: "zsp", Protocol: "rdp", Address: "srv.corp.local", AccessMethod: "zsp"},
	)
	old := accountDetails
	accountDetails = func(_ *pam.Client, accountID string) (pam.AccountDetails, error) {
		return pam.AccountDetails{LogonDomain: "CORP", RemoteMachines: []string{"srv01.corp.local", "srv02.corp.local"},
			RemoteMachinesOnly: accountID == "31_7"}, nil
	}
	t.Cleanup(func() { accountDetails = old })

	log := recordRDP(a)
	res, err := a.ConnectTo(pamConnectionID("acme", "31_6"), " app07.corp.local ", 1280, 800, 100)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.RDPClose(res.SessionID) })
	if res.Name != "app07.corp.local (CORP.LOCAL)" {
		t.Fatalf("name %q", res.Name)
	}
	user, _ := f.Engine(res.SessionID).Arg("/u:")
	if user != "secureaccess /i alice@corp.test /s acme /a app07.corp.local /u adm-alice /d CORP /v 31_6 /m" {
		t.Fatalf("connection string %q", user)
	}
	if ev := log.stageLog.all(); ev[0].ConnectionID != pamConnectionID("acme", "31_6") {
		t.Fatalf("stages of %+v", ev)
	}

	// The .rdp file is asked for the machine too.
	files := &fakeRDPFiles{}
	useRDPFiles(t, files)
	setRDP(t, a, func(s *store.Settings) { s.RDPMode = "rdpfile" })
	res2, err := a.ConnectTo(pamConnectionID("acme", "31_7"), "SRV02.corp.local", 1280, 800, 100)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.RDPClose(res2.SessionID) })
	if r := files.reqs[0]; r.Address != "SRV02.corp.local" || r.VaultedAccountID != "31_7" || r.TargetUser != "adm-bob" {
		t.Fatalf("rdp file request %+v", r)
	}

	for _, c := range []struct{ asset, machine, want string }{
		{"40_1", "lx2.corp.local", i18n.T("app.machine_rdp_only")},
		{"31_7", "app07.corp.local", "app07.corp.local"},
		{"31_6", "srv01 /u admin", i18n.T("pam.invalid_machine")},
		{"31_6", "-srv01", i18n.T("pam.invalid_machine")},
		{"zsp-1", "srv01.corp.local", i18n.T("app.machine_vaulted_only")},
	} {
		_, err := a.ConnectTo(pamConnectionID("acme", c.asset), c.machine, 1280, 800, 100)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s on %q: %v, want %q", c.asset, c.machine, err, c.want)
		}
		if c.asset == "31_7" && err != nil && !strings.Contains(err.Error(), "srv01.corp.local, srv02.corp.local") {
			t.Errorf("refusal does not list the allowed machines: %v", err)
		}
	}
	if len(files.reqs) != 1 {
		t.Fatalf("%d .rdp files asked, refused machines included", len(files.reqs))
	}
	if n := f.Count(); n != 2 {
		t.Fatalf("%d sessions started, refused machines included", n)
	}
}

// ---------------------------------------------------------------- external client

// The external FreeRDP client: started with the settings' arguments, the
// password only on its command line (never in the events), killed at
// shutdown.
func TestRDPExternalClientArgs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script as the FreeRDP client")
	}
	a, _, _, id := rdpApp(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "argv.txt")
	client := filepath.Join(dir, "sdl-freerdp3")
	// Records its arguments, then waits to be killed.
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + out + ".tmp && mv " + out + ".tmp " + out + "\necho \"connecting /p:$3\" >&2\nexec sleep 30\n"
	if err := os.WriteFile(client, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	share := t.TempDir()
	setRDP(t, a, func(s *store.Settings) {
		s.RDPClient, s.FreeRDPPath = "external", client
		s.RDPWidth, s.RDPHeight, s.RDPFullscreen = 1600, 900, false
		s.RDPLightProfile, s.RDPCodec, s.RDPClipboard = true, "", false
		s.RDPDrives = []store.Drive{{Name: "Docs", Path: share}}
	})
	withProxy(t, netproxy.Config{Mode: netproxy.ModeManual, URL: refusingProxy(t)})
	log := recordRDP(a)
	res, err := a.ConnectTo(id, "", 1280, 800, 200)
	if err != nil || res.Action != "rdp" {
		t.Fatalf("connect %+v %v", res, err)
	}
	var b []byte
	waitUntil(t, "client arguments", func() bool { b, err = os.ReadFile(out); return err == nil })
	args := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	relay := fmt.Sprintf("/proxy:http://127.0.0.1:%d", relayPort(t))
	for _, want := range []string{"/p:" + rdpTestPassword, "/size:1600x900", "/t:Win (PAM)", "/drive:Docs," + share, "-clipboard", relay,
		"/gfx:RFX,progressive", "/cert:deny", "/sec:tls"} {
		if !slices.Contains(args, want) {
			t.Errorf("argument %q missing from %q", want, args)
		}
	}
	for _, unwanted := range []string{"+window-drag", "/scale-desktop:200", "/size:1280x800"} {
		if slices.Contains(args, unwanted) {
			t.Errorf("argument %q in %q", unwanted, args)
		}
	}
	if s := a.ListSessions(); len(s) != 1 || s[0].ID != res.SessionID || s[0].ConnectionID != id {
		t.Fatalf("sessions %+v", s)
	}
	// Quitting kills the client; its output never shows the password.
	a.shutdown()
	log.waitEvent(t, "rdp:exit")
	log.noSecret(t)
	if len(a.ListSessions()) != 0 {
		t.Fatal("client still tracked after shutdown")
	}
}

// With the diagnostic logs on, the RDP trace gets the session's events but
// never the MFA caching password nor typed text.
func TestRDPDiagnosticsNoSecret(t *testing.T) {
	a, f, _, id := rdpApp(t)
	setRDP(t, a, func(s *store.Settings) { s.Diagnostics = true })
	res, err := a.ConnectTo(id, "", 1280, 800, 100)
	if err != nil {
		t.Fatal(err)
	}
	e := f.Engine(res.SessionID)
	e.Host.Connected()
	e.Host.Desktop(64, 64)
	e.Host.Graphics(false)
	v := dialAppViewer(t, res.URL)
	v.next(t, "state")
	const typed = "Typed-S3cret"
	v.send(t, `{"t":"type","s":"`+typed+`"}`)
	e.Expect(t, "unicode 0x54", "unicode 0x79", "unicode 0x70", "unicode 0x65", "unicode 0x64", "unicode 0x2d",
		"unicode 0x53", "unicode 0x33", "unicode 0x63", "unicode 0x72", "unicode 0x65", "unicode 0x74")
	a.RDPClose(res.SessionID)
	e.WaitStopped(t)
	b, err := os.ReadFile(filepath.Join(a.dataDir, rdpTraceName))
	if err != nil {
		t.Fatal(err)
	}
	trace := string(b)
	if !strings.Contains(trace, "graphics legacy") {
		t.Fatalf("trace without the session's events: %q", trace)
	}
	if strings.Contains(trace, rdpTestPassword) || strings.Contains(trace, typed) {
		t.Fatalf("secret in the trace: %q", trace)
	}
}
