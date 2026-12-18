package pg

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// Connection stages, to explain a connection that fails or hangs: through the
// PAM proxy, the TLS session can be up while the proxy authenticates the user
// and connects to the target database (which can take a while, or never end
// when the target is unreachable from the proxy).

// trace receives the diagnostic lines of the connections (nil = none): set
// by the application when diagnostics are enabled, read by the connection
// goroutines (hence atomic).
var trace atomic.Pointer[func(format string, args ...any)]

// SetTrace installs the receiver of the diagnostic lines of the connections
// (nil = none).
func SetTrace(f func(format string, args ...any)) {
	if f == nil {
		trace.Store(nil)
		return
	}
	trace.Store(&f)
}

// Tracing reports whether a trace receiver is installed.
func Tracing() bool { return trace.Load() != nil }

func tracef(format string, args ...any) {
	if t := trace.Load(); t != nil {
		(*t)(format, args...)
	}
}

type stageTracker struct {
	mu       sync.Mutex
	start    time.Time
	tcp      time.Duration // 0 = not reached
	tls      time.Duration
	auth     time.Duration
	sent     int
	received int
	host     string
	refused  error              // error message of the proxy: the other addresses are not tried
	onStage  func(stage string) // progress reported to the application (nil = none)

	// detached: the connection attempt the tracker follows is over (Open
	// returned); the hooks stay on the pool's configuration but let the
	// later connections through untouched (no stages, no refusal kept).
	detached atomic.Bool
}

// detach stops following the connections (see detached).
func (s *stageTracker) detach() { s.detached.Store(true) }

func (s *stageTracker) mark(d *time.Duration, what string) {
	s.mu.Lock()
	*d = time.Since(s.start)
	at := *d
	s.mu.Unlock()
	tracef("pg %s %s after %s", s.host, what, at.Round(time.Millisecond))
}

// hook installs the stage callbacks on a connection configuration.
func (s *stageTracker) hook(cfg *pgconn.Config) {
	s.start = time.Now()
	s.host = cfg.Host
	dial := cfg.DialFunc
	cfg.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if s.detached.Load() {
			return dial(ctx, network, addr)
		}
		// Refused by the proxy (which can take 30 s): trying its other
		// addresses would only double the wait for the same answer.
		s.mu.Lock()
		refused := s.refused
		s.mu.Unlock()
		if refused != nil {
			return nil, refused
		}
		c, err := dial(ctx, network, addr)
		if err == nil {
			s.mark(&s.tcp, "tcp connected")
		} else {
			tracef("pg %s tcp failed: %v", s.host, err)
		}
		return c, err
	}
	cfg.AfterNetConnect = func(_ context.Context, _ *pgconn.Config, c net.Conn) (net.Conn, error) {
		if s.detached.Load() {
			return c, nil
		}
		s.mark(&s.tls, "tls established")
		if s.onStage != nil {
			// The proxy is reached: it now authenticates and connects to the target.
			s.onStage(sqldb.StageSession)
		}
		return &countingConn{Conn: c, s: s}, nil
	}
	validate := cfg.ValidateConnect
	cfg.ValidateConnect = func(ctx context.Context, c *pgconn.PgConn) error {
		if !s.detached.Load() {
			s.mark(&s.auth, "authenticated")
		}
		if validate != nil {
			return validate(ctx, c)
		}
		return nil
	}
}

// explain turns a connection error into a message saying where it stopped.
func (s *stageTracker) explain(err error) error {
	tracef("pg %s connection failed: %v", s.host, err)
	// Refused by the proxy or the server (e.g. DPA_CREATE_TUNNEL_NO_CONNECTOR_AVAILABLE):
	// its own message, without the driver's wrapping.
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return i18n.Errorf("pg.postgresql_connection_refused", pgErr.Message)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	timeout := strings.Contains(err.Error(), "deadline exceeded") || strings.Contains(err.Error(), "timeout")
	switch {
	case s.tcp == 0:
		return i18n.Errorf("pg.postgresql_proxy_unreachable_5432", s.host, err)
	case s.tls == 0:
		return i18n.Errorf("pg.tls_negotiation_with_postgresql", err)
	case s.auth == 0 && timeout && s.received == 0:
		return i18n.Errorf("pg.postgresql_proxy_did_not_answer", int(time.Since(s.start).Seconds()), err)
	case s.auth == 0 && timeout:
		return i18n.Errorf("pg.postgresql_proxy_did_not", s.received, err)
	}
	return i18n.Errorf("pg.cannot_connect_to_postgresql", err)
}

// countingConn counts the bytes exchanged during the connection.
type countingConn struct {
	net.Conn
	s       *stageTracker
	pending []byte // partial backend message (decode)
}

func (c *countingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.s.mu.Lock()
	c.s.received += n
	at := time.Since(c.s.start)
	authenticated := c.s.auth != 0
	c.s.mu.Unlock()
	if n > 0 && !authenticated {
		c.decode(p[:n], at)
	}
	if err != nil && !authenticated {
		tracef("pg %s read error after %s: %v", c.s.host, at.Round(time.Millisecond), err)
	}
	return n, err
}

// decode logs the backend messages received before the authentication ends
// (type, authentication method, notices and errors), never the password.
func (c *countingConn) decode(b []byte, at time.Duration) {
	c.pending = append(c.pending, b...)
	for len(c.pending) >= 5 {
		typ := c.pending[0]
		size := int(binary.BigEndian.Uint32(c.pending[1:5]))
		if size < 4 || len(c.pending) < 1+size {
			return
		}
		body := c.pending[5 : 1+size]
		c.pending = c.pending[1+size:]
		switch typ {
		case 'R':
			code := -1
			if len(body) >= 4 {
				code = int(binary.BigEndian.Uint32(body[:4]))
			}
			names := map[int]string{0: "ok", 2: "kerberos", 3: "cleartext password", 5: "md5 password", 7: "gss", 8: "gss continue", 9: "sspi", 10: "sasl", 11: "sasl continue", 12: "sasl final"}
			extra := ""
			if code == 10 {
				extra = " mechanisms=" + strings.Join(strings.FieldsFunc(string(body[4:]), func(r rune) bool { return r == 0 }), ",")
			}
			tracef("pg %s <- authentication %d (%s)%s after %s", c.s.host, code, names[code], extra, at.Round(time.Millisecond))
		case 'E', 'N':
			kind := map[byte]string{'E': "error", 'N': "notice"}[typ]
			var fields []string
			for _, f := range strings.Split(string(body), "\x00") {
				if len(f) > 1 && strings.ContainsRune("SCMDH", rune(f[0])) {
					fields = append(fields, f[:1]+"="+f[1:])
				}
			}
			tracef("pg %s <- %s %s after %s", c.s.host, kind, strings.Join(fields, " | "), at.Round(time.Millisecond))
			if typ == 'E' {
				c.s.mu.Lock()
				c.s.refused = errors.New(strings.Join(fields, " | "))
				c.s.mu.Unlock()
			}
		default:
			tracef("pg %s <- message %q (%d bytes) after %s", c.s.host, string(typ), size, at.Round(time.Millisecond))
		}
	}
}

func (c *countingConn) Write(p []byte) (int, error) {
	if len(p) > 0 && Tracing() {
		c.s.mu.Lock()
		authenticated := c.s.auth != 0
		at := time.Since(c.s.start)
		c.s.mu.Unlock()
		if !authenticated {
			// Message type only: the password message ('p') is never logged.
			tracef("pg %s -> message %q (%d bytes) after %s", c.s.host, string(p[0]), len(p), at.Round(time.Millisecond))
		}
	}
	n, err := c.Conn.Write(p)
	c.s.mu.Lock()
	c.s.sent += n
	c.s.mu.Unlock()
	return n, err
}
