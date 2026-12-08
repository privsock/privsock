package pam

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"privsock/internal/i18n"
)

// The HTML5 gateway of a PSM connection is shown in a tab of the
// application (a sandboxed iframe). Before that, the gateway URL given by the
// vault is checked (CheckGatewayURL) and the gateway is asked, without the
// one-time token, whether it lets another site frame its pages
// (ProbeFraming): X-Frame-Options and the frame-ancestors directive of
// Content-Security-Policy.

// CheckGatewayURL accepts only an https gateway whose host is the tenant's
// platform domain or under it, or under the domain of the vault host that
// answered (its parent: acme.vault.example.cloud → vault.example.cloud).
func CheckGatewayURL(raw, platformDomain, vaultHost string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return i18n.Error("pam.psm_invalid_gateway_url")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if net.ParseIP(host) != nil {
		return i18n.Errorf("pam.psm_gateway_not_allowed", host)
	}
	for _, d := range []string{platformDomain, parentDomain(vaultHost)} {
		d = strings.ToLower(strings.Trim(d, "."))
		// At least two labels: never a whole top-level domain.
		if strings.Count(d, ".") < 1 {
			continue
		}
		if host == d || strings.HasSuffix(host, "."+d) {
			return nil
		}
	}
	return i18n.Errorf("pam.psm_gateway_not_allowed", host)
}

// parentDomain is host without its first label ("" when that leaves less
// than two labels).
func parentDomain(host string) string {
	host = strings.Trim(host, ".")
	i := strings.IndexByte(host, '.')
	if i < 0 || net.ParseIP(host) != nil {
		return ""
	}
	p := host[i+1:]
	if !strings.Contains(p, ".") {
		return ""
	}
	return p
}

// FramingAllowed tells whether a page with these response headers can be
// shown in a frame of a page of appOrigin (scheme://host[:port], the
// application's webview), as the webview engines decide it:
//
//   - Content-Security-Policy frame-ancestors, when present, wins over
//     X-Frame-Options; every enforced policy must allow it. 'none' forbids,
//     'self' is the gateway's own origin (never the application), "*"
//     matches only http(s) / ws(s) ancestors (not the application's custom
//     scheme), a scheme source ("wails:") its scheme, a host source with a
//     scheme its scheme and host (host wildcards "*.x" allowed);
//   - otherwise X-Frame-Options: DENY and SAMEORIGIN forbid (the application
//     is never the gateway's origin); ALLOW-FROM and unknown values are
//     ignored by the engines;
//   - no header: allowed.
//
// reason is the header that forbids it (for the logs and the interface).
func FramingAllowed(h http.Header, appOrigin string) (allowed bool, reason string) {
	app, err := url.Parse(appOrigin)
	if err != nil {
		return false, "invalid application origin"
	}
	found := false
	for _, policy := range h.Values("Content-Security-Policy") {
		// One header may carry several policies, separated by commas.
		for _, p := range strings.Split(policy, ",") {
			sources, ok := frameAncestors(p)
			if !ok {
				continue
			}
			found = true
			if !ancestorsMatch(sources, app) {
				return false, "Content-Security-Policy: frame-ancestors " + strings.Join(sources, " ")
			}
		}
	}
	if found {
		return true, ""
	}
	for _, v := range h.Values("X-Frame-Options") {
		for _, x := range strings.Split(v, ",") {
			switch strings.ToLower(strings.TrimSpace(x)) {
			case "deny":
				return false, "X-Frame-Options: DENY"
			case "sameorigin":
				return false, "X-Frame-Options: SAMEORIGIN"
			}
		}
	}
	return true, ""
}

// frameAncestors returns the sources of the frame-ancestors directive of a
// policy (ok false without one; the first one counts, as in the engines).
func frameAncestors(policy string) (sources []string, ok bool) {
	for _, d := range strings.Split(policy, ";") {
		f := strings.Fields(d)
		if len(f) > 0 && strings.EqualFold(f[0], "frame-ancestors") {
			return f[1:], true
		}
	}
	return nil, false
}

// ancestorsMatch tells whether a frame-ancestors source list allows app as
// the ancestor of an https page.
func ancestorsMatch(sources []string, app *url.URL) bool {
	scheme := strings.ToLower(app.Scheme)
	host := strings.ToLower(app.Hostname())
	for _, s := range sources {
		ls := strings.ToLower(s)
		switch {
		case strings.HasPrefix(ls, "'"):
			// 'none' (matches nothing), 'self' (the gateway's own origin,
			// never the application), or a keyword that does not apply.
			continue
		case ls == "*":
			if scheme == "http" || scheme == "https" || scheme == "ws" || scheme == "wss" {
				return true
			}
		case strings.HasSuffix(ls, ":") && !strings.Contains(ls, "/"):
			if strings.TrimSuffix(ls, ":") == scheme {
				return true
			}
		default:
			if hostSourceMatch(ls, scheme, host, app.Port()) {
				return true
			}
		}
	}
	return false
}

// hostSourceMatch matches a host source ([scheme://]host[:port][/path]).
// Without a scheme, a host source matches the protected page's scheme
// (https) only: never the application.
func hostSourceMatch(src, scheme, host, port string) bool {
	i := strings.Index(src, "://")
	if i < 0 {
		return false
	}
	if src[:i] != scheme {
		return false
	}
	rest := src[i+3:]
	if j := strings.IndexByte(rest, '/'); j >= 0 {
		rest = rest[:j]
	}
	h, p := rest, ""
	if j := strings.LastIndexByte(rest, ':'); j >= 0 {
		h, p = rest[:j], rest[j+1:]
	}
	if p != "" && p != "*" && p != port {
		return false
	}
	if strings.HasPrefix(h, "*.") {
		return strings.HasSuffix(host, h[1:])
	}
	return h == host
}

// FramingProbe is the client and timeout of ProbeFraming (replaced in the tests).
var FramingProbe = struct {
	Client  *http.Client
	Timeout time.Duration
}{Client: &http.Client{}, Timeout: 4 * time.Second}

// ProbeFraming asks the gateway (GET of its URL without query, no token,
// short timeout, redirects followed) whether its pages may be framed by the
// application. When the gateway cannot be reached, it answers true: the tab
// then shows whatever the gateway answers to the real request.
func ProbeFraming(gatewayURL, appOrigin string) (framed bool, reason string) {
	u, err := url.Parse(gatewayURL)
	if err != nil {
		return true, ""
	}
	u.RawQuery, u.Fragment = "", ""
	ctx, cancel := context.WithTimeout(context.Background(), FramingProbe.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return true, ""
	}
	req.Header.Set("Accept", "text/html")
	resp, err := FramingProbe.Client.Do(req)
	if err != nil {
		return true, ""
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return FramingAllowed(resp.Header, appOrigin)
}
