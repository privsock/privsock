package netproxy

import "strings"

// Proxy strings of Windows (any system: tested everywhere).

// winProxyFor is the entry of the manual proxy of Windows for the tunnels:
// "host:port" (every scheme), or per scheme "http=a:80;https=b:443" (the
// https one, else the http one).
func winProxyFor(static string) string {
	var bare, httpP, httpsP string
	for _, e := range strings.FieldsFunc(static, func(r rune) bool { return r == ';' || r == ' ' }) {
		k, v, ok := strings.Cut(e, "=")
		switch {
		case !ok:
			if bare == "" {
				bare = e
			}
		case strings.EqualFold(k, "https"):
			httpsP = v
		case strings.EqualFold(k, "http"):
			httpP = v
		}
	}
	for _, v := range []string{httpsP, bare, httpP} {
		if v != "" {
			return winEntry(v)
		}
	}
	return "DIRECT"
}

// winProxyList reads the list of WinHTTP's automatic configuration
// ("a:3128; b:3128", entries possibly "http://a:3128").
func winProxyList(list string) []string {
	var out []string
	for _, e := range strings.FieldsFunc(list, func(r rune) bool { return r == ';' || r == ' ' }) {
		if _, v, ok := strings.Cut(e, "="); ok && !strings.Contains(e, "://") {
			e = v
		}
		out = append(out, winEntry(e))
	}
	return out
}

// winEntry is one Windows proxy as a list entry.
func winEntry(v string) string {
	if strings.HasPrefix(strings.ToLower(v), "https://") {
		return "HTTPS " + v[len("https://"):]
	}
	if i := strings.Index(v, "://"); i >= 0 {
		v = v[i+3:]
	}
	return "PROXY " + v
}

// winBypassed reads the exceptions of Windows ("<local>;*.corp;10.*").
func winBypassed(list, host string) bool { return bypassed(list, host) }
