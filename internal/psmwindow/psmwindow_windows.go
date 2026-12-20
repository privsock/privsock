//go:build windows

package psmwindow

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// Session windows of Windows: a Win32 window of the application with its own
// WebView2 (its own profile folder, separate from the application's; its
// cookies are cleared before and after each session). Everything runs on the
// UI thread (application.InvokeSync), where Wails' message loop also
// dispatches the messages of these windows.

// Supported: session windows exist on this platform.
const Supported = true

const className = "PrivsockPSMSession"

var (
	procIsIconic = windows.NewLazySystemDLL("user32.dll").NewProc("IsIconic")

	registerOnce sync.Once
	registerErr  error

	// UI thread only.
	byHWND = map[w32.HWND]*sessionWindow{}
	byID   = map[string]*sessionWindow{}
)

type sessionWindow struct {
	id       string
	hwnd     w32.HWND
	chromium *edge.Chromium
	ready    bool // WebView2 embedded
	silent   bool // closed by the application: no callback
}

func register() error {
	registerOnce.Do(func() {
		inst := w32.GetModuleHandle("")
		wc := w32.WNDCLASSEX{
			Style:     0x0002 | 0x0001, // CS_HREDRAW | CS_VREDRAW
			WndProc:   syscall.NewCallback(wndProc),
			Instance:  inst,
			Icon:      w32.LoadIconWithResourceID(inst, 3), // the application's icon (Wails' resource)
			Cursor:    w32.LoadCursorWithResourceID(0, w32.IDC_ARROW),
			ClassName: w32.MustStringToUTF16Ptr(className),
		}
		wc.Size = uint32(unsafe.Sizeof(wc))
		wc.IconSm = wc.Icon
		if w32.RegisterClassEx(&wc) == 0 {
			registerErr = errors.New("cannot register the session window class")
		}
	})
	return registerErr
}

func wndProc(hwnd w32.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	w := byHWND[hwnd]
	switch msg {
	case w32.WM_SIZE:
		if w != nil && w.ready {
			w.chromium.Resize()
		}
	case w32.WM_MOVE:
		if w != nil && w.ready {
			_ = w.chromium.NotifyParentWindowPositionChanged()
		}
	case w32.WM_SETFOCUS:
		if w != nil && w.ready {
			w.chromium.Focus()
		}
		return 0
	case w32.WM_CLOSE:
		w32.DestroyWindow(hwnd)
		return 0
	case w32.WM_DESTROY:
		if w != nil {
			delete(byHWND, hwnd)
			if byID[w.id] == w {
				delete(byID, w.id)
			}
			if w.ready {
				clearCookies(w.chromium)
				w.chromium.ShuttingDown()
			}
			if !w.silent {
				closed(w.id)
			}
		}
		return 0
	}
	return w32.DefWindowProc(hwnd, msg, wParam, lParam)
}

// profileDir is the WebView2 profile of the session windows.
func profileDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "privsock", "psm-webview")
}

func clearCookies(c *edge.Chromium) {
	if m, err := c.GetCookieManager(); err == nil {
		_ = m.DeleteAllCookies()
		m.Release()
	}
}

// Open shows the session in its window (replacing the tab's previous one):
// the portal's cookies in its profile, then a page that posts the request.
func Open(s Session) error {
	u, err := url.Parse(s.URL)
	if err != nil || u.Hostname() == "" {
		return errors.New("invalid gateway URL")
	}
	page, err := postPage(s)
	if err != nil {
		return err
	}
	application.InvokeSync(func() { err = open(s, u.Hostname(), page) })
	return err
}

func open(s Session, host, page string) error {
	if err := register(); err != nil {
		return err
	}
	closeNow(s.ID) // a new connection in the same tab
	hwnd := w32.CreateWindowEx(0, w32.MustStringToUTF16Ptr(className), w32.MustStringToUTF16Ptr(s.Title),
		w32.WS_OVERLAPPEDWINDOW, w32.CW_USEDEFAULT, w32.CW_USEDEFAULT, 1280, 800, 0, 0, w32.GetModuleHandle(""), nil)
	if hwnd == 0 {
		return errors.New("cannot create the session window")
	}
	if dpi := int(w32.GetDpiForWindow(hwnd)); dpi > 96 {
		w32.SetWindowPos(hwnd, 0, 0, 0, 1280*dpi/96, 800*dpi/96, w32.SWP_NOMOVE|w32.SWP_NOZORDER)
	}
	w := &sessionWindow{id: s.ID, hwnd: hwnd, chromium: edge.NewChromium()}
	w.chromium.DataPath = profileDir()
	if s.Proxy != "" {
		// Every connection of the window through the relay, which routes it
		// like the application's (the same address for the application's
		// lifetime: the windows of this profile share their browser process,
		// which needs the same arguments).
		w.chromium.AdditionalBrowserArgs = []string{"--proxy-server=http://" + s.Proxy}
	}
	byHWND[hwnd], byID[s.ID] = w, w
	w32.ShowWindow(hwnd, w32.SW_SHOW)
	w.chromium.Embed(uintptr(hwnd))
	w.ready = true
	w.chromium.Resize()
	if settings, err := w.chromium.GetSettings(); err == nil {
		// No messages from the page to the host, no host objects, devtools
		// in devtools builds only.
		_ = settings.PutIsWebMessageEnabled(false)
		_ = settings.PutAreHostObjectsAllowed(false)
		_ = settings.PutAreDevToolsEnabled(inspectable == 1)
		_ = settings.PutIsStatusBarEnabled(false)
		settings.Release()
	}
	m, err := w.chromium.GetCookieManager()
	if err != nil {
		w32.DestroyWindow(hwnd)
		return err
	}
	_ = m.DeleteAllCookies()
	for _, c := range s.Cookies {
		ck, err := m.CreateCookie(c.Name, c.Value, host, "/")
		if err != nil {
			continue
		}
		_ = ck.PutIsSecure(true)
		_ = ck.PutIsHttpOnly(true)
		_ = ck.PutSameSite(0) // COREWEBVIEW2_COOKIE_SAME_SITE_KIND_NONE
		_ = m.AddOrUpdateCookie(ck)
		ck.Release()
	}
	m.Release()
	w.chromium.NavigateToString(page)
	w32.SetForegroundWindow(hwnd)
	w.chromium.Focus()
	return nil
}

func closeNow(id string) {
	if w := byID[id]; w != nil {
		w.silent = true
		w32.DestroyWindow(w.hwnd)
	}
}

// Focus brings the session's window to the front: false when it is closed.
func Focus(id string) bool {
	if application.Get() == nil {
		return false // no application, no window (tests)
	}
	var found bool
	application.InvokeSync(func() {
		w := byID[id]
		if w == nil {
			return
		}
		found = true
		if r, _, _ := procIsIconic.Call(uintptr(w.hwnd)); r != 0 {
			w32.ShowWindow(w.hwnd, w32.SW_RESTORE)
		}
		w32.SetForegroundWindow(w.hwnd)
	})
	return found
}

// Close closes the session's window (ends the session), without OnClosed.
func Close(id string) {
	if application.Get() == nil {
		return // no application, no window (tests)
	}
	application.InvokeAsync(func() { closeNow(id) })
}
