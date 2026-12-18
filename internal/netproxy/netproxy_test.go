package netproxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseProxyURL(t *testing.T) {
	for in, want := range map[string]string{
		"proxy.corp:3128":          "http://proxy.corp:3128",
		" http://proxy.corp:3128/": "http://proxy.corp:3128",
		"HTTPS://proxy.corp":       "https://proxy.corp",
		"http://[fd00::1]:8080":    "http://[fd00::1]:8080",
	} {
		u, err := ParseProxyURL(in)
		if err != nil || u.String() != want {
			t.Errorf("%q: %v %v, want %s", in, u, err, want)
		}
	}
	for _, in := range []string{"", "socks5://p:1080", "http://user:pw@p:3128", "http://p:3128/path", "http://p:0", "http://p:99999", "http://", "p q:3128"} {
		if u, err := ParseProxyURL(in); err == nil {
			t.Errorf("%q accepted: %v", in, u)
		}
	}
}

func TestNormalize(t *testing.T) {
	c, err := Normalize(Config{})
	if err != nil || c.Mode != ModeSystem {
		t.Fatalf("%+v %v", c, err)
	}
	c, err = Normalize(Config{Mode: ModeManual, URL: "proxy:3128", Bypass: " .corp "})
	if err != nil || c.URL != "http://proxy:3128" || c.Bypass != ".corp" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := Normalize(Config{Mode: ModeManual}); err == nil {
		t.Fatal("manual without URL accepted")
	}
	if _, err := Normalize(Config{Mode: "pac"}); err == nil {
		t.Fatal("unknown mode accepted")
	}
}

func TestBypassed(t *testing.T) {
	list := "corp.local, *.example.org;.intra 10.0.0.0/8 192.168.1.5 <local> srv9:8080 172.16.*"
	for _, h := range []string{"corp.local", "a.corp.local", "x.example.org", "b.intra", "10.2.3.4", "192.168.1.5", "intranet", "srv9", "172.16.0.9", "A.CORP.LOCAL."} {
		if !bypassed(list, h) {
			t.Errorf("%s not bypassed", h)
		}
	}
	for _, h := range []string{"notcorp.local", "example.org.evil", "11.0.0.1", "192.168.1.6", "gateway.acme.example", "172.17.0.1"} {
		if bypassed(list, h) {
			t.Errorf("%s bypassed", h)
		}
	}
	if !bypassed("*", "anything.example") || bypassed("", "a.example") {
		t.Fatal("star / empty list")
	}

	// Wildcard patterns keep their leading "*" / "." (the systems' lists);
	// plain ".domain" / "*.domain" stay curl's (the domain and its subdomains).
	for _, c := range []struct {
		list, host string
		want       bool
	}{
		{"*.corp.*", "srv.corp.local", true},
		{"*.corp.*", "srv.corp.example.org", true},
		{"*.corp.*", "srv.notcorp.local", false},
		{"*corp*", "mycorpserver", true},
		{"*corp*", "a.corp.b", true},
		{"*corp*", "intranet.example", false},
		{"a*b*", "axxbyy", true},
		{"a*b*", "ab", true},
		{"a*b*", "xab", false},
		{"a*b*", "axx", false},
		{".corp.local", "corp.local", true},
		{"*.corp.local", "corp.local", true},
		{"*.corp.local", "a.b.corp.local", true},
		{"*.corp.local", "xcorp.local", false},
		{"[::1]:443", "::1", true},
		{"[::1]:443", "[::1]", true},
		{"[::1]:443", "::2", false},
		{"fe80::/10", "fe80::1", true},
		{"fe80::/10", "[fe80::abcd]", true},
		{"fe80::/10", "fd00::1", false},
		{"corp.local", "srv.corp.local.", true},
		{"corp.local.", "srv.corp.local", true},
		{"<local>", "10.0.0.1", false},
		{"<local>", "::1", false},
		{"<local>", "fe80::1", false},
		{"<local>", "intranet.", true},
	} {
		if got := bypassed(c.list, c.host); got != c.want {
			t.Errorf("bypassed(%q, %q) = %v, want %v", c.list, c.host, got, c.want)
		}
	}
}

func TestProxyLists(t *testing.T) {
	for in, want := range map[string]string{
		"PROXY a.corp:3128; DIRECT":            "http://a.corp:3128",
		"DIRECT; PROXY a.corp:3128":            "",
		"SOCKS s:1080; PROXY b.corp:8080":      "http://b.corp:8080",
		"HTTPS secure.corp:443":                "https://secure.corp:443",
		"SOCKS5 s:1080":                        "",
		"PROXY http://c.corp:8080":             "http://c.corp:8080",
		"   ":                                  "",
		"PROXY bad host; PROXY good.corp:3128": "http://good.corp:3128",
	} {
		got := ""
		if u := firstProxy(ParseProxyList(in)); u != nil {
			got = u.String()
		}
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestWindowsProxyStrings(t *testing.T) {
	for in, want := range map[string]string{
		"proxy.corp:8080":                  "PROXY proxy.corp:8080",
		"http=h.corp:80;https=s.corp:3128": "PROXY s.corp:3128",
		"http=h.corp:80;ftp=f:21":          "PROXY h.corp:80",
		"https://tls.corp:443":             "HTTPS tls.corp:443",
		"":                                 "DIRECT",
	} {
		if got := winProxyFor(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := winProxyList("a.corp:3128; http://b.corp:8080"); strings.Join(got, ",") != "PROXY a.corp:3128,PROXY b.corp:8080" {
		t.Errorf("list %v", got)
	}
	if !winBypassed("<local>;*.corp;10.*", "srv.corp") || !winBypassed("<local>", "intranet") || winBypassed("<local>;*.corp", "x.example") {
		t.Error("bypass")
	}
}

func TestRouteWith(t *testing.T) {
	manual := Config{Mode: ModeManual, URL: "http://proxy.corp:3128", Bypass: ".intra"}
	if r := RouteWith(manual, "gw.acme.example", 443); r.Direct() || r.String() != "http://proxy.corp:3128" || r.Source != SourceManual {
		t.Errorf("manual: %+v", r)
	}
	if r := RouteWith(manual, "db.intra", 5432); !r.Direct() || r.Source != SourceBypass {
		t.Errorf("bypass: %+v", r)
	}
	for _, h := range []string{"127.0.0.1", "localhost", "::1", "[::1]"} {
		if r := RouteWith(manual, h, 80); !r.Direct() || r.Source != SourceLocal {
			t.Errorf("%s: %+v", h, r)
		}
	}
	if r := RouteWith(Config{Mode: ModeNone}, "gw.acme.example", 443); !r.Direct() {
		t.Errorf("none: %+v", r)
	}

	// System mode: what the system decides (a proxy, or directly), the
	// environment only when the system has no setting.
	withEnv(t, envConfig{https: "http://env-proxy.corp:8080", noProxy: "skip.example"})
	system := map[string][]string{"gw.acme.example": {"PROXY sys.corp:3128"}, "printer.local": {"DIRECT"}}
	old := lookupSystem
	lookupSystem = func(host string, _ int) ([]string, string, error) {
		if host == "printer.local" {
			return system[host], SourceBypass, nil
		}
		return system[host], SourceSystem, nil
	}
	t.Cleanup(func() { lookupSystem = old; resetSystemCache() })
	if r := RouteWith(Config{}, "gw.acme.example", 443); r.String() != "http://sys.corp:3128" || r.Source != SourceSystem {
		t.Errorf("system: %+v", r)
	}
	if r := RouteWith(Config{}, "printer.local", 443); !r.Direct() || r.Source != SourceBypass {
		t.Errorf("system exception: %+v", r)
	}
	if r := RouteWith(Config{}, "other.example", 22); r.String() != "http://env-proxy.corp:8080" || r.Source != SourceEnvironment {
		t.Errorf("env: %+v", r)
	}
	if u := envProxy("a.skip.example"); u != nil {
		t.Errorf("NO_PROXY ignored: %v", u)
	}
}

// The short networks of the macOS exception lists.
func TestShortCIDR(t *testing.T) {
	for _, c := range []struct {
		host string
		want bool
	}{{"169.254.1.1", true}, {"169.253.1.1", false}, {"10.2.3.4", true}} {
		if got := bypassed("*.local, 169.254/16, 10/8", c.host); got != c.want {
			t.Errorf("%s: %v", c.host, got)
		}
	}
}

func withEnv(t *testing.T, e envConfig) {
	t.Helper()
	envMu.Lock()
	old := envCfg
	envCfg = e
	envMu.Unlock()
	resetSystemCache()
	t.Cleanup(func() {
		envMu.Lock()
		envCfg = old
		envMu.Unlock()
		resetSystemCache()
	})
}

func TestReadEnv(t *testing.T) {
	e := readEnv(func(k string) string {
		return map[string]string{"https_proxy": "http://p:1", "HTTP_PROXY": "http://q:2", "no_proxy": ".corp"}[k]
	})
	if e.https != "http://p:1" || e.http != "http://q:2" || e.noProxy != ".corp" {
		t.Fatalf("%+v", e)
	}
}

// ------------------------------------------------------------------ fake proxy

// fakeProxy is an HTTP proxy taking CONNECT: it records the targets asked
// and connects them all to backend (or refuses with status).
type fakeProxy struct {
	ln      net.Listener
	backend string
	status  int    // != 0: refuse with it
	early   string // sent right after the 200, before the backend's bytes
	tls     bool
	mu      sync.Mutex
	targets []string
}

func startFakeProxy(t *testing.T, backend string, useTLS bool) *fakeProxy {
	t.Helper()
	var ln net.Listener
	var err error
	if useTLS {
		// The test server's certificate (for 127.0.0.1), trusted for the proxy.
		srv := httptest.NewTLSServer(nil)
		cfg := &tls.Config{Certificates: srv.TLS.Certificates}
		pool := x509.NewCertPool()
		pool.AddCert(srv.Certificate())
		srv.Close()
		old := proxyRoots
		proxyRoots = pool
		t.Cleanup(func() { proxyRoots = old })
		ln, err = tls.Listen("tcp", "127.0.0.1:0", cfg)
	} else {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	p := &fakeProxy{ln: ln, backend: backend, tls: useTLS}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go p.handle(c)
		}
	}()
	return p
}

func (p *fakeProxy) handle(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil || req.Method != http.MethodConnect {
		return
	}
	p.mu.Lock()
	p.targets = append(p.targets, req.RequestURI)
	status := p.status
	p.mu.Unlock()
	if status != 0 {
		fmt.Fprintf(c, "HTTP/1.1 %d %s\r\nContent-Length: 0\r\n\r\n", status, http.StatusText(status))
		return
	}
	up, err := net.Dial("tcp", p.backend)
	if err != nil {
		fmt.Fprintf(c, "HTTP/1.1 502 Bad Gateway\r\n\r\n")
		return
	}
	defer up.Close()
	io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n"+p.early)
	go io.Copy(up, br)
	io.Copy(c, up)
}

func (p *fakeProxy) url() string {
	scheme := "http"
	if p.tls {
		scheme = "https"
	}
	return scheme + "://" + p.ln.Addr().String()
}

func (p *fakeProxy) asked() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.targets...)
}

// echoServer answers each line with "echo: " + the line.
func echoServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				s := bufio.NewScanner(c)
				for s.Scan() {
					fmt.Fprintf(c, "echo: %s\n", s.Text())
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func roundTrip(t *testing.T, c net.Conn, line string) string {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprintf(c, "%s\n", line)
	got, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(got)
}

func TestDialThroughHTTPProxy(t *testing.T) {
	p := startFakeProxy(t, echoServer(t), false)
	p.early = ""
	cfg := Config{Mode: ModeManual, URL: p.url()}
	c, err := DialWith(context.Background(), cfg, "tcp", "gw.acme.example:22")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := roundTrip(t, c, "hello"); got != "echo: hello" {
		t.Fatalf("got %q", got)
	}
	if a := p.asked(); len(a) != 1 || a[0] != "gw.acme.example:22" {
		t.Fatalf("targets %v", a)
	}
}

func TestDialThroughHTTPSProxy(t *testing.T) {
	p := startFakeProxy(t, echoServer(t), true)
	if !strings.HasPrefix(p.url(), "https://") {
		t.Fatalf("not a TLS proxy: %s", p.url())
	}
	c, err := DialWith(context.Background(), Config{Mode: ModeManual, URL: p.url()}, "tcp", "db.acme.example:5432")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := roundTrip(t, c, "over tls"); got != "echo: over tls" {
		t.Fatalf("got %q", got)
	}
}

func TestDialKeepsBytesAfterTheAnswer(t *testing.T) {
	p := startFakeProxy(t, echoServer(t), false)
	p.early = "banner\n"
	c, err := DialWith(context.Background(), Config{Mode: ModeManual, URL: p.url()}, "tcp", "ssh.acme.example:22")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil || line != "banner\n" {
		t.Fatalf("first bytes %q %v", line, err)
	}
}

// An https:// proxy whose certificate is not trusted (or that speaks plain
// HTTP): a TLS failure that says why, not "<nil>".
func TestDialHTTPSProxyTLSFailure(t *testing.T) {
	p := startFakeProxy(t, echoServer(t), true)
	proxyRoots = x509.NewCertPool() // trusts nothing; restored by startFakeProxy
	_, err := DialWith(context.Background(), Config{Mode: ModeManual, URL: p.url()}, "tcp", "db.acme.example:5432")
	var pe *Error
	if !errors.As(err, &pe) || !errors.Is(err, errTLS) {
		t.Fatalf("err = %v", err)
	}
	if msg := err.Error(); strings.Contains(msg, "<nil>") || !strings.Contains(msg, "x509") {
		t.Fatalf("message %q lacks the cause", msg)
	}

	plain := startFakeProxy(t, echoServer(t), false)
	_, err = DialWith(context.Background(), Config{Mode: ModeManual, URL: strings.Replace(plain.url(), "http://", "https://", 1)}, "tcp", "db.acme.example:5432")
	if !errors.Is(err, errTLS) || strings.Contains(err.Error(), "<nil>") {
		t.Fatalf("plain HTTP proxy: %v", err)
	}
}

func TestDialRefusedAndUnreachable(t *testing.T) {
	p := startFakeProxy(t, echoServer(t), false)
	p.status = http.StatusForbidden
	_, err := DialWith(context.Background(), Config{Mode: ModeManual, URL: p.url()}, "tcp", "gw.acme.example:22")
	var pe *Error
	if !errors.As(err, &pe) || pe.Status != "403 Forbidden" || pe.Target != "gw.acme.example:22" || !strings.Contains(err.Error(), "gw.acme.example:22") {
		t.Fatalf("refusal: %v", err)
	}

	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := ln.Addr().String()
	ln.Close()
	_, err = DialWith(context.Background(), Config{Mode: ModeManual, URL: "http://" + dead}, "tcp", "gw.acme.example:443")
	if !errors.As(err, &pe) || pe.Status != "" || !strings.Contains(err.Error(), dead) {
		t.Fatalf("unreachable: %v", err)
	}
}

func TestDialDirect(t *testing.T) {
	echo := echoServer(t)
	// Loopback: always direct, even with a manual proxy.
	c, err := DialWith(context.Background(), Config{Mode: ModeManual, URL: "http://proxy.invalid:3128"}, "tcp", echo)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := roundTrip(t, c, "direct"); got != "echo: direct" {
		t.Fatalf("got %q", got)
	}
}

// ------------------------------------------------------------------ relay

func useConfig(t *testing.T, c Config) {
	t.Helper()
	old := Current()
	if err := Configure(c); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = Configure(old) })
}

func TestRelayConnect(t *testing.T) {
	p := startFakeProxy(t, echoServer(t), false)
	useConfig(t, Config{Mode: ModeManual, URL: p.url()})
	r, err := StartRelay()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	relayURL, _ := ParseProxyURL(r.URL())
	c, err := Through(context.Background(), relayURL, "rdp.acme.example:443")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := roundTrip(t, c, "via relay"); got != "echo: via relay" {
		t.Fatalf("got %q", got)
	}
	if a := p.asked(); len(a) != 1 || a[0] != "rdp.acme.example:443" {
		t.Fatalf("targets %v", a)
	}

	// The proxy refuses: 502 with the reason, kept for the caller.
	p.mu.Lock()
	p.status = http.StatusForbidden
	p.mu.Unlock()
	start := time.Now()
	_, err = Through(context.Background(), relayURL, "ssh.acme.example:22")
	var pe *Error
	if !errors.As(err, &pe) || !strings.HasPrefix(pe.Status, "502") {
		t.Fatalf("relay refusal: %v", err)
	}
	if f := r.RecentFailure("SSH.acme.example", start); f == nil || !strings.Contains(f.Error(), "403") {
		t.Fatalf("recent failure: %v", f)
	}
	// The host as routed: case, a trailing dot and brackets do not matter.
	if f := r.RecentFailure("ssh.acme.example.", start); f == nil {
		t.Fatal("recent failure not found with a trailing dot")
	}
	_, _ = Through(context.Background(), relayURL, "[fd00::7]:22")
	if f := r.RecentFailure("[FD00::7]", start); f == nil {
		t.Fatal("recent failure of an IPv6 target not found")
	}
	if f := r.RecentFailure("ssh.acme.example", time.Now().Add(time.Second)); f != nil {
		t.Fatalf("old failure returned: %v", f)
	}
}

func TestRelayPlainHTTPAndRefusals(t *testing.T) {
	useConfig(t, Config{Mode: ModeNone})
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		fmt.Fprintf(w, "path %s", req.URL.Path)
	}))
	defer web.Close()
	r, err := StartRelay()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	proxyURL, _ := ParseProxyURL(r.URL())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}, Timeout: 5 * time.Second}
	// A loopback URL is not sent to a proxy by Go: ask the relay by hand.
	c, err := net.Dial("tcp", r.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "GET %s/page HTTP/1.1\r\nHost: %s\r\n\r\n", web.URL, strings.TrimPrefix(web.URL, "http://"))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(body) != "path /page" {
		t.Fatalf("forward: %d %q", resp.StatusCode, body)
	}
	_ = client

	// Origin-form requests (a web page sending to the relay) are refused.
	c2, _ := net.Dial("tcp", r.Addr())
	defer c2.Close()
	fmt.Fprintf(c2, "POST /x HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Length: 0\r\n\r\n")
	resp, err = http.ReadResponse(bufio.NewReader(c2), nil)
	if err != nil || resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("origin form: %v %v", resp, err)
	}
}

func TestForwarder(t *testing.T) {
	p := startFakeProxy(t, echoServer(t), false)
	useConfig(t, Config{Mode: ModeManual, URL: p.url()})
	f, err := Forward("mysql.acme.example:3306")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", f.Port()))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := roundTrip(t, c, "select 1"); got != "echo: select 1" {
		t.Fatalf("got %q", got)
	}
	if a := p.asked(); len(a) != 1 || a[0] != "mysql.acme.example:3306" {
		t.Fatalf("targets %v", a)
	}
}

func TestOpenSSHProxyCommand(t *testing.T) {
	useConfig(t, Config{Mode: ModeNone})
	if pc := OpenSSHProxyCommand("ssh.acme.example", 22); pc != "" {
		t.Fatalf("direct: %q", pc)
	}
	useConfig(t, Config{Mode: ModeManual, URL: "http://proxy.corp:3128"})
	pc := OpenSSHProxyCommand("ssh.acme.example", 22)
	r, _ := LocalRelay()
	if !strings.HasPrefix(pc, `"`) || !strings.HasSuffix(pc, ConnectFlag+" "+r.Addr()+" %h:%p") {
		t.Fatalf("proxy command %q", pc)
	}
}

// A proxy that takes the connection but never answers CONNECT (some leave
// the ports they refuse that way): "did not answer", not "unreachable".
func TestThroughNoAnswer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	u, _ := url.Parse("http://" + ln.Addr().String())
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err = Through(ctx, u, "db.example:5432")
	var pe *Error
	if !errors.As(err, &pe) || !errors.Is(err, errNoAnswer) {
		t.Fatalf("err = %v", err)
	}
}

// A client that half-closes after its request still gets the answer: the
// relay does not pass the half-close on (some proxies drop a half-closed
// tunnel), and closes the tunnel once the other side ends.
func TestRelayHalfClose(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				br := bufio.NewReader(c)
				if _, err := br.ReadString('\n'); err != nil {
					return
				}
				// Like those proxies: an end of data drops the answer.
				_ = c.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
				if _, err := br.ReadByte(); err == io.EOF {
					return
				}
				_, _ = io.WriteString(c, "answer\n")
			}()
		}
	}()
	useConfig(t, Config{Mode: ModeNone})
	r, err := StartRelay()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	relayURL, _ := ParseProxyURL(r.URL())
	c, err := Through(context.Background(), relayURL, ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(c, "request\n")
	if err := closeWrite(c); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(c)
	if err != nil || string(got) != "answer\n" {
		t.Fatalf("got %q %v", got, err)
	}
}
