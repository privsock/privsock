// Package psmwindow shows a PSM session in a window of its own: a native
// webview, separate from the application's (no access to its runtime nor to
// its bindings, its own cookie store), whose main document is the HTML5
// gateway. A frame of the application cannot show it: the gateway needs the
// user's platform token and its own cookies, which the engines block in a
// frame of another site.
//
//	macOS    psmwindow_darwin.m: NSWindow + WKWebView (non-persistent store)
//	Linux    psmwindow_linux.c (gtk3 builds): GtkWindow + WebKitWebView (ephemeral context)
//	Windows  psmwindow_windows.go: Win32 window + WebView2 (own profile, cookies cleared)
package psmwindow

import (
	"bytes"
	"html/template"
	"strings"
	"sync"
)

// Cookie is a cookie of the gateway host put in the window's store before the
// request: host-only, Secure, HttpOnly, SameSite=None, for the session only.
type Cookie struct {
	Name, Value string
}

// Session is what the window posts to the gateway.
type Session struct {
	ID    string // the tab's ID: one window per tab
	Title string
	// URL and Request: the gateway and its one-time request (form field
	// PSMGWRequest), posted as the window's first navigation.
	URL, Request string
	// Bearer: the user's platform token, sent as Authorization with the
	// request where the engine can (macOS).
	Bearer string
	// Cookies: the portal's session cookies (made of the platform token), as
	// in a browser signed in to it; the gateway takes the request with them.
	Cookies []Cookie
	// Proxy: the local relay ("127.0.0.1:port", "" = the engine's default),
	// which routes the window's connections like the application's
	// (internal/netproxy). macOS 14 or later (earlier: the system's proxy).
	Proxy string
}

var (
	mu       sync.Mutex
	onClosed func(id string)
)

// OnClosed sets what to do when the user (or the gateway) closes a session
// window; not called for Close, nor for a window replaced by Open.
func OnClosed(f func(id string)) {
	mu.Lock()
	onClosed = f
	mu.Unlock()
}

func closed(id string) {
	mu.Lock()
	f := onClosed
	mu.Unlock()
	if f != nil {
		go f(id)
	}
}

// cookieList is the cookies as "name\tvalue" lines (for the native code;
// names and values never hold tabs nor line breaks: dropped otherwise).
func cookieList(cs []Cookie) string {
	var b strings.Builder
	for _, c := range cs {
		if c.Name == "" || strings.ContainsAny(c.Name+c.Value, "\t\r\n") {
			continue
		}
		b.WriteString(c.Name + "\t" + c.Value + "\n")
	}
	return b.String()
}

// postTemplate posts the request to the gateway as soon as it is loaded:
// the session window's first document (where the engine cannot post a
// request itself), or the page a browser opens (Browser: shown as such, with
// a button when scripts are off).
var postTemplate = template.Must(template.New("post").Parse(`<!DOCTYPE html>
<html><head><meta charset="utf-8"><meta name="referrer" content="no-referrer"><title>{{.Title}}</title></head>
{{if .Browser}}<body onload="document.forms[0].submit()" style="font-family:sans-serif;color:#555;margin:3em">
{{else}}<body onload="document.forms[0].submit()" style="background:#1d1f24">
{{end}}<form method="post" action="{{.URL}}"><input type="hidden" name="PSMGWRequest" value="{{.Request}}">{{if .Browser}}
<noscript><button type="submit">{{.Title}}</button></noscript>{{end}}</form>
</body></html>
`))

type postData struct {
	Title, URL, Request string
	Browser             bool
}

// postPage is the page that posts the session's request in its window.
func postPage(s Session) (string, error) {
	return execute(postData{Title: s.Title, URL: s.URL, Request: s.Request})
}

// BrowserPage is the page that opens a PSM session in the default browser
// (url: the gateway, request: its one-time token), from a private temporary
// file: the fallback of the builds without session windows (Supported false).
func BrowserPage(title, url, request string) (string, error) {
	return execute(postData{Title: title, URL: url, Request: request, Browser: true})
}

func execute(d postData) (string, error) {
	var b bytes.Buffer
	err := postTemplate.Execute(&b, d)
	return b.String(), err
}
