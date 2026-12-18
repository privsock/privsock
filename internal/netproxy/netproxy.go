// Package netproxy routes the application's connections through an HTTP
// proxy when one applies: the proxy of the system (macOS / Windows settings,
// automatic configuration script included; the environment variables
// elsewhere and as a fallback), one set by hand, or none.
//
// Every connection is tunnelled with HTTP CONNECT, so any TCP protocol goes
// through (HTTPS, the RDP gateway, SSH, databases); the proxy decides which
// ports it accepts (often 443 only). The proxy itself is reached in clear
// (http://) or over TLS (https://). No proxy authentication.
//
// Connections opened by the application's own code use Dial. Programs that
// cannot (the platform SDK's HTTP client, FreeRDP, OpenSSH, the session
// windows' web engines, command-line clients) go through the local relay
// (relay.go), which applies the same routing to each connection.
package netproxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"privsock/internal/i18n"
)

// Proxy modes (store.Settings.ProxyMode; "" = ModeSystem).
const (
	ModeSystem = "system"
	ModeManual = "manual"
	ModeNone   = "none"
)

// Config is the proxy configuration of the application.
type Config struct {
	Mode   string // ModeSystem ("" too), ModeManual or ModeNone
	URL    string // ModeManual: http://host:port or https://host:port
	Bypass string // ModeManual: hosts reached directly (comma, semicolon or space separated)
}

// Route is where a connection goes.
type Route struct {
	// Proxy: the proxy to go through; nil = direct.
	Proxy *url.URL
	// Source: what decided ("manual", "system", "pac", "environment",
	// "bypass", "none", "local").
	Source string
}

// Direct tells whether the connection goes straight to its target.
func (r Route) Direct() bool { return r.Proxy == nil }

// String is the route as shown to the user: the proxy URL, or "".
func (r Route) String() string {
	if r.Proxy == nil {
		return ""
	}
	return r.Proxy.String()
}

// Sources of a route.
const (
	SourceManual      = "manual"
	SourceSystem      = "system"
	SourcePAC         = "pac"
	SourceEnvironment = "environment"
	SourceBypass      = "bypass"
	SourceNone        = "none"
	SourceLocal       = "local"
)

var current atomic.Pointer[Config]

// Configure sets the configuration used from now on (checked first). The
// routes of the system are asked again.
func Configure(c Config) error {
	n, err := Normalize(c)
	if err != nil {
		return err
	}
	current.Store(&n)
	resetSystemCache()
	return nil
}

// Current is the configuration in use.
func Current() Config {
	if c := current.Load(); c != nil {
		return *c
	}
	return Config{Mode: ModeSystem}
}

// Normalize checks a configuration and returns it in its canonical form:
// the mode spelled out, a manual URL with its scheme ("proxy:3128" →
// "http://proxy:3128").
func Normalize(c Config) (Config, error) {
	switch c.Mode {
	case "", ModeSystem:
		c.Mode = ModeSystem
	case ModeManual:
		u, err := ParseProxyURL(c.URL)
		if err != nil {
			return c, err
		}
		c.URL = u.String()
	case ModeNone:
	default:
		return c, i18n.Errorf("netproxy.invalid_mode", c.Mode)
	}
	c.Bypass = strings.TrimSpace(c.Bypass)
	return c, nil
}

// ParseProxyURL reads a proxy address: http:// or https:// (http:// when
// none is given), a host, an optional port (80 / 443 by default), nothing
// else.
func ParseProxyURL(s string) (*url.URL, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, i18n.Error("netproxy.url_required")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || strings.ContainsAny(u.Host, " \t") {
		return nil, i18n.Errorf("netproxy.invalid_url", s)
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, i18n.Errorf("netproxy.unsupported_scheme", u.Scheme)
	}
	if u.User != nil {
		return nil, i18n.Error("netproxy.no_authentication")
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, i18n.Errorf("netproxy.invalid_url", s)
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return nil, i18n.Errorf("netproxy.invalid_url", s)
		}
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}, nil
}

// proxyAddr is the host:port to dial for a proxy URL (default ports 80 / 443).
func proxyAddr(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return net.JoinHostPort(u.Hostname(), port)
}

// RouteFor is the route of a connection to host:port with the current
// configuration.
func RouteFor(host string, port int) Route {
	return RouteWith(Current(), host, port)
}

// RouteWith is the route of a connection to host:port with a configuration
// (Normalize'd or not: an invalid manual URL means direct).
func RouteWith(c Config, host string, port int) Route {
	host = routeHost(host)
	if isLoopback(host) {
		return Route{Source: SourceLocal}
	}
	switch c.Mode {
	case ModeNone:
		return Route{Source: SourceNone}
	case ModeManual:
		if bypassed(c.Bypass, host) {
			return Route{Source: SourceBypass}
		}
		u, err := ParseProxyURL(c.URL)
		if err != nil {
			return Route{Source: SourceNone}
		}
		return Route{Proxy: u, Source: SourceManual}
	}
	return systemRoute(host, port)
}

// routeHost is host as routed: without the brackets of an IPv6 address nor
// a trailing dot.
func routeHost(host string) string {
	return strings.TrimSuffix(strings.Trim(host, "[]"), ".")
}

// isLoopback: the computer itself, always reached directly.
func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ------------------------------------------------------------------ system

// systemTTL: how long the system's answer for a host is reused (an
// automatic configuration script is run once per host and minute).
const systemTTL = time.Minute

type systemEntry struct {
	at time.Time
	r  Route
}

var (
	systemMu    sync.Mutex
	systemCache = map[string]systemEntry{}
)

func resetSystemCache() {
	systemMu.Lock()
	systemCache = map[string]systemEntry{}
	systemMu.Unlock()
}

// systemRoute asks the system (cached), then the environment variables.
// lookupSystem asks the system's settings (replaced in the tests).
var lookupSystem = systemProxies

func systemRoute(host string, port int) Route {
	key := net.JoinHostPort(host, strconv.Itoa(port))
	systemMu.Lock()
	e, ok := systemCache[key]
	systemMu.Unlock()
	if ok && time.Since(e.at) < systemTTL {
		return e.r
	}
	r := Route{Source: SourceSystem}
	if list, source, err := lookupSystem(host, port); err == nil && len(list) > 0 {
		// The system decided (a proxy, or directly: an exception, a script).
		r = Route{Proxy: firstProxy(list), Source: source}
	} else if u := envProxy(host); u != nil {
		// No system setting (Linux): the environment's.
		r = Route{Proxy: u, Source: SourceEnvironment}
	}
	systemMu.Lock()
	systemCache[key] = systemEntry{at: time.Now(), r: r}
	systemMu.Unlock()
	return r
}

// ------------------------------------------------------------------ dialing

// dialTimeout bounds reaching the proxy and its answer to CONNECT when the
// context has no deadline.
const dialTimeout = 30 * time.Second

// Dial connects to addr (host:port, TCP) with the current configuration:
// directly, or through the proxy (the proxy resolves the name).
func Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	return DialWith(ctx, Current(), network, addr)
}

// DialWith is Dial with a configuration (a test of unsaved settings).
func DialWith(ctx context.Context, c Config, network, addr string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil || !strings.HasPrefix(network, "tcp") {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}
	port, _ := strconv.Atoi(portStr)
	r := RouteWith(c, host, port)
	if r.Direct() {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}
	return Through(ctx, r.Proxy, addr)
}

// Error is a failure of the proxy: unreachable, TLS, refusal of CONNECT.
type Error struct {
	Proxy  string // proxy URL
	Target string // host:port asked
	Status string // the proxy's answer to CONNECT ("403 Forbidden"), "" when it was not reached
	Err    error
}

func (e *Error) Error() string {
	switch {
	case e.Status != "":
		return i18n.Tf("netproxy.refused", e.Proxy, e.Target, e.Status)
	case errors.Is(e.Err, errTLS):
		return i18n.Tf("netproxy.tls_failed", e.Proxy, errors.Unwrap(e.Err))
	case errors.Is(e.Err, errAnswer):
		return i18n.Tf("netproxy.bad_answer", e.Proxy)
	case errors.Is(e.Err, errNoAnswer):
		return i18n.Tf("netproxy.no_answer", e.Proxy, e.Target)
	}
	return i18n.Tf("netproxy.unreachable", e.Proxy, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

// proxyRoots: the authorities of an https:// proxy's certificate (nil: the
// system's; replaced in the tests).
var proxyRoots *x509.CertPool

var (
	errTLS    = errors.New("tls")
	errAnswer = errors.New("answer")
	// The proxy was reached but did not answer CONNECT in time (some
	// proxies leave the ports they do not allow without answer).
	errNoAnswer = errors.New("no answer")
)

// tlsError is a failed TLS handshake with the proxy: errors.Is(err, errTLS),
// and errors.Unwrap gives its cause (the message shows it).
type tlsError struct{ err error }

func (e *tlsError) Error() string        { return "tls: " + e.err.Error() }
func (e *tlsError) Unwrap() error        { return e.err }
func (e *tlsError) Is(target error) bool { return target == errTLS }

// Through opens a tunnel to target (host:port) through the proxy u
// (http:// or https://) with CONNECT.
func Through(ctx context.Context, u *url.URL, target string) (net.Conn, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, dialTimeout)
		defer cancel()
	}
	fail := func(status string, err error) (net.Conn, error) {
		return nil, &Error{Proxy: u.String(), Target: target, Status: status, Err: err}
	}
	var d net.Dialer
	raw, err := d.DialContext(ctx, "tcp", proxyAddr(u))
	if err != nil {
		return fail("", err)
	}
	conn := raw
	if u.Scheme == "https" {
		tc := tls.Client(raw, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}, RootCAs: proxyRoots})
		if err := tc.HandshakeContext(ctx); err != nil {
			raw.Close()
			return fail("", &tlsError{err})
		}
		conn = tc
	}
	// The exchange follows the context (cancelled, or its deadline).
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	req := "CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\nUser-Agent: privsock\r\n\r\n"
	if _, err := io.WriteString(conn, req); err != nil {
		conn.Close()
		return fail("", err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		conn.Close()
		var ne net.Error
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			return fail("", ctx.Err())
		case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
			// The socket's deadline (the context's) may pass first.
			return fail("", errNoAnswer)
		}
		return fail("", errAnswer)
	}
	if resp.StatusCode != http.StatusOK {
		conn.Close()
		return fail(resp.Status, nil)
	}
	if !stop() {
		conn.Close()
		return fail("", ctx.Err())
	}
	_ = conn.SetDeadline(time.Time{})
	if br.Buffered() > 0 {
		return &bufferedConn{Conn: conn, r: br}, nil
	}
	return conn, nil
}

// bufferedConn is a tunnel whose first bytes were read with the proxy's answer.
type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// CloseWrite half-closes the tunnel when it can (TCP).
func (c *bufferedConn) CloseWrite() error { return closeWrite(c.Conn) }

func closeWrite(c net.Conn) error {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}
