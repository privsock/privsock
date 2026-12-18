// Package proxytest runs an HTTP CONNECT proxy in the test process, standing
// for a corporate proxy: it records the targets asked, connects them (to the
// target itself, or to the backend mapped to it), or refuses them with a
// status per target port, or never answers them; reached in clear or over
// TLS (its certificate trusted by Roots only).
package proxytest

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
)

// Options describe a proxy.
type Options struct {
	// TLS: the proxy is reached over TLS (an https:// proxy URL).
	TLS bool
	// Backends maps a CONNECT target (host:port) to the address dialed
	// instead (the gateway's name to an in-process server).
	Backends map[string]string
	// Default is dialed for the targets not in Backends ("": the target
	// itself).
	Default string
	// Status refuses the targets of a port with an HTTP status (e.g. 403);
	// port 0 applies to every port not listed.
	Status map[int]int
	// Silent ports: the CONNECT gets no answer (the connection stays open
	// until the client gives up), as some proxies do for the ports they
	// refuse.
	Silent map[int]bool
	// Early is sent right after the 200, before the backend's bytes.
	Early string
}

// Proxy is a running proxy.
type Proxy struct {
	URL   string         // http://127.0.0.1:port or https://127.0.0.1:port
	Addr  string         // 127.0.0.1:port
	Roots *x509.CertPool // TLS: the authorities trusting the proxy

	ln net.Listener

	mu      sync.Mutex
	o       Options
	targets []string
	conns   []net.Conn
	closed  bool
}

// Start runs a proxy until the end of the test.
func Start(t testing.TB, o Options) *Proxy {
	t.Helper()
	p := &Proxy{o: o}
	var err error
	if o.TLS {
		// The test server's certificate (for 127.0.0.1).
		srv := httptest.NewTLSServer(nil)
		cfg := &tls.Config{Certificates: srv.TLS.Certificates}
		p.Roots = x509.NewCertPool()
		p.Roots.AddCert(srv.Certificate())
		srv.Close()
		p.ln, err = tls.Listen("tcp", "127.0.0.1:0", cfg)
	} else {
		p.ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	p.Addr = p.ln.Addr().String()
	p.URL = "http://" + p.Addr
	if o.TLS {
		p.URL = "https://" + p.Addr
	}
	t.Cleanup(p.Close)
	go p.serve()
	return p
}

// Close stops the proxy and its tunnels.
func (p *Proxy) Close() {
	p.mu.Lock()
	p.closed = true
	conns := p.conns
	p.conns = nil
	p.mu.Unlock()
	_ = p.ln.Close()
	for _, c := range conns {
		_ = c.Close()
	}
}

// Targets lists the CONNECT targets asked, in order.
func (p *Proxy) Targets() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.targets)
}

// SetStatus refuses the targets of port with status from now on (0: connect
// them again).
func (p *Proxy) SetStatus(port, status int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := map[int]int{}
	for k, v := range p.o.Status {
		m[k] = v
	}
	if status == 0 {
		delete(m, port)
	} else {
		m[port] = status
	}
	p.o.Status = m
}

// SetEarly sets the bytes sent right after the next 200s.
func (p *Proxy) SetEarly(s string) {
	p.mu.Lock()
	p.o.Early = s
	p.mu.Unlock()
}

func (p *Proxy) track(c net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return false
	}
	p.conns = append(p.conns, c)
	return true
}

func (p *Proxy) serve() {
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		if !p.track(c) {
			_ = c.Close()
			return
		}
		go p.handle(c)
	}
}

func (p *Proxy) handle(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	if req.Method != http.MethodConnect {
		fmt.Fprintf(c, "HTTP/1.1 405 Method Not Allowed\r\nContent-Length: 0\r\n\r\n")
		return
	}
	target := req.RequestURI
	_, portStr, _ := net.SplitHostPort(target)
	port, _ := strconv.Atoi(portStr)
	p.mu.Lock()
	p.targets = append(p.targets, target)
	o := p.o
	p.mu.Unlock()
	status, ok := o.Status[port]
	if !ok {
		status = o.Status[0]
	}
	switch {
	case o.Silent[port]:
		_, _ = io.Copy(io.Discard, br) // until the client gives up
		return
	case status != 0:
		fmt.Fprintf(c, "HTTP/1.1 %d %s\r\nContent-Length: 0\r\n\r\n", status, http.StatusText(status))
		return
	}
	backend := target
	if b, ok := o.Backends[target]; ok {
		backend = b
	} else if o.Default != "" {
		backend = o.Default
	}
	up, err := net.Dial("tcp", backend)
	if err != nil {
		fmt.Fprintf(c, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
		return
	}
	if !p.track(up) {
		_ = up.Close()
		return
	}
	defer up.Close()
	if _, err := io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n"+o.Early); err != nil {
		return
	}
	go func() {
		_, _ = io.Copy(up, br)
		if tc, ok := up.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	_, _ = io.Copy(c, up)
}

// Echo runs a server answering each line with "echo: " + the line; it
// returns its address.
func Echo(t testing.TB) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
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
