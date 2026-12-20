package pg

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"privsock/internal/netproxy"
	"privsock/internal/sqldb"
)

// A proxy that accepts the connection and the credentials but never answers
// (target database unreachable from it): the error says so.
func TestSilentProxy(t *testing.T) {
	defer func(d time.Duration) { connectTimeout = d }(connectTimeout)
	connectTimeout = 2 * time.Second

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
			go func() { _, _ = io.Copy(io.Discard, c) }() // reads the startup message, never answers
		}
	}()
	m := NewManager()
	defer m.CloseAll()
	start := time.Now()
	_, err = m.Open("t", sqldb.ConnParams{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, User: "u", Password: "p", SSLMode: "disable"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "n’a pas répondu après l’envoi des identifiants") {
		t.Fatalf("stage not explained: %v", err)
	}
	if time.Since(start) > 30*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
}

// The diagnostic trace decodes the authentication exchange (never the password).
func TestConnectionTrace(t *testing.T) {
	if testSkipped != "" {
		t.Skip(testSkipped)
	}
	var lines []string
	SetTrace(func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) })
	defer SetTrace(nil)
	m := NewManager()
	defer m.CloseAll()
	if _, err := m.Open("trace", testParams); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(lines, "\n")
	for _, want := range []string{"tcp connected", "<- authentication", "authenticated"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in trace:\n%s", want, all)
		}
	}
	if strings.Contains(all, testParams.Password) {
		t.Fatal("password in the trace")
	}
	t.Log(all)
}

// A refusal of the proxy is reported with its own message, after one attempt.
func TestProxyRefusal(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	attempts := 0
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			attempts++
			go func() {
				defer c.Close()
				buf := make([]byte, 1024)
				_, _ = c.Read(buf) // startup message
				msg := "SERROR\x00MDPA_CREATE_TUNNEL_NO_CONNECTOR_AVAILABLE - There are no connectors for this target.\x00\x00"
				out := append([]byte{'E', 0, 0, 0, 0}, msg...)
				n := len(out) - 1
				out[1], out[2], out[3], out[4] = byte(n>>24), byte(n>>16), byte(n>>8), byte(n)
				_, _ = c.Write(out)
			}()
		}
	}()
	m := NewManager()
	defer m.CloseAll()
	_, err = m.Open("t", sqldb.ConnParams{Host: "localhost", Port: ln.Addr().(*net.TCPAddr).Port, User: "u", Password: "p", SSLMode: "disable"})
	if err == nil || err.Error() != "connexion PostgreSQL refusée\u00a0: DPA_CREATE_TUNNEL_NO_CONNECTOR_AVAILABLE - There are no connectors for this target." {
		t.Fatalf("err = %v", err)
	}
	if attempts != 1 {
		t.Fatalf("%d attempts, want 1", attempts)
	}
}

// The stages of Open are followed for the first connection only: later
// connections of the pool are not traced (with times since Open) nor refused
// with an old refusal.
func TestStagesDetachedAfterOpen(t *testing.T) {
	m, tab := openTab(t)
	var mu sync.Mutex
	var lines []string
	SetTrace(func(format string, args ...any) {
		mu.Lock()
		lines = append(lines, fmt.Sprintf(format, args...))
		mu.Unlock()
	})
	defer SetTrace(nil)
	pool, err := m.poolOf(tab, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Release()
	b, err := pool.Acquire(ctx) // a new connection: the first one is taken
	if err != nil {
		t.Fatal(err)
	}
	defer b.Release()
	mu.Lock()
	defer mu.Unlock()
	if len(lines) > 0 {
		t.Fatalf("later connection traced as Open's:\n%s", strings.Join(lines, "\n"))
	}
}

// A refusal of the proxy that comes late (it first tries to reach the
// target): reported as the proxy's refusal, after the session stage, and the
// other addresses of the host are not tried.
func TestLateProxyRefusal(t *testing.T) {
	defer func(d time.Duration, l func(context.Context, string) ([]string, error)) {
		connectTimeout, lookupHost = d, l
	}(connectTimeout, lookupHost)
	// Hermetic: never the proxy of the machine for the name below.
	old := netproxy.Current()
	if err := netproxy.Configure(netproxy.Config{Mode: netproxy.ModeNone}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = netproxy.Configure(old) }()
	connectTimeout = 20 * time.Second
	delay := 2 * time.Second // the proxy's answer, well within connectTimeout
	// The host has two addresses.
	lookupHost = func(context.Context, string) ([]string, error) { return []string{"127.0.0.1", "127.0.0.1"}, nil }

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var attempts atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			attempts.Add(1)
			go func() {
				defer c.Close()
				buf := make([]byte, 1024)
				_, _ = c.Read(buf) // startup message
				time.Sleep(delay)
				msg := "SFATAL\x00C08001\x00MDPA_CREATE_TUNNEL_TARGET_UNREACHABLE - The target could not be reached.\x00\x00"
				out := append([]byte{'E', 0, 0, 0, 0}, msg...)
				binary.BigEndian.PutUint32(out[1:5], uint32(len(out)-1))
				_, _ = c.Write(out)
			}()
		}
	}()
	var stages []string
	var mu sync.Mutex
	m := NewManager()
	defer m.CloseAll()
	start := time.Now()
	_, err = m.Open("t", sqldb.ConnParams{Host: "proxy.test", Port: ln.Addr().(*net.TCPAddr).Port, User: "u", Password: "p", SSLMode: "disable",
		OnStage: func(s string) { mu.Lock(); stages = append(stages, s); mu.Unlock() }})
	if err == nil || err.Error() != "connexion PostgreSQL refusée\u00a0: DPA_CREATE_TUNNEL_TARGET_UNREACHABLE - The target could not be reached." {
		t.Fatalf("err = %v", err)
	}
	if took := time.Since(start); took < delay || took > delay+10*time.Second {
		t.Fatalf("took %s", took)
	}
	if n := attempts.Load(); n != 1 {
		t.Fatalf("%d attempts, want 1", n)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(stages) != 1 || stages[0] != sqldb.StageSession {
		t.Fatalf("stages %v", stages)
	}
}
