package netproxy

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The local relay: an HTTP proxy on 127.0.0.1 (random port) for the programs
// that cannot use this package (the platform SDK's HTTP client, FreeRDP,
// OpenSSH through ConnectFlag, the session windows' web engines, sqlplus).
// It takes CONNECT (any port) and plain http:// requests in absolute form
// (web engines), and connects each one with the routing of Dial: through
// the configured proxy, or directly. Without proxy authentication, it gives
// local programs nothing they could not do themselves (they reach the same
// proxy, or the same hosts directly). Requests other than these are refused;
// a web page cannot send CONNECT.

// relayAnswerTimeout bounds the reading of a client's request.
const relayAnswerTimeout = 30 * time.Second

// Relay is the local proxy.
type Relay struct {
	ln        net.Listener
	transport *http.Transport
	grace     time.Duration // halfCloseGrace when the relay started

	mu       sync.Mutex
	failures map[string]relayFailure // by host, the last refusal
}

type relayFailure struct {
	at  time.Time
	err error
}

var (
	relayOnce sync.Once
	relay     *Relay
	relayErr  error
)

// LocalRelay is the relay of the application, started on first use.
func LocalRelay() (*Relay, error) {
	relayOnce.Do(func() { relay, relayErr = StartRelay() })
	return relay, relayErr
}

// StartRelay starts a relay (LocalRelay: the application's).
func StartRelay() (*Relay, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	r := &Relay{ln: ln, grace: halfCloseGrace, failures: map[string]relayFailure{}}
	r.transport = &http.Transport{
		Proxy: func(req *http.Request) (*url.URL, error) {
			port, _ := strconv.Atoi(req.URL.Port())
			if port == 0 {
				port = 80
			}
			return RouteFor(req.URL.Hostname(), port).Proxy, nil
		},
		DialContext:         (&net.Dialer{Timeout: dialTimeout}).DialContext,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     90 * time.Second,
	}
	go r.serve()
	return r, nil
}

// Addr is the relay's address ("127.0.0.1:port").
func (r *Relay) Addr() string { return r.ln.Addr().String() }

// URL is the relay as a proxy URL ("http://127.0.0.1:port").
func (r *Relay) URL() string { return "http://" + r.Addr() }

// Port is the relay's port.
func (r *Relay) Port() int { return r.ln.Addr().(*net.TCPAddr).Port }

// Close stops the relay (tests).
func (r *Relay) Close() error { return r.ln.Close() }

// RecentFailure is the last failure of a tunnel to host since a moment (nil:
// none; host as routed: case, brackets and a trailing dot do not matter): it tells why a program going through the relay could not connect
// (FreeRDP only says that its proxy refused).
func (r *Relay) RecentFailure(host string, since time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	f, ok := r.failures[strings.ToLower(routeHost(host))]
	if !ok || f.at.Before(since) {
		return nil
	}
	return f.err
}

func (r *Relay) fail(host string, err error) {
	r.mu.Lock()
	r.failures[strings.ToLower(routeHost(host))] = relayFailure{at: time.Now(), err: err}
	r.mu.Unlock()
}

func (r *Relay) serve() {
	for {
		c, err := r.ln.Accept()
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return
		}
		go r.handle(c)
	}
}

func (r *Relay) handle(c net.Conn) {
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(relayAnswerTimeout))
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		// A request that cannot be read (e.g. a CONNECT target with a
		// port that is not a number) gets an answer; a client gone or
		// silent does not.
		var ne net.Error
		if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) && !(errors.As(err, &ne) && ne.Timeout()) {
			reply(c, http.StatusBadRequest, "")
		}
		return
	}
	if req.Method == http.MethodConnect {
		r.tunnel(c, br, req)
		return
	}
	if req.URL.IsAbs() && req.URL.Scheme == "http" {
		_ = c.SetReadDeadline(time.Time{})
		r.forward(c, req)
		return
	}
	reply(c, http.StatusMethodNotAllowed, "")
}

// tunnel connects a CONNECT to its target.
func (r *Relay) tunnel(c net.Conn, br *bufio.Reader, req *http.Request) {
	target := req.RequestURI
	host, port, err := net.SplitHostPort(target)
	if p, perr := strconv.Atoi(port); err != nil || perr != nil || host == "" || p < 1 || p > 65535 {
		reply(c, http.StatusBadRequest, "")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	up, err := Dial(ctx, "tcp", target)
	cancel()
	if err != nil {
		r.fail(host, err)
		reply(c, http.StatusBadGateway, err.Error())
		return
	}
	defer up.Close()
	_ = c.SetReadDeadline(time.Time{})
	if _, err := io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	var client net.Conn = c
	if br.Buffered() > 0 {
		client = &bufferedConn{Conn: c, r: br}
	}
	pipe(client, up, r.grace)
}

// forward sends a plain http:// request (one per connection) and its answer.
func (r *Relay) forward(c net.Conn, req *http.Request) {
	req.RequestURI = ""
	for _, h := range []string{"Proxy-Connection", "Proxy-Authorization", "Connection", "Keep-Alive", "Te", "Trailer", "Upgrade"} {
		req.Header.Del(h)
	}
	req.Close = true
	resp, err := r.transport.RoundTrip(req)
	if err != nil {
		r.fail(req.URL.Hostname(), err)
		reply(c, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	resp.Close = true
	_ = resp.Write(c)
}

// reply answers with a status and a short text.
func reply(c net.Conn, status int, text string) {
	text = strings.ReplaceAll(text, "\r", " ")
	fmt.Fprintf(c, "HTTP/1.1 %d %s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		status, http.StatusText(status), len(text), text)
}

// halfCloseGrace bounds how long a tunnel stays open for the answer once
// its client has finished sending (a variable for the tests: read when a
// relay or a forwarder starts).
var halfCloseGrace = 60 * time.Second

// pipe copies a client and its tunnel both ways until the tunnel ends. The
// end of the client's data is not passed on (no half-close towards the
// proxy: some proxies drop a half-closed tunnel and the answer with it);
// the tunnel then has grace (halfCloseGrace) to finish.
func pipe(client, up net.Conn, grace time.Duration) {
	sent := make(chan struct{})
	go func() {
		_, _ = io.Copy(up, client)
		close(sent)
	}()
	stop := make(chan struct{})
	go func() {
		select {
		case <-sent:
			select {
			case <-time.After(grace):
				_ = up.Close()
			case <-stop:
			}
		case <-stop:
		}
	}()
	_, _ = io.Copy(client, up)
	close(stop)
	_ = client.Close()
	_ = up.Close()
	<-sent
}
