//go:build linux && gtk3

package psmwindow

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <stdlib.h>

// psmwindow_linux.c (GTK main thread only)
int psmOpen(const char* sid, const char* title, const char* host, const char* cookies, const char* html, const char* proxy, int inspect);
int psmFocus(const char* sid);
void psmClose(const char* sid);
*/
import "C"

import (
	"errors"
	"net/url"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Supported: session windows exist on this platform.
const Supported = true

//export psmWindowClosed
func psmWindowClosed(id *C.char) { closed(C.GoString(id)) }

// Open shows the session in its window (replacing the tab's previous one):
// the portal's cookies in its store, then a page that posts the request (the
// engine cannot load a POST itself).
func Open(s Session) error {
	u, err := url.Parse(s.URL)
	if err != nil || u.Hostname() == "" {
		return errors.New("invalid gateway URL")
	}
	page, err := postPage(s)
	if err != nil {
		return err
	}
	cs := []*C.char{C.CString(s.ID), C.CString(s.Title), C.CString(u.Hostname()), C.CString(cookieList(s.Cookies)), C.CString(page), C.CString(s.Proxy)}
	defer func() {
		for _, p := range cs {
			C.free(unsafe.Pointer(p))
		}
	}()
	application.InvokeSync(func() { C.psmOpen(cs[0], cs[1], cs[2], cs[3], cs[4], cs[5], C.int(inspectable)) })
	return nil
}

// Focus brings the session's window to the front: false when it is closed.
func Focus(id string) bool {
	if application.Get() == nil {
		return false // no application, no window (tests)
	}
	c := C.CString(id)
	defer C.free(unsafe.Pointer(c))
	var found bool
	application.InvokeSync(func() { found = C.psmFocus(c) == 1 })
	return found
}

// Close closes the session's window (ends the session), without OnClosed.
func Close(id string) {
	if application.Get() == nil {
		return // no application, no window (tests)
	}
	c := C.CString(id)
	application.InvokeAsync(func() {
		C.psmClose(c)
		C.free(unsafe.Pointer(c))
	})
}
