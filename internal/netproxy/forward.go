package netproxy

import (
	"context"
	"net"
	"sync"
	"time"
)

// Forwarder listens on 127.0.0.1 and connects each client to a target with
// Dial: for programs that cannot go through a proxy (the psql and mysql
// clients), pointed at it for the time of their session.
type Forwarder struct {
	ln     net.Listener
	target string
	grace  time.Duration // halfCloseGrace when the forwarder started
	once   sync.Once
}

// Forward starts a forwarder to target (host:port).
func Forward(target string) (*Forwarder, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	f := &Forwarder{ln: ln, target: target, grace: halfCloseGrace}
	go f.serve()
	return f, nil
}

// Port is the local port to connect to.
func (f *Forwarder) Port() int { return f.ln.Addr().(*net.TCPAddr).Port }

// Close stops listening (the connections already made go on).
func (f *Forwarder) Close() { f.once.Do(func() { _ = f.ln.Close() }) }

func (f *Forwarder) serve() {
	for {
		c, err := f.ln.Accept()
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			return
		}
		go func() {
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
			up, err := Dial(ctx, "tcp", f.target)
			cancel()
			if err != nil {
				return
			}
			defer up.Close()
			pipe(c, up, f.grace)
		}()
	}
}
