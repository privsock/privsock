package app

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"privsock/internal/netproxy"
	"privsock/internal/rdpembed"
	"privsock/internal/store"
)

// withProxy routes the test's connections with c (restored to no proxy).
func withProxy(t *testing.T, c netproxy.Config) {
	t.Helper()
	old := testProxy
	testProxy = &c
	if err := netproxy.Configure(c); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		testProxy = old
		_ = netproxy.Configure(*old)
	})
}

// refusingProxy answers every CONNECT with 403.
func refusingProxy(t *testing.T) string {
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
				if _, err := http.ReadRequest(bufio.NewReader(c)); err == nil {
					_, _ = c.Write([]byte("HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n"))
				}
			}()
		}
	}()
	return "http://" + ln.Addr().String()
}

// The proxy fields are normalized when saved; an invalid manual proxy or one
// with credentials is refused, the manual address is kept in the other modes.
func TestSaveSettingsProxy(t *testing.T) {
	a := newTestApp(t)
	s := a.GetSettings()
	if s.ProxyMode != netproxy.ModeSystem {
		t.Fatalf("default mode %q", s.ProxyMode)
	}
	s.ProxyMode, s.ProxyURL, s.ProxyBypass = "manual", " proxy.corp:3128 ", " .intra , 10.0.0.0/8 "
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if got := a.GetSettings(); got.ProxyURL != "http://proxy.corp:3128" || got.ProxyMode != "manual" {
		t.Fatalf("saved %q %q", got.ProxyMode, got.ProxyURL)
	}
	for _, bad := range []string{"", "socks5://p:1080", "http://user:pw@p:3128", "http://p:99999"} {
		s.ProxyURL = bad
		if err := a.SaveSettings(s); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	s.ProxyMode, s.ProxyURL = "none", "https://proxy.corp:8443/"
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if got := a.GetSettings(); got.ProxyURL != "https://proxy.corp:8443" {
		t.Fatalf("manual address not kept: %q", got.ProxyURL)
	}
	s.ProxyMode = "auto"
	if err := a.SaveSettings(s); err == nil {
		t.Fatal("unknown mode accepted")
	}
}

// CheckProxy tests unsaved values: the route and the proxy's refusal, or a
// direct connection.
func TestCheckProxy(t *testing.T) {
	a := newTestApp(t)
	proxy := refusingProxy(t)
	res, err := a.CheckProxy("manual", proxy, "", "https://gw.acme.example/")
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || res.Target != "gw.acme.example:443" || res.Proxy != proxy || res.Source != netproxy.SourceManual || !strings.Contains(res.Error, "403") {
		t.Fatalf("refused: %+v", res)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	res, err = a.CheckProxy("manual", proxy, "", ln.Addr().String())
	if err != nil || !res.OK || res.Proxy != "" || res.Source != netproxy.SourceLocal {
		t.Fatalf("local: %+v %v", res, err)
	}
	if _, err := a.CheckProxy("manual", "", "", "x"); err == nil {
		t.Fatal("manual without address accepted")
	}
}

// Through a proxy, psql and mysql go to a local forwarder (psql keeps the
// proxy's name for TLS), sqlplus tunnels through the relay itself; the
// forwarder stops with the session.
func TestCLIThroughProxy(t *testing.T) {
	a, _ := withFakeDBCreds(t)
	withProxy(t, netproxy.Config{Mode: netproxy.ModeManual, URL: "http://proxy.invalid:3128"})

	pg, err := a.SaveEntry(store.Entry{Protocol: "postgres", Address: "db.corp.test", TargetUser: "app"})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := a.dbCLICommand(pg.ID, "shop")
	if err != nil {
		t.Fatal(err)
	}
	conninfo := cmd.Args[0]
	if !strings.HasPrefix(conninfo, "host=acme.postgres.example.test hostaddr=127.0.0.1 port=") || cmd.Cleanup == nil {
		t.Fatalf("psql %+v", cmd)
	}
	port := strings.Fields(strings.TrimPrefix(conninfo, "host=acme.postgres.example.test hostaddr=127.0.0.1 port="))[0]
	addr := net.JoinHostPort("127.0.0.1", port)
	if c, err := net.DialTimeout("tcp", addr, time.Second); err != nil {
		t.Fatalf("forwarder not listening: %v", err)
	} else {
		c.Close()
	}
	cmd.Cleanup()
	if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		c.Close()
		t.Fatal("forwarder still listening after the session")
	}

	my, err := a.SaveEntry(store.Entry{Protocol: "mysql", Address: "db.corp.test", TargetUser: "app"})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err = a.dbCLICommand(my.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Args[0] != "--host=127.0.0.1" || !slices.Contains(cmd.Args, "--ssl-mode=VERIFY_CA") || cmd.Cleanup == nil {
		t.Fatalf("mysql %+v", cmd)
	}
	cmd.Cleanup()

	setAssets(a, "acme", pamAssetOracle())
	id := pamConnectionID("acme", "ora-1")
	if err := a.SetDBService(id, "ORCLPDB1"); err != nil {
		t.Fatal(err)
	}
	cmd, err = a.dbCLICommand(id, "")
	if err != nil {
		t.Fatal(err)
	}
	defer cmd.Cleanup()
	tns, err := os.ReadFile(filepath.Join(strings.TrimPrefix(cmd.Env[0], "TNS_ADMIN="), "tnsnames.ora"))
	if err != nil || !strings.Contains(string(tns), "(HTTPS_PROXY=127.0.0.1)(HTTPS_PROXY_PORT="+strconv.Itoa(relayPort(t))+")") {
		t.Fatalf("tnsnames.ora %q %v", tns, err)
	}

	// Directly: no forwarder, no proxy in the descriptor.
	withProxy(t, netproxy.Config{Mode: netproxy.ModeNone})
	cmd, err = a.dbCLICommand(pg.ID, "shop")
	if err != nil || strings.Contains(cmd.Args[0], "hostaddr") || cmd.Cleanup != nil {
		t.Fatalf("direct psql %+v %v", cmd, err)
	}
}

func relayPort(t *testing.T) int {
	r, err := netproxy.LocalRelay()
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(r.Addr())
	n, _ := strconv.Atoi(port)
	return n
}

// An embedded RDP session that fails through the relay reports the relay's
// reason (the proxy's refusal) instead of FreeRDP's generic message.
func TestRDPProxyFailure(t *testing.T) {
	a := newTestApp(t)
	proxy := refusingProxy(t)
	withProxy(t, netproxy.Config{Mode: netproxy.ModeManual, URL: proxy})
	r, err := netproxy.LocalRelay()
	if err != nil {
		t.Fatal(err)
	}
	a.rdpVia.Store("rdp-1", rdpProxied{host: "acme.rdp.example.test", at: time.Now().Add(-time.Second)})
	// What FreeRDP does: CONNECT through the relay, refused by the proxy.
	c, err := net.Dial("tcp", r.Addr())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c.Write([]byte("CONNECT acme.rdp.example.test:443 HTTP/1.1\r\nHost: acme.rdp.example.test:443\r\n\r\n"))
	resp, err := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: http.MethodConnect})
	c.Close()
	if err != nil || resp.StatusCode == http.StatusOK {
		t.Fatalf("relay answer %v %v", resp, err)
	}
	e := a.withProxyFailure(rdpembed.StateEvent{ID: "rdp-1", State: rdpembed.StateClosed, Stage: "gateway", Message: "proxy error"})
	if !strings.Contains(e.Message, "403") || !strings.Contains(e.Message, "acme.rdp.example.test:443") {
		t.Fatalf("message %q", e.Message)
	}
	if _, ok := a.rdpVia.Load("rdp-1"); ok {
		t.Fatal("session kept")
	}
	// Another session, connected: its message is left alone.
	a.rdpVia.Store("rdp-2", rdpProxied{host: "acme.rdp.example.test", at: time.Now()})
	a.withProxyFailure(rdpembed.StateEvent{ID: "rdp-2", State: rdpembed.StateConnected})
	if e := a.withProxyFailure(rdpembed.StateEvent{ID: "rdp-2", State: rdpembed.StateClosed, Message: "bye"}); e.Message != "bye" {
		t.Fatalf("connected session: %q", e.Message)
	}
}

// The test target: a host, a host and port, an IPv6 address with or without
// brackets and port; a port that is not one is refused (not dialled).
func TestSplitProxyTarget(t *testing.T) {
	for _, c := range []struct {
		in   string
		host string
		port int
	}{
		{"gw.acme.example", "gw.acme.example", 443},
		{"gw.acme.example:8443", "gw.acme.example", 8443},
		{"[::1]", "::1", 443},
		{"[::1]:8443", "::1", 8443},
		{"::1", "::1", 443},
		{"10.0.0.1:22", "10.0.0.1", 22},
	} {
		host, port, err := splitProxyTarget(c.in)
		if err != nil || host != c.host || port != c.port {
			t.Errorf("%q: %q %d %v, want %q %d", c.in, host, port, err, c.host, c.port)
		}
	}
	for _, bad := range []string{"gw.acme.example:abc", "gw.acme.example:0", "gw.acme.example:70000", "gw.acme.example:", ":443"} {
		if host, port, err := splitProxyTarget(bad); err == nil {
			t.Errorf("%q accepted: %q %d", bad, host, port)
		}
	}

	a := newTestApp(t)
	res, err := a.CheckProxy("none", "", "", "[::1]")
	if err != nil || res.Target != "[::1]:443" {
		t.Fatalf("IPv6 target %+v %v", res, err)
	}
	_, err = a.CheckProxy("none", "", "", "gw.acme.example:abc")
	wantErr(t, err, "gw.acme.example:abc")
}

// An embedded RDP session through the relay that cannot start (no MFA
// caching password) leaves nothing behind for its state events.
func TestRDPViaForgottenWhenNotStarted(t *testing.T) {
	a := newTestApp(t)
	fakeLogin(t, a)
	withProxy(t, netproxy.Config{Mode: netproxy.ModeManual, URL: refusingProxy(t)})
	e, err := a.SaveEntry(store.Entry{Protocol: "rdp", Name: "Win", Address: "win1.corp.test"})
	if err != nil {
		t.Fatal(err)
	}
	c, client, claims, err := a.resolveTarget(e.ID)
	if err != nil {
		t.Fatal(err)
	}
	useSecrets(t, fakeSecrets{err: errors.New("platform down")})
	_, err = a.connectRDP(client, claims, a.GetSettings(), c, 1280, 800, 100, a.stages("", c.ID))
	wantErr(t, err, "platform down")
	n := 0
	a.rdpVia.Range(func(any, any) bool { n++; return true })
	if n != 0 {
		t.Fatalf("%d sessions through the relay kept", n)
	}
}
