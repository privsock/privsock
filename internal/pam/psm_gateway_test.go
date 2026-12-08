package pam

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCheckGatewayURL(t *testing.T) {
	const platform, vault = "example.cloud", "acme.privilegecloud.example.cloud"
	for _, ok := range []string{
		"https://acme.privilegecloud.example.cloud/psm/gw/",
		"https://gw.example.cloud:8443/guac/?x=1",
		"https://example.cloud/",
		"https://GW.Example.Cloud./a",
	} {
		if err := CheckGatewayURL(ok, platform, vault); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"http://gw.example.cloud/",            // not https
		"https://gw.example.cloud.evil.test/", // suffix trick
		"https://evilexample.cloud/",          // no dot boundary
		"https://user:pw@gw.example.cloud/",   // credentials in the URL
		"https://10.0.0.5/guac/",              // IP address
		"https://gw.other.test/",
		"javascript:alert(1)",
		"https:///nohost",
		"::",
	} {
		if err := CheckGatewayURL(bad, platform, vault); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	// Under the vault host's domain, whatever the platform domain.
	if err := CheckGatewayURL("https://gw.vault.corp.test/", "", "acme.vault.corp.test"); err != nil {
		t.Errorf("vault domain refused: %v", err)
	}
	// Never a whole top-level domain (platform "cloud", vault "acme.cloud").
	if err := CheckGatewayURL("https://evil.cloud/", "cloud", "acme.cloud"); err == nil {
		t.Error("top-level domain accepted")
	}
}

func TestFramingAllowed(t *testing.T) {
	const mac, win = "wails://localhost", "http://wails.localhost"
	h := func(kv ...string) http.Header {
		x := http.Header{}
		for i := 0; i < len(kv); i += 2 {
			x.Add(kv[i], kv[i+1])
		}
		return x
	}
	cases := []struct {
		name   string
		header http.Header
		origin string
		want   bool
	}{
		{"no header", h(), mac, true},
		{"XFO DENY", h("X-Frame-Options", "DENY"), mac, false},
		{"XFO deny lower case", h("X-Frame-Options", " deny "), win, false},
		{"XFO SAMEORIGIN", h("X-Frame-Options", "SAMEORIGIN"), mac, false},
		{"XFO ALLOW-FROM ignored", h("X-Frame-Options", "ALLOW-FROM https://portal.example"), mac, true},
		{"XFO unknown ignored", h("X-Frame-Options", "ALLOWALL"), mac, true},
		{"XFO list with DENY", h("X-Frame-Options", "ALLOW-FROM x, DENY"), mac, false},
		{"CSP none", h("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'"), mac, false},
		{"CSP self", h("Content-Security-Policy", "frame-ancestors 'self'"), win, false},
		{"CSP star, custom scheme", h("Content-Security-Policy", "frame-ancestors *"), mac, false},
		{"CSP star, http origin", h("Content-Security-Policy", "frame-ancestors *"), win, true},
		{"CSP scheme source", h("Content-Security-Policy", "frame-ancestors 'self' wails:"), mac, true},
		{"CSP host with scheme", h("Content-Security-Policy", "frame-ancestors https://portal.example http://wails.localhost"), win, true},
		{"CSP host wildcard", h("Content-Security-Policy", "frame-ancestors http://*.localhost:*"), win, true},
		{"CSP host without scheme", h("Content-Security-Policy", "frame-ancestors wails.localhost"), win, false},
		{"CSP other hosts", h("Content-Security-Policy", "frame-ancestors https://portal.example.cloud"), mac, false},
		{"CSP wins over XFO", h("Content-Security-Policy", "frame-ancestors wails:", "X-Frame-Options", "DENY"), mac, true},
		{"CSP without frame-ancestors, XFO applies", h("Content-Security-Policy", "default-src 'self'", "X-Frame-Options", "SAMEORIGIN"), mac, false},
		{"CSP without frame-ancestors", h("Content-Security-Policy", "script-src 'self'"), mac, true},
		{"two policies, one forbids", h("Content-Security-Policy", "frame-ancestors *", "Content-Security-Policy", "frame-ancestors 'none'"), win, false},
		{"comma-separated policies", h("Content-Security-Policy", "frame-ancestors wails:, frame-ancestors 'self'"), mac, false},
		{"report-only ignored", h("Content-Security-Policy-Report-Only", "frame-ancestors 'none'"), mac, true},
	}
	for _, c := range cases {
		got, reason := FramingAllowed(c.header, c.origin)
		if got != c.want {
			t.Errorf("%s: allowed = %v (%s), want %v", c.name, got, reason, c.want)
		}
		if !got && reason == "" {
			t.Errorf("%s: no reason", c.name)
		}
	}
}

func TestProbeFraming(t *testing.T) {
	var got *http.Request
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		if strings.HasPrefix(r.URL.Path, "/deny") {
			w.Header().Set("X-Frame-Options", "DENY")
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	defer srv.Close()
	old := FramingProbe
	FramingProbe.Client, FramingProbe.Timeout = srv.Client(), 2*time.Second
	t.Cleanup(func() { FramingProbe = old })

	if ok, reason := ProbeFraming(srv.URL+"/deny/guac/?token=secret", "wails://localhost"); ok || !strings.Contains(reason, "DENY") {
		t.Fatalf("deny: %v %q", ok, reason)
	}
	if got.Method != http.MethodGet || got.URL.RawQuery != "" {
		t.Fatalf("probe request %s %s", got.Method, got.URL)
	}
	if ok, _ := ProbeFraming(srv.URL+"/guac/", "wails://localhost"); !ok {
		t.Fatal("no header: refused")
	}
	// Unreachable gateway: let the tab try.
	if ok, _ := ProbeFraming("https://127.0.0.1:1/", "wails://localhost"); !ok {
		t.Fatal("unreachable: refused")
	}
}
