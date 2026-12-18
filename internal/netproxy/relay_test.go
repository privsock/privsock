package netproxy

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/testutil/proxytest"
)

// startRelay starts a relay for the test.
func startRelay(t *testing.T) *Relay {
	t.Helper()
	r, err := StartRelay()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

// rawRelay sends raw bytes to the relay and returns the connection and a
// reader of its answers.
func rawRelay(t *testing.T, r *Relay, request string) (net.Conn, *bufio.Reader) {
	t.Helper()
	c, err := net.Dial("tcp", r.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, request); err != nil {
		t.Fatal(err)
	}
	return c, bufio.NewReader(c)
}

// Bytes sent together with the CONNECT (a client that does not wait for the
// answer) reach the target.
func TestRelayPipelinedBytes(t *testing.T) {
	useConfig(t, Config{Mode: ModeNone})
	r := startRelay(t)
	echo := proxytest.Echo(t)
	_, br := rawRelay(t, r, "CONNECT "+echo+" HTTP/1.1\r\nHost: "+echo+"\r\n\r\nfirst line\n")
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("answer %v %v", resp, err)
	}
	if line, err := br.ReadString('\n'); err != nil || line != "echo: first line\n" {
		t.Fatalf("pipelined bytes: %q %v", line, err)
	}
}

// A CONNECT target that is not host:port with a valid port: 400, nothing
// dialed.
func TestRelayBadConnectTarget(t *testing.T) {
	useConfig(t, Config{Mode: ModeNone})
	r := startRelay(t)
	for _, target := range []string{"gw.example.test", "gw.example.test:0", "gw.example.test:99999", ":22", "gw.example.test:ssh"} {
		_, br := rawRelay(t, r, "CONNECT "+target+" HTTP/1.1\r\nHost: x\r\n\r\n")
		resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
		if err != nil || resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%q: %v %v", target, resp, err)
		}
	}
	if f := r.RecentFailure("gw.example.test", time.Time{}); f != nil {
		t.Fatalf("a refused request counted as a tunnel failure: %v", f)
	}
}

// A plain http:// request whose server cannot be reached: 502 with the
// reason, remembered for the host.
func TestRelayPlainHTTPFailure(t *testing.T) {
	useConfig(t, Config{Mode: ModeNone})
	r := startRelay(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := ln.Addr().String()
	ln.Close()
	start := time.Now()
	_, br := rawRelay(t, r, "GET http://"+dead+"/x HTTP/1.1\r\nHost: "+dead+"\r\n\r\n")
	resp, err := http.ReadResponse(br, nil)
	if err != nil || resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("answer %v %v", resp, err)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "refused") && !strings.Contains(string(body), "connect") {
		t.Fatalf("reason %q", body)
	}
	if f := r.RecentFailure("127.0.0.1", start); f == nil || !strings.Contains(string(body), f.Error()) {
		t.Fatalf("recent failure %v, answer %q", f, body)
	}
}

// Once its client has finished sending, a tunnel whose target never ends
// is closed after halfCloseGrace.
func TestRelayHalfCloseGraceExpires(t *testing.T) {
	old := halfCloseGrace
	halfCloseGrace = 100 * time.Millisecond
	t.Cleanup(func() { halfCloseGrace = old })
	useConfig(t, Config{Mode: ModeNone})
	r := startRelay(t)
	// A target that reads everything and never answers nor closes.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	upClosed := make(chan struct{})
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = io.Copy(io.Discard, c) // ends when the relay closes its side
		close(upClosed)
	}()
	relayURL, _ := ParseProxyURL(r.URL())
	c, err := Through(context.Background(), relayURL, ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, "request\n")
	if err := closeWrite(c); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	got, err := io.ReadAll(c)
	if err != nil || len(got) != 0 {
		t.Fatalf("read %q %v, want the tunnel closed", got, err)
	}
	select {
	case <-upClosed:
	case <-time.After(10 * time.Second):
		t.Fatal("the target's side was not closed")
	}
}

// runConnect runs the test binary as the ProxyCommand (TestMain hands
// ConnectFlag to RunConnect) with stdin; it returns its output, error
// output and exit status.
func runConnect(t *testing.T, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, append([]string{ConnectFlag}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		code = exitErr.ExitCode()
	default:
		t.Fatal(err)
	}
	return out.String(), errOut.String(), code
}

// The ProxyCommand: a CONNECT to the relay, then its standard input and
// output carried through the tunnel; a refusal said on the error output
// (exit 1); a relay that is not local, or wrong arguments, refused (exit 2).
func TestRunConnect(t *testing.T) {
	old := halfCloseGrace
	halfCloseGrace = 100 * time.Millisecond // the echo server waits for more input
	t.Cleanup(func() { halfCloseGrace = old })
	echo := proxytest.Echo(t)
	p := proxytest.Start(t, proxytest.Options{Status: map[int]int{22: http.StatusForbidden}, Backends: map[string]string{"gw.example.test:443": echo}})
	useConfig(t, Config{Mode: ModeManual, URL: p.URL})
	r := startRelay(t)

	out, errOut, code := runConnect(t, "hello\nworld\n", r.Addr(), "gw.example.test:443")
	if code != 0 || out != "echo: hello\necho: world\n" {
		t.Fatalf("tunnel: exit %d, output %q, errors %q", code, out, errOut)
	}

	out, errOut, code = runConnect(t, "", r.Addr(), "gw.example.test:22")
	want := i18n.Tf("netproxy.refused", p.URL, "gw.example.test:22", "403 Forbidden")
	if code != 1 || out != "" || !strings.Contains(errOut, want) {
		t.Fatalf("refused: exit %d, output %q, errors %q, want %q", code, out, errOut, want)
	}

	for _, args := range [][]string{{"192.0.2.1:3128", "gw.example.test:22"}, {"proxy.example.test:3128", "gw.example.test:22"}, {r.Addr()}, {}} {
		if _, errOut, code := runConnect(t, "", args...); code != 2 || errOut == "" {
			t.Errorf("%q: exit %d, errors %q", args, code, errOut)
		}
	}

	// No relay listening: exit 1, with the reason.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := ln.Addr().String()
	ln.Close()
	if _, errOut, code := runConnect(t, "", dead, "gw.example.test:22"); code != 1 || errOut == "" {
		t.Errorf("no relay: exit %d, errors %q", code, errOut)
	}
}

// The proxy variables are removed from the process (programs started later
// must not apply them on their own), and stay known to the routing.
func TestClearEnvironment(t *testing.T) {
	for _, n := range proxyEnvVars {
		t.Setenv(n, "http://env-proxy.example.test:8080")
	}
	withEnv(t, readEnv(os.Getenv))
	ClearEnvironment()
	for _, n := range proxyEnvVars {
		if v, ok := os.LookupEnv(n); ok {
			t.Errorf("%s still set: %q", n, v)
		}
	}
	if u := envProxy("gw.example.test"); u == nil || u.String() != "http://env-proxy.example.test:8080" {
		t.Fatalf("environment proxy after the clearing: %v", u)
	}
}

// The system's answers are cached a minute per host and port, and asked
// again after Configure.
func TestConfigureResetsSystemCache(t *testing.T) {
	calls := 0
	answer := "PROXY one.example.test:3128"
	old := lookupSystem
	lookupSystem = func(string, int) ([]string, string, error) {
		calls++
		return []string{answer}, SourceSystem, nil
	}
	t.Cleanup(func() { lookupSystem = old; resetSystemCache() })
	useConfig(t, Config{Mode: ModeSystem})
	for range 3 {
		if r := RouteFor("gw.example.test", 22); r.String() != "http://one.example.test:3128" {
			t.Fatalf("route %+v", r)
		}
	}
	if calls != 1 {
		t.Fatalf("%d system lookups, want 1 (cached)", calls)
	}
	RouteFor("gw.example.test", 443)
	if calls != 2 {
		t.Fatalf("%d system lookups, want one per port", calls)
	}
	answer = "PROXY two.example.test:3128"
	if err := Configure(Config{Mode: ModeSystem}); err != nil {
		t.Fatal(err)
	}
	if r := RouteFor("gw.example.test", 22); r.String() != "http://two.example.test:3128" || calls != 3 {
		t.Fatalf("after Configure: route %+v, %d lookups", r, calls)
	}
}

// The proxy reached over TLS, its certificate trusted: a tunnel through it,
// and a refusal with its status.
func TestDialThroughTLSProxyRefusal(t *testing.T) {
	p := proxytest.Start(t, proxytest.Options{TLS: true, Status: map[int]int{5432: http.StatusForbidden}, Backends: map[string]string{"db.example.test:443": proxytest.Echo(t)}})
	old := proxyRoots
	proxyRoots = p.Roots
	t.Cleanup(func() { proxyRoots = old })
	cfg := Config{Mode: ModeManual, URL: p.URL}
	c, err := DialWith(context.Background(), cfg, "tcp", "db.example.test:443")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := roundTrip(t, c, "tls"); got != "echo: tls" {
		t.Fatalf("got %q", got)
	}
	_, err = DialWith(context.Background(), cfg, "tcp", "db.example.test:5432")
	var pe *Error
	if !errors.As(err, &pe) || pe.Status != "403 Forbidden" {
		t.Fatalf("refusal %v", err)
	}
	if got := fmt.Sprint(p.Targets()); got != "[db.example.test:443 db.example.test:5432]" {
		t.Fatalf("targets %s", got)
	}
}
