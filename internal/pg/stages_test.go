package pg

import (
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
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
	_, err = m.Open("t", ConnParams{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, User: "u", Password: "p", SSLMode: "disable"})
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
	Trace = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	defer func() { Trace = nil }()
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
