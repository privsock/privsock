package app

import (
	"context"
	"log"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	sdkconfig "github.com/cyberark/idsec-sdk-golang/pkg/config"

	"privsock/internal/i18n"
	"privsock/internal/netproxy"
	"privsock/internal/rdpembed"
	"privsock/internal/store"
)

// Network proxy (Settings → Proxy, internal/netproxy): every connection of
// the application follows the proxy configuration — the platform's APIs
// through the SDK (pointed once at the local relay), RDP (FreeRDP's /proxy,
// the relay), SSH / SFTP (native dial, or OpenSSH's ProxyCommand through the
// relay), database tabs (native dial), command-line clients (a local
// forwarder, or the relay for sqlplus) and the PSM session windows (the relay).

// proxyConfig is the proxy configuration of the settings.
func proxyConfig(s store.Settings) netproxy.Config {
	return netproxy.Config{Mode: s.ProxyMode, URL: s.ProxyURL, Bypass: s.ProxyBypass}
}

// applyProxy uses the proxy configuration of the settings (an invalid one,
// edited by hand, falls back to the system's).
func applyProxy(s store.Settings) {
	if testProxy != nil {
		_ = netproxy.Configure(*testProxy)
		return
	}
	if err := netproxy.Configure(proxyConfig(s)); err != nil {
		log.Printf("proxy settings ignored: %v", err)
		_ = netproxy.Configure(netproxy.Config{Mode: netproxy.ModeSystem})
	}
}

// testProxy replaces the proxy settings in the tests (they do not follow
// the proxy of the computer running them).
var testProxy *netproxy.Config

// startNetwork prepares the routing at start (Run): the proxy variables of
// the environment are read then removed (the programs started follow the
// routing of netproxy only), and the SDK's HTTP clients go through the
// local relay, which routes each connection.
func startNetwork() {
	netproxy.ClearEnvironment()
	r, err := netproxy.LocalRelay()
	if err != nil {
		log.Printf("local proxy relay unavailable: %v", err)
		return
	}
	sdkconfig.SetProxyAddress(r.URL())
}

// relayAddr is the address of the local relay ("" when it cannot run): the
// PSM session windows always go through it, so that their engine follows
// the routing of the application (manual proxy, exceptions, none) rather
// than its own.
func relayAddr() string {
	r, err := netproxy.LocalRelay()
	if err != nil {
		return ""
	}
	return r.Addr()
}

// checkProxySettings normalizes the proxy fields of settings being saved.
func checkProxySettings(s *store.Settings) error {
	c, err := netproxy.Normalize(proxyConfig(*s))
	if err != nil {
		return err
	}
	s.ProxyMode, s.ProxyURL, s.ProxyBypass = c.Mode, c.URL, c.Bypass
	if c.Mode != netproxy.ModeManual {
		// The manual address is kept for later, normalized when valid.
		if u, err := netproxy.ParseProxyURL(s.ProxyURL); err == nil {
			s.ProxyURL = u.String()
		}
	}
	return nil
}

// ProxyCheck is the result of a proxy test.
type ProxyCheck struct {
	Target string `json:"target"` // host tested
	Proxy  string `json:"proxy"`  // proxy used ("" = direct)
	Source string `json:"source"` // what decided (netproxy.Source*)
	OK     bool   `json:"ok"`
	Error  string `json:"error"`
	Millis int    `json:"millis"`
}

// CheckProxy tests a proxy configuration (unsaved) on a host: which route it
// takes and whether a connection to its port 443 opens. target "" = the
// platform host of the first signed-in tenant, else the identity URL of the
// settings.
func (a *App) CheckProxy(mode, proxyURL, bypass, target string) (ProxyCheck, error) {
	cfg, err := netproxy.Normalize(netproxy.Config{Mode: mode, URL: proxyURL, Bypass: bypass})
	if err != nil {
		return ProxyCheck{}, err
	}
	hostPort := proxyTestTarget(target)
	if hostPort == "" {
		hostPort = a.defaultProxyTarget()
	}
	if hostPort == "" {
		return ProxyCheck{}, i18n.Error("app.proxy_target_required")
	}
	host, portNum, err := splitProxyTarget(hostPort)
	if err != nil {
		return ProxyCheck{}, err
	}
	r := netproxy.RouteWith(cfg, host, portNum)
	out := ProxyCheck{Target: net.JoinHostPort(host, strconv.Itoa(portNum)), Proxy: r.String(), Source: r.Source}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()
	c, err := netproxy.DialWith(ctx, cfg, "tcp", out.Target)
	out.Millis = int(time.Since(start).Milliseconds())
	if err != nil {
		out.Error = err.Error()
		return out, nil
	}
	c.Close()
	out.OK = true
	return out, nil
}

// proxyTestTarget is the host of a test target typed by the user (a URL or
// a host, with an optional port).
func proxyTestTarget(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			return u.Host
		}
	}
	return strings.TrimSuffix(s, "/")
}

// splitProxyTarget splits a test target into its host and port (443 when
// it has none): "host", "host:port", "[v6]", "[v6]:port" or a bare IPv6
// address. A port that is not a number from 1 to 65535 (or a service name)
// is refused.
func splitProxyTarget(s string) (string, int, error) {
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		// No port: a host name, a bracketed or a bare IPv6 address.
		return strings.TrimSuffix(strings.TrimPrefix(s, "["), "]"), 443, nil
	}
	n, err := net.LookupPort("tcp", port)
	if err != nil || n == 0 || host == "" {
		return "", 0, i18n.Errorf("app.proxy_target_invalid", s)
	}
	return host, n, nil
}

// defaultProxyTarget is the platform host of the first signed-in tenant,
// else the host of the identity URL of the settings ("" when unknown).
func (a *App) defaultProxyTarget() string {
	a.mu.Lock()
	for _, t := range a.tenants {
		if t.claims != nil && t.claims.Subdomain != "" && t.claims.PlatformDomain != "" {
			a.mu.Unlock()
			return t.claims.Subdomain + "." + t.claims.PlatformDomain
		}
	}
	a.mu.Unlock()
	if u, err := url.Parse(a.store.Settings().IdentityURL); err == nil && u.Host != "" {
		return u.Host
	}
	return ""
}

// ProxyTarget is the host CheckProxy tests by default ("" when unknown).
func (a *App) ProxyTarget() string { return a.defaultProxyTarget() }

// rdpProxied is an RDP session started through the relay: its gateway and
// when.
type rdpProxied struct {
	host string
	at   time.Time
}

// withProxyFailure replaces the message of an RDP session that failed
// through the relay by the relay's reason (the proxy refused the gateway's
// port, or was unreachable): FreeRDP only says that its proxy failed.
func (a *App) withProxyFailure(e rdpembed.StateEvent) rdpembed.StateEvent {
	switch e.State {
	case rdpembed.StateConnected:
		a.rdpVia.Delete(e.ID) // the relay's failures are those of the connection
		return e
	case rdpembed.StateClosed:
	default:
		return e
	}
	v, ok := a.rdpVia.LoadAndDelete(e.ID)
	if !ok || e.Message == "" {
		return e
	}
	p := v.(rdpProxied)
	if r, err := netproxy.LocalRelay(); err == nil {
		if f := r.RecentFailure(p.host, p.at); f != nil {
			e.Message = f.Error()
		}
	}
	return e
}
