package sshterm

import (
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"privsock/internal/i18n"
)

// fakeGateway listens on 127.0.0.1 and greets each connection with banner
// ("" = accepts and says nothing); it counts the connections.
func fakeGateway(t *testing.T, banner string) (port int, conns *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	conns = &atomic.Int32{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			go func() {
				defer c.Close()
				if banner != "" {
					_, _ = io.WriteString(c, banner)
				}
				_, _ = io.Copy(io.Discard, c)
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, conns
}

// closedPort is a port that refuses every connection: held by the test (a
// port merely closed could be taken by another listener meanwhile), each
// connection is reset at once.
func closedPort(t *testing.T) int {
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
			_ = c.(*net.TCPConn).SetLinger(0) // RST, not FIN
			c.Close()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// eofGateway accepts each connection and closes it before any banner.
func eofGateway(t *testing.T) int {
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
			c.Close()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func shortProbes(t *testing.T) {
	old := probeTimeout
	probeTimeout = 300 * time.Millisecond
	t.Cleanup(func() { probeTimeout = old })
}

// The first port that answers as an SSH server wins: the main one when it
// does, the fallback when the main one is closed, silent or not SSH; the
// choice is remembered (no new probe) until forgotten.
func TestGatewayPort(t *testing.T) {
	shortProbes(t)
	fallback, fbConns := fakeGateway(t, "SSH-2.0-gateway\r\n")
	silent, _ := fakeGateway(t, "")
	web, _ := fakeGateway(t, "HTTP/1.1 400 Bad Request\r\n\r\n")
	withPreamble, _ := fakeGateway(t, "Welcome\r\nSSH-2.0-gateway\r\n")

	for name, main := range map[string]int{"closed": closedPort(t), "silent": silent, "not ssh": web} {
		ForgetGatewayPort("127.0.0.1", main, fallback)
		got, err := GatewayPort("127.0.0.1", main, fallback)
		if err != nil || got != fallback {
			t.Errorf("%s: port %d %v, want the fallback %d", name, got, err, fallback)
		}
	}

	ForgetGatewayPort("127.0.0.1", withPreamble, fallback)
	before := fbConns.Load()
	if got, err := GatewayPort("127.0.0.1", withPreamble, fallback); err != nil || got != withPreamble {
		t.Fatalf("main port answering: %d %v", got, err)
	}
	if fbConns.Load() != before {
		t.Fatal("fallback probed although the main port answered")
	}

	// Remembered: no probe at all the next time, and the connection strings
	// show it.
	main := closedPort(t)
	if got, _ := GatewayPort("127.0.0.1", main, fallback); got != fallback {
		t.Fatalf("got %d", got)
	}
	before = fbConns.Load()
	if got, _ := GatewayPort("127.0.0.1", main, fallback); got != fallback || fbConns.Load() != before {
		t.Fatalf("not remembered: %d, %d probes", got, fbConns.Load()-before)
	}
	if got := KnownGatewayPort("127.0.0.1", main, fallback); got != fallback {
		t.Fatalf("known port %d", got)
	}
	ForgetGatewayPort("127.0.0.1", main, fallback)
	if got := KnownGatewayPort("127.0.0.1", main, fallback); got != main {
		t.Fatalf("known port after forget %d", got)
	}
}

// Neither port answers: one error naming each port and its failure.
func TestGatewayPortUnreachable(t *testing.T) {
	shortProbes(t)
	silent, _ := fakeGateway(t, "")
	main := closedPort(t)
	_, err := GatewayPort("127.0.0.1", main, silent)
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"127.0.0.1", strconv.Itoa(main), strconv.Itoa(silent)} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

// Edge cases of the banner: a connection closed before any banner, a line
// longer than the probe's buffer before the banner (not SSH), a banner
// longer than it (SSH).
func TestGatewayPortBannerEdgeCases(t *testing.T) {
	shortProbes(t)
	fallback, _ := fakeGateway(t, "SSH-2.0-gateway\r\n")
	eof := eofGateway(t)
	longLine, _ := fakeGateway(t, strings.Repeat("x", 600)+"\r\nSSH-2.0-gateway\r\n")
	longBanner, _ := fakeGateway(t, "SSH-2.0-"+strings.Repeat("g", 600)+"\r\n")

	for name, main := range map[string]int{"eof": eof, "long line": longLine} {
		ForgetGatewayPort("127.0.0.1", main, fallback)
		if got, err := GatewayPort("127.0.0.1", main, fallback); err != nil || got != fallback {
			t.Errorf("%s: port %d %v, want the fallback %d", name, got, err, fallback)
		}
	}
	ForgetGatewayPort("127.0.0.1", longBanner, fallback)
	if got, err := GatewayPort("127.0.0.1", longBanner, fallback); err != nil || got != longBanner {
		t.Errorf("long banner: port %d %v", got, err)
	}

	// Closed before the banner: "no SSH answer", not a bare "EOF".
	other := eofGateway(t)
	_, err := GatewayPort("127.0.0.1", eof, other)
	if err == nil || strings.Contains(err.Error(), "EOF") || !strings.Contains(err.Error(), i18n.T("ssh.gateway_no_banner")) {
		t.Fatalf("error %v", err)
	}
}

// Concurrent sessions to the same gateway all get the same port.
func TestGatewayPortConcurrent(t *testing.T) {
	shortProbes(t)
	fallback, _ := fakeGateway(t, "SSH-2.0-gateway\r\n")
	main := closedPort(t)
	ForgetGatewayPort("127.0.0.1", main, fallback)
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for range 16 {
		wg.Go(func() {
			got, err := GatewayPort("127.0.0.1", main, fallback)
			if err == nil && got != fallback {
				err = fmt.Errorf("port %d", got)
			}
			if err != nil {
				errs <- err
			}
			_ = KnownGatewayPort("127.0.0.1", main, fallback)
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if got := KnownGatewayPort("127.0.0.1", main, fallback); got != fallback {
		t.Fatalf("known port %d", got)
	}
}
