package sshterm

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"privsock/internal/i18n"
	"privsock/internal/netproxy"
	"privsock/internal/testutil/proxytest"
	"privsock/internal/testutil/sshtest"
)

// useClock makes the gateway choices follow a clock moved by the test; the
// returned function moves it.
func useClock(t *testing.T) (advance func(time.Duration)) {
	t.Helper()
	clock := time.Now()
	old := now
	now = func() time.Time { return clock }
	t.Cleanup(func() { now = old })
	return func(d time.Duration) { clock = clock.Add(d) }
}

// The port found stays chosen for 30 minutes: no probe meanwhile, probed
// again after.
func TestGatewayPortTTL(t *testing.T) {
	shortProbes(t)
	advance := useClock(t)
	fallback, conns := fakeGateway(t, "SSH-2.0-gateway\r\n")
	main := closedPort(t)
	ForgetGatewayPort("127.0.0.1", main, fallback)
	t.Cleanup(func() { ForgetGatewayPort("127.0.0.1", main, fallback) })

	if got, err := GatewayPort("127.0.0.1", main, fallback); err != nil || got != fallback {
		t.Fatalf("port %d %v", got, err)
	}
	probes := conns.Load()
	advance(29 * time.Minute)
	if got, _ := GatewayPort("127.0.0.1", main, fallback); got != fallback || conns.Load() != probes {
		t.Fatalf("within the TTL: port %d, %d new probes", got, conns.Load()-probes)
	}
	if got := KnownGatewayPort("127.0.0.1", main, fallback); got != fallback {
		t.Fatalf("known port %d", got)
	}
	advance(2 * time.Minute)
	if got := KnownGatewayPort("127.0.0.1", main, fallback); got != main {
		t.Fatalf("known port after the TTL %d, want the main one", got)
	}
	if got, _ := GatewayPort("127.0.0.1", main, fallback); got != fallback || conns.Load() != probes+1 {
		t.Fatalf("after the TTL: port %d, %d new probes", got, conns.Load()-probes)
	}
}

// The choice belongs to the route: through a proxy refusing port 22 the
// gateway is used on 443; directly nothing is known yet; back through the
// same proxy, 443 again without a probe.
func TestGatewayPortPerRoute(t *testing.T) {
	shortProbes(t)
	banner, _ := fakeGateway(t, "SSH-2.0-gateway\r\n")
	p := proxytest.Start(t, proxytest.Options{
		Status:   map[int]int{22: 403},
		Backends: map[string]string{"gw.example.test:443": "127.0.0.1:" + itoa(banner)},
	})
	old := netproxy.Current()
	t.Cleanup(func() { _ = netproxy.Configure(old) })
	viaProxy := netproxy.Config{Mode: netproxy.ModeManual, URL: p.URL}
	if err := netproxy.Configure(viaProxy); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ForgetGatewayPort("gw.example.test", 22, 443) })

	if got, err := GatewayPort("gw.example.test", 22, 443); err != nil || got != 443 {
		t.Fatalf("through the proxy: port %d %v", got, err)
	}
	if got := strings.Join(p.Targets(), " "); got != "gw.example.test:22 gw.example.test:443" {
		t.Fatalf("CONNECT targets %s", got)
	}
	if err := netproxy.Configure(netproxy.Config{Mode: netproxy.ModeNone}); err != nil {
		t.Fatal(err)
	}
	if got := KnownGatewayPort("gw.example.test", 22, 443); got != 22 {
		t.Fatalf("direct route: known port %d", got)
	}
	if err := netproxy.Configure(viaProxy); err != nil {
		t.Fatal(err)
	}
	if got, err := GatewayPort("gw.example.test", 22, 443); err != nil || got != 443 || len(p.Targets()) != 2 {
		t.Fatalf("back through the proxy: port %d %v, targets %v", got, err, p.Targets())
	}

	// The proxy refusing every port: each port's refusal in the error.
	p.SetStatus(443, 403)
	ForgetGatewayPort("gw.example.test", 22, 443)
	_, err := GatewayPort("gw.example.test", 22, 443)
	for _, target := range []string{"gw.example.test:22", "gw.example.test:443"} {
		want := i18n.Tf("netproxy.refused", p.URL, target, "403 Forbidden")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("error %v, want %q", err, want)
		}
	}
}

// A gateway asking questions in its keyboard-interactive round cannot be
// answered without a user: the native engine says so, with the questions.
func TestNativeGatewayQuestions(t *testing.T) {
	t.Parallel()
	keyPEM, pub := sshtest.NewClientKey(t)
	srv := sshtest.Start(t, sshtest.Options{User: "u", ClientKeys: []ssh.PublicKey{pub}, Auth: sshtest.AuthGateway, Questions: []string{"One-time code:"}})
	m := NewManager(t.TempDir(), &recorder{closed: make(chan string, 1)})
	err := m.Open("q", Params{Engine: EngineNative, Host: srv.Host, Port: srv.Port, User: "u", PrivateKey: keyPEM})
	if err == nil || !strings.Contains(err.Error(), "One-time code:") {
		t.Fatalf("error %v", err)
	}
	if m.Count() != 0 {
		t.Fatal("failed session registered")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
