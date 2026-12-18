package netproxy

import (
	"net"
	"net/url"
	"strings"
)

// bypassed tells whether host is reached directly according to a list of
// exceptions (comma, semicolon or space separated), read like curl's
// NO_PROXY and the systems' exception lists: "*" (every host), "corp.local"
// (corp.local and its subdomains; ".corp.local" and "*.corp.local" too),
// "10.0.0.0/8" (the addresses of a network), "10.1.2.3" (an address),
// "10.*" (a pattern), "<local>" (host names without a dot). A port after a
// host ("srv:8080") is ignored. Case does not matter.
func bypassed(list, host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if host == "" {
		return false
	}
	ip := net.ParseIP(host)
	for _, e := range splitList(list) {
		e = strings.ToLower(e)
		switch {
		case e == "*":
			return true
		case e == "<local>":
			if ip == nil && !strings.Contains(host, ".") {
				return true
			}
			continue
		}
		if _, n, err := net.ParseCIDR(shortCIDR(e)); err == nil {
			if ip != nil && n.Contains(ip) {
				return true
			}
			continue
		}
		e = stripPort(e)
		if eip := net.ParseIP(strings.Trim(e, "[]")); eip != nil {
			if ip != nil && eip.Equal(ip) {
				return true
			}
			continue
		}
		e = strings.TrimSuffix(e, ".")
		d := strings.TrimPrefix(strings.TrimPrefix(e, "*"), ".")
		if d == "" {
			continue
		}
		if strings.Contains(d, "*") {
			// A pattern ("*.corp.*", "*corp*"): matched whole, its leading
			// "*" / "." included.
			if wildcard(e, host) {
				return true
			}
			continue
		}
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// shortCIDR completes the IPv4 networks of the macOS exception lists
// written without their trailing zeros ("169.254/16" = "169.254.0.0/16").
func shortCIDR(e string) string {
	addr, bits, ok := strings.Cut(e, "/")
	if !ok || strings.Contains(addr, ":") {
		return e
	}
	parts := strings.Split(addr, ".")
	if len(parts) == 0 || len(parts) >= 4 {
		return e
	}
	for len(parts) < 4 {
		parts = append(parts, "0")
	}
	return strings.Join(parts, ".") + "/" + bits
}

// splitList splits an exception list.
func splitList(list string) []string {
	return strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' || r == '\r' })
}

// stripPort removes the port of "host:port" / "[v6]:port" (an IPv6 address
// alone is kept).
func stripPort(e string) string {
	if h, _, err := net.SplitHostPort(e); err == nil {
		return h
	}
	return e
}

// wildcard matches a pattern with "*" (any characters, dots included) as the
// systems' exception lists ("10.*", "*.corp.*").
func wildcard(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	for i, p := range parts[1:] {
		if i == len(parts)-2 {
			return strings.HasSuffix(s, p)
		}
		k := strings.Index(s, p)
		if k < 0 {
			return false
		}
		s = s[k+len(p):]
	}
	return true
}

// firstProxy is the first usable entry of a proxy list, as automatic
// configuration scripts and the systems give them: "PROXY host:port",
// "HTTPS host:port", "DIRECT" (nil), "host:port"; separated by ";".
// SOCKS entries are skipped (not supported).
func firstProxy(list []string) *url.URL {
	for _, e := range list {
		u, direct, ok := proxyEntry(e)
		if direct {
			return nil
		}
		if ok {
			return u
		}
	}
	return nil
}

// ParseProxyList splits a list of proxies ("PROXY a:3128; DIRECT").
func ParseProxyList(s string) []string {
	var out []string
	for _, e := range strings.Split(s, ";") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// proxyEntry reads one entry of a proxy list.
func proxyEntry(e string) (u *url.URL, direct, ok bool) {
	f := strings.Fields(e)
	if len(f) == 0 || len(f) > 2 {
		return nil, false, false
	}
	kind, addr := "", f[0]
	if len(f) > 1 {
		kind, addr = strings.ToUpper(f[0]), f[1]
	}
	switch kind {
	case "":
		if strings.EqualFold(addr, "DIRECT") {
			return nil, true, false
		}
		// A bare address: "host:port", "http://host:port", "http=host:port".
		if i := strings.Index(addr, "="); i > 0 && !strings.Contains(addr[:i], "/") {
			return nil, false, false // a per-scheme list: see winProxyFor
		}
	case "PROXY", "HTTP":
		addr = "http://" + strings.TrimPrefix(addr, "http://")
	case "HTTPS":
		addr = "https://" + strings.TrimPrefix(addr, "https://")
	default: // SOCKS, SOCKS4, SOCKS5, QUIC…
		return nil, false, false
	}
	p, err := ParseProxyURL(addr)
	if err != nil {
		return nil, false, false
	}
	return p, false, true
}
