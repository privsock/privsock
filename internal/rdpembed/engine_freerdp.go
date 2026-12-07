//go:build freerdp

package rdpembed

/*
#cgo pkg-config: freerdp-client3 freerdp3 winpr3
#cgo CFLAGS: -Wno-deprecated-declarations
#include <stdlib.h>
#include "shim.h"
*/
import "C"

import (
	"fmt"
	"runtime/cgo"
	"sync"
	"time"
	"unsafe"

	"privsock/internal/i18n"
)

var initOnce sync.Once

// Available reports whether the embedded FreeRDP engine is compiled in.
func Available() bool { return true }

type freerdpEngine struct {
	mu  sync.Mutex
	ctx unsafe.Pointer // nil once the session is over
}

func (e *freerdpEngine) with(fn func(ctx unsafe.Pointer)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ctx != nil {
		fn(e.ctx)
	}
}

func boolInt(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

func (e *freerdpEngine) key(down, repeat bool, scancode uint32) {
	e.with(func(ctx unsafe.Pointer) { C.srdp_key(ctx, boolInt(down), boolInt(repeat), C.uint32_t(scancode)) })
}

func (e *freerdpEngine) unicode(code uint16) {
	e.with(func(ctx unsafe.Pointer) {
		C.srdp_unicode(ctx, 1, C.uint16_t(code))
		C.srdp_unicode(ctx, 0, C.uint16_t(code))
	})
}

func (e *freerdpEngine) mouse(flags, x, y uint16) {
	e.with(func(ctx unsafe.Pointer) { C.srdp_mouse(ctx, C.uint16_t(flags), C.uint16_t(x), C.uint16_t(y)) })
}

func (e *freerdpEngine) resize(w, h, scale int) error {
	var rc C.int = -1
	e.with(func(ctx unsafe.Pointer) { rc = C.srdp_resize(ctx, C.uint32_t(w), C.uint32_t(h), C.uint16_t(scale)) })
	if rc != 0 {
		return i18n.Errorf("rdp.resize_refused")
	}
	return nil
}

func (e *freerdpEngine) clipAnnounce(text bool) {
	e.with(func(ctx unsafe.Pointer) { C.srdp_clip_announce(ctx, boolInt(text)) })
}

func (e *freerdpEngine) clipRespond(data []byte, ok bool) {
	e.with(func(ctx unsafe.Pointer) {
		if !ok {
			C.srdp_clip_respond(ctx, nil, 0)
			return
		}
		var p *C.uint8_t
		if len(data) > 0 {
			p = (*C.uint8_t)(unsafe.Pointer(&data[0]))
		}
		C.srdp_clip_respond(ctx, p, C.uint32_t(len(data)))
	})
}

func (e *freerdpEngine) stop() {
	e.with(func(ctx unsafe.Pointer) { C.srdp_stop(ctx) })
}

// globalInit prepares libfreerdp once.
func globalInit() {
	initOnce.Do(func() {
		configureTrustStore()
		C.srdp_global_init()
	})
}

// newContext creates a FreeRDP client context from command line arguments
// (without argv[0]); nil and the parser's status on failure.
func newContext(handle C.uintptr_t, args []string) (unsafe.Pointer, C.int) {
	globalInit()
	argv := append([]string{"privsock"}, args...)
	cargs := make([]*C.char, len(argv))
	for i, a := range argv {
		cargs[i] = C.CString(a)
	}
	defer func() {
		for _, p := range cargs {
			C.free(unsafe.Pointer(p))
		}
	}()
	var status C.int
	ctx := C.srdp_new(handle, C.int(len(cargs)), &cargs[0], &status)
	return ctx, status
}

func startEngine(s *Session, args []string) error {
	h := cgo.NewHandle(s)
	ctx, status := newContext(C.uintptr_t(h), args)
	if ctx == nil {
		h.Delete()
		return i18n.Errorf("rdp.invalid_freerdp_settings_code", int(status))
	}
	e := &freerdpEngine{ctx: ctx}
	s.mu.Lock()
	s.eng = e
	s.mu.Unlock()

	ended := make(chan struct{})
	go watchStages(s, e, ended)
	go func() {
		defer close(ended)
		code := uint32(C.srdp_run(ctx))
		e.mu.Lock()
		e.ctx = nil
		e.mu.Unlock()
		C.srdp_free(ctx)
		h.Delete()

		// A normal end has no message (the viewer shows its "session ended" text);
		// codes of a user-requested disconnection are not errors.
		msg := ""
		if code != 0 && code != 0x0002000B /* ERRCONNECT_CONNECT_CANCELLED */ {
			msg = fmt.Sprintf("%s (0x%08X)", C.GoString(C.srdp_error_string(C.uint32_t(code))), code)
		}
		s.setState(StateClosed, msg)
	}()
	return nil
}

// stagePollInterval is how often the connection progress of a connecting
// session is read.
const stagePollInterval = 100 * time.Millisecond

// watchStages reports the connection stage of a session (gateway, then the
// session negotiation) until it is connected or ended: FreeRDP has no
// callback for its connection progress, its state is read instead.
func watchStages(s *Session, e *freerdpEngine, ended <-chan struct{}) {
	tick := time.NewTicker(stagePollInterval)
	defer tick.Stop()
	for {
		select {
		case <-ended:
			return
		case <-tick.C:
		}
		stage := -1
		e.with(func(ctx unsafe.Pointer) { stage = int(C.srdp_connect_stage(ctx)) })
		switch stage {
		case 0:
			s.setStage(StageGateway)
		case 1:
			s.setStage(StageSession)
		default: // active, or over
			return
		}
	}
}

// Profile bits reported by sessionProfile (see srdp_profile).
const (
	profGFX = 1 << iota
	profH264
	profAVC444
	profNLA
	profWindowDrag
	profMenuAnims
	profFontSmoothing
	profComposition
	profUnicodeInput
)

// sessionProfile parses FreeRDP arguments and reports the effective settings.
func sessionProfile(args []string) int {
	profile := -1
	withParsedArgs(args, func(ctx unsafe.Pointer) { profile = int(C.srdp_profile(ctx)) })
	return profile
}

// sessionKeyboardLayout parses FreeRDP arguments and returns the keyboard
// layout written in the client core data sent to the server.
func sessionKeyboardLayout(args []string) uint32 {
	var layout uint32
	withParsedArgs(args, func(ctx unsafe.Pointer) { layout = uint32(C.srdp_keyboard_layout(ctx)) })
	return layout
}

// sessionCacheFlags parses FreeRDP arguments: bit 0 bitmap cache, bit 1 off-screen cache.
func sessionCacheFlags(args []string) uint32 {
	var flags uint32
	withParsedArgs(args, func(ctx unsafe.Pointer) { flags = uint32(C.srdp_cache_flags(ctx)) })
	return flags
}

// withParsedArgs creates a FreeRDP context from arguments (not connected).
func withParsedArgs(args []string, fn func(ctx unsafe.Pointer)) {
	ctx, _ := newContext(0, args)
	if ctx == nil {
		return
	}
	defer C.srdp_free(ctx)
	fn(ctx)
}

func session(h C.uintptr_t) *Session {
	return cgo.Handle(h).Value().(*Session)
}

//export goTrace
func goTrace(msg *C.char) {
	tracef("%s", C.GoString(msg))
}

//export goDirty
func goDirty(h C.uintptr_t, rects *C.int32_t, count C.int) {
	session(h).dirty(unsafe.Slice((*int32)(unsafe.Pointer(rects)), int(count)*4))
}

//export goDesktopBuffer
func goDesktopBuffer(h C.uintptr_t, w, height, stride C.int, buffer *C.uint8_t) {
	s := session(h)
	if buffer == nil {
		s.desktopBuffer(0, 0, 0, nil)
		return
	}
	// The buffer is owned by the C side; Go only reads it, under pixMu.
	s.desktopBuffer(int(w), int(height), int(stride), unsafe.Slice((*byte)(unsafe.Pointer(buffer)), int(stride)*int(height)))
}

//export goPointer
func goPointer(h C.uintptr_t, kind, w, height, hx, hy C.int, data *C.uint8_t) {
	s := session(h)
	switch kind {
	case C.SRDP_POINTER_IMAGE:
		n := int(w) * int(height) * 4
		s.pointer("image", int(w), int(height), int(hx), int(hy), unsafe.Slice((*byte)(unsafe.Pointer(data)), n))
	case C.SRDP_POINTER_HIDDEN:
		s.pointer("hidden", 0, 0, 0, 0, nil)
	default:
		s.pointer("default", 0, 0, 0, 0, nil)
	}
}

//export goEvent
func goEvent(h C.uintptr_t, kind C.int, msg *C.char) {
	s := session(h)
	text := ""
	if msg != nil {
		text = C.GoString(msg)
	}
	switch kind {
	case C.SRDP_EVENT_CONNECTED:
		s.setState(StateConnected, "")
	case C.SRDP_EVENT_NO_UNICODE:
		s.setUnicode(false)
	case C.SRDP_EVENT_GRAPHICS:
		s.setGraphics(text == "gfx")
	case C.SRDP_EVENT_DISPLAY:
		s.setDisplay(text == "on")
	default:
		s.info(text)
	}
}

//export goCertRejected
func goCertRejected(h C.uintptr_t, changed C.int, host *C.char, port C.int, fingerprint *C.char) {
	fp := ""
	if fingerprint != nil {
		fp = C.GoString(fingerprint)
	}
	session(h).certRejected(changed != 0, C.GoString(host), int(port), fp)
}

//export goClipEvent
func goClipEvent(h C.uintptr_t, kind C.int) {
	s := session(h)
	switch kind {
	case C.SRDP_CLIP_READY:
		s.clipReady()
	case C.SRDP_CLIP_REMOTE_OWNER:
		s.clipRemoteOwner()
	case C.SRDP_CLIP_DATA_REQUEST:
		s.clipDataRequest()
	}
}

//export goClipText
func goClipText(h C.uintptr_t, text *C.char) {
	session(h).clipRemoteText(C.GoString(text))
}
