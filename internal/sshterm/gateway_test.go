package sshterm

import (
	"io"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

// closedPort is a port nothing listens on.
func closedPort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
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
