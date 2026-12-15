//go:build darwin

package psmwindow

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit -framework Network
#include <stdlib.h>

// psmwindow_darwin.m
int psmOpen(const char* sid, const char* title, const char* url, const char* body, const char* bearer, const char* cookies, const char* proxy, int inspect);
int psmFocus(const char* sid);
void psmClose(const char* sid);
*/
import "C"

import (
	"errors"
	"net/url"
	"unsafe"
)

// Supported: session windows exist on this platform.
const Supported = true

//export psmWindowClosed
func psmWindowClosed(id *C.char) { closed(C.GoString(id)) }

// Open shows the session in its window (replacing the tab's previous one) and
// posts the request. Not from the UI thread (it waits for it).
func Open(s Session) error {
	body := url.Values{"PSMGWRequest": {s.Request}}.Encode()
	cs := []*C.char{C.CString(s.ID), C.CString(s.Title), C.CString(s.URL), C.CString(body), C.CString(s.Bearer), C.CString(cookieList(s.Cookies)), C.CString(s.Proxy)}
	defer func() {
		for _, p := range cs {
			C.free(unsafe.Pointer(p))
		}
	}()
	switch C.psmOpen(cs[0], cs[1], cs[2], cs[3], cs[4], cs[5], cs[6], C.int(inspectable)) {
	case 0:
		return nil
	case 1:
		return errors.New("invalid gateway URL")
	default:
		return errors.New("session window opened from the UI thread")
	}
}

// Focus brings the session's window to the front: false when it is closed.
func Focus(id string) bool {
	c := C.CString(id)
	defer C.free(unsafe.Pointer(c))
	return C.psmFocus(c) == 1
}

// Close closes the session's window (ends the session), without OnClosed.
func Close(id string) {
	c := C.CString(id)
	defer C.free(unsafe.Pointer(c))
	C.psmClose(c)
}
