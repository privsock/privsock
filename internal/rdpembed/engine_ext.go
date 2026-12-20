package rdpembed

// An engine given from outside the package, in place of libfreerdp: the fake
// engine of rdpembed/rdptest, so that the packages driving a Manager (the
// application's bindings) can test their embedded RDP paths without an RDP
// server. Production code never sets one.

// Engine is an RDP engine driving one session (see SetEngine). Its methods are
// called from the viewers' goroutines; Stop must not block, and the engine
// reports the end of its session with Host.Closed, as libfreerdp does when its
// session thread ends.
type Engine interface {
	Key(down, repeat bool, scancode uint32)
	Unicode(code uint16)
	Mouse(flags, x, y uint16)
	Resize(width, height, scale int) error
	ClipAnnounce(text bool)
	ClipRespond(data []byte, ok bool)
	Stop()
}

// Host is the session an Engine reports to.
type Host struct{ s *Session }

// ID is the session's ID (Manager.Start's).
func (h Host) ID() string { return h.s.ID }

// Stage reports the connection stage reached (StageGateway, StageSession).
func (h Host) Stage(stage string) { h.s.setStage(stage) }

// Connected reports that the remote desktop shows.
func (h Host) Connected() { h.s.setState(StateConnected, "") }

// Closed reports the end of the session; msg is the error ("" = normal end).
func (h Host) Closed(msg string) { h.s.setState(StateClosed, msg) }

// Info forwards an informative message to the viewers.
func (h Host) Info(msg string) { h.s.info(msg) }

// Desktop sets the desktop size (a black desktop of w×h pixels).
func (h Host) Desktop(w, height int) { h.s.desktopSize(w, height) }

// Paint copies a BGRA rectangle (rows of stride bytes) to the desktop.
func (h Host) Paint(x, y, w, height int, bgra []byte, stride int) {
	h.s.frame(x, y, w, height, bgra, stride)
}

// Unicode reports whether the server accepts Unicode keyboard events.
func (h Host) Unicode(ok bool) { h.s.setUnicode(ok) }

// Graphics reports whether the server opened the graphics pipeline.
func (h Host) Graphics(gfx bool) { h.s.setGraphics(gfx) }

// Display reports whether the display control channel (dynamic resolution) is open.
func (h Host) Display(ok bool) { h.s.setDisplay(ok) }

// ClipReady reports that the clipboard channel is ready (the local text is announced).
func (h Host) ClipReady() { h.s.clipReady() }

// ClipRemoteText reports text copied in the session.
func (h Host) ClipRemoteText(text string) {
	h.s.clipRemoteOwner()
	h.s.clipRemoteText(text)
}

// ClipDataRequest reports that the server pastes local content.
func (h Host) ClipDataRequest() { h.s.clipDataRequest() }

// extEngine adapts an Engine to the package's engine interface.
type extEngine struct{ e Engine }

func (x extEngine) key(down, repeat bool, scancode uint32) { x.e.Key(down, repeat, scancode) }
func (x extEngine) unicode(code uint16)                    { x.e.Unicode(code) }
func (x extEngine) mouse(flags, px, py uint16)             { x.e.Mouse(flags, px, py) }
func (x extEngine) resize(w, h, scale int) bool            { return x.e.Resize(w, h, scale) == nil }
func (x extEngine) clipAnnounce(text bool)                 { x.e.ClipAnnounce(text) }
func (x extEngine) clipRespond(data []byte, ok bool)       { x.e.ClipRespond(data, ok) }
func (x extEngine) stop()                                  { x.e.Stop() }

// SetEngine makes Manager.Start open its sessions with start (given the
// session and its FreeRDP arguments) instead of libfreerdp, and
// EngineAvailable report true, until restore is called. For tests only (see
// rdpembed/rdptest); not to be called while sessions start.
func SetEngine(start func(h Host, args []string) (Engine, error)) (restore func()) {
	avail, starter := engineAvailable, startSessionEngine
	engineAvailable = func() bool { return true }
	startSessionEngine = func(s *Session, args []string) error {
		e, err := start(Host{s}, args)
		if err != nil {
			return err
		}
		s.mu.Lock()
		s.eng = extEngine{e}
		s.mu.Unlock()
		return nil
	}
	return func() { engineAvailable, startSessionEngine = avail, starter }
}

// EngineAvailable reports whether Manager.Start can open sessions: the
// embedded engine is compiled in (Available), or an engine was set.
func EngineAvailable() bool { return engineAvailable() }
