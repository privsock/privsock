// Package oracle is the Oracle Database client of the database tabs, the
// counterpart of internal/pg and internal/mysql with the same API and the
// same types (internal/sqldb): connections through the PAM database proxy
// (TCPS), introspection for the explorer tree, SQL consoles (SQL and PL/SQL),
// table data editing and generation of the administration SQL shown to the
// user before it runs.
//
// A connection reaches one database service: the explorer shows it as the
// only database, its schemas are the users of the database.
package oracle

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"database/sql/driver"
	"encoding/asn1"
	"errors"
	"fmt"
	"math"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	goora "github.com/sijms/go-ora/v2"
	"github.com/sijms/go-ora/v2/network"

	"privsock/internal/i18n"
	"privsock/internal/netproxy"
	"privsock/internal/sqldb"
)

type (
	ConnParams    = sqldb.ConnParams
	ServerInfo    = sqldb.ServerInfo
	Database      = sqldb.Database
	Schema        = sqldb.Schema
	Relation      = sqldb.Relation
	Routine       = sqldb.Routine
	SchemaObjects = sqldb.SchemaObjects
	Column        = sqldb.Column
	Constraint    = sqldb.Constraint
	Index         = sqldb.Index
	Trigger       = sqldb.Trigger
	TableDetails  = sqldb.TableDetails
	Role          = sqldb.Role
	Completion    = sqldb.Completion
	ResultColumn  = sqldb.ResultColumn
	ResultSet     = sqldb.ResultSet
	QueryResult   = sqldb.QueryResult
	QueryError    = sqldb.QueryError
	DataRequest   = sqldb.DataRequest
	TableData     = sqldb.TableData
	RowChange     = sqldb.RowChange
	Operation     = sqldb.Operation
	ColumnDef     = sqldb.ColumnDef
	RoleDef       = sqldb.RoleDef
)

// Through the PAM proxy, a first connection can be slow. A variable for the tests.
var connectTimeout = 60 * time.Second

const (
	poolMaxConns    = 4
	metaTimeout     = 2 * time.Minute
	countTimeout    = 3 * time.Second
	defaultPageSize = 500
)

// Session settings of every connection: the values travel as text, written
// and read back in these formats (the data editor sends text the server
// converts to DATE / TIMESTAMP / NUMBER).
var sessionSetup = []string{
	"ALTER SESSION SET NLS_DATE_FORMAT = 'YYYY-MM-DD HH24:MI:SS'",
	"ALTER SESSION SET NLS_TIMESTAMP_FORMAT = 'YYYY-MM-DD HH24:MI:SS.FF'",
	"ALTER SESSION SET NLS_TIMESTAMP_TZ_FORMAT = 'YYYY-MM-DD HH24:MI:SS.FF TZH:TZM'",
	"ALTER SESSION SET NLS_NUMERIC_CHARACTERS = '.,'",
}

// Manager owns the connections of the database tabs. A tab connects to one
// database service; the explorer and the data editors share a pool; each SQL
// console has its own connection (session state, manual transactions).
type Manager struct {
	mu   sync.Mutex
	tabs map[string]*tab
}

type tab struct {
	params ConnParams

	mu       sync.Mutex
	closed   bool
	pool     *sql.DB
	consoles map[string]*console
}

// NewManager creates the manager.
func NewManager() *Manager { return &Manager{tabs: map[string]*tab{}} }

func errNotConnected() error { return i18n.Error("pg.database_tab_not_connected") }

// connString is the go-ora URL of a connection: TCPS to the proxy, its
// certificate verified with the system authorities ("require": not verified).
func connString(p ConnParams) string {
	opts := map[string]string{
		"CONNECTION TIMEOUT": strconv.Itoa(int(connectTimeout / time.Second)),
		"PROGRAM":            "privsock",
	}
	user, password, service := p.User, p.Password, p.Database
	if p.Target != "" {
		service = p.Target + "@" + service
	}
	if p.ClientCert != nil {
		// The proxy knows the user by the client certificate.
		user, password = "", ""
		opts["AUTH TYPE"] = "TCPS"
	}
	switch {
	case p.SSLMode == "disable":
	case p.ClientCert != nil:
		// TLS is done by proxyDialer (so that the refusal text of the proxy
		// can be read): go-ora speaks TNS over it as over plain TCP.
	case p.SSLMode == "require":
		opts["SSL"], opts["SSL VERIFY"] = "true", "false"
	default:
		opts["SSL"], opts["SSL VERIFY"] = "true", "true"
	}
	return goora.BuildUrl(p.Host, p.Port, service, user, password, opts)
}

// connector opens connections and applies sessionSetup to each.
type connector struct {
	base driver.Connector
}

func (c connector) Driver() driver.Driver { return c.base.Driver() }

// refusalKey carries the refusal slot of a connection attempt in the context
// go-ora hands to proxyDialer.
type refusalKey struct{}

func (c connector) Connect(ctx context.Context) (driver.Conn, error) {
	// The refusal text is captured for this attempt only, until the login is
	// over: concurrent attempts do not swap their texts, and the data of a
	// session is never taken for a refusal.
	r := &refusal{}
	conn, err := c.base.Connect(context.WithValue(ctx, refusalKey{}, r))
	r.stop()
	if err != nil {
		if msg := r.take(); msg != "" {
			return nil, &proxyRefusedError{msg: msg, err: err}
		}
		return nil, err
	}
	ex, ok := conn.(driver.ExecerContext)
	if !ok {
		return conn, nil
	}
	for _, q := range sessionSetup {
		if _, err := ex.ExecContext(ctx, q, nil); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	return conn, nil
}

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

// tlsConfig is the TLS configuration of the proxy connections: the MFA
// caching client certificate (the proxy resets connections without one),
// the system authorities plus those of the wallet. nil = go-ora's own
// (no client certificate: development server).
func tlsConfig(p ConnParams) *tls.Config {
	if p.SSLMode == "disable" || p.ClientCert == nil {
		return nil
	}
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	for _, c := range p.ExtraCAs {
		roots.AddCert(c)
	}
	host := p.Host
	cert := *p.ClientCert
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		// What the proxy asks for and what is sent, for the diagnostic log.
		GetClientCertificate: func(cri *tls.CertificateRequestInfo) (*tls.Certificate, error) {
			var cas []string
			for _, raw := range cri.AcceptableCAs {
				var name pkix.RDNSequence
				if _, err := asn1.Unmarshal(raw, &name); err == nil {
					var n pkix.Name
					n.FillFromRDNSequence(&name)
					cas = append(cas, n.String())
				}
			}
			var chain []string
			for _, der := range cert.Certificate {
				if c, err := x509.ParseCertificate(der); err == nil {
					chain = append(chain, fmt.Sprintf("%q (issuer %q, %s)", c.Subject.String(), c.Issuer.String(), c.PublicKeyAlgorithm))
				}
			}
			tracef("oracle %s asks a client certificate: authorities %q, schemes %v; sending %s (supported: %v)",
				host, cas, cri.SignatureSchemes, strings.Join(chain, " ← "), cri.SupportsCertificate(&cert))
			return &cert, nil
		},
		RootCAs:            roots,
		ServerName:         host,
		InsecureSkipVerify: p.SSLMode == "require", // #nosec G402 -- "no verification" setting
		VerifyConnection: func(cs tls.ConnectionState) error {
			subject := ""
			if len(cs.PeerCertificates) > 0 {
				subject = cs.PeerCertificates[0].Subject.String()
			}
			tracef("oracle %s TLS up (%s, server %q)", host, tls.VersionName(cs.Version), subject)
			return nil
		},
	}
}

// proxyDialer connects to the proxy, traces the TCP and TLS stages and, with
// a TLS configuration (client certificate), does the TLS handshake itself:
// the refusal of the proxy is a TNS packet whose text go-ora drops (it keeps
// the error code only, e.g. ORA-03135), read here in clear to report it.
type proxyDialer struct {
	tls     *tls.Config
	onStage func(stage string) // progress reported to the application (nil = none)
}

// reached reports that the proxy is reached (TCP, and TLS when used).
func (d proxyDialer) reached() {
	if d.onStage != nil {
		d.onStage(sqldb.StageSession)
	}
}

func (d proxyDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	start := time.Now()
	dctx, cancel := context.WithTimeout(ctx, connectTimeout)
	conn, err := netproxy.Dial(dctx, network, addr) // through the network proxy when one applies
	cancel()
	if err != nil {
		tracef("oracle %s TCP failed after %s: %v", addr, time.Since(start).Round(time.Millisecond), err)
		return nil, err
	}
	tracef("oracle %s TCP connected (%s) after %s", addr, conn.RemoteAddr(), time.Since(start).Round(time.Millisecond))
	if d.tls == nil {
		d.reached()
		return conn, nil
	}
	tc := tls.Client(conn, d.tls)
	hctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	if err := tc.HandshakeContext(hctx); err != nil {
		_ = conn.Close()
		tracef("oracle %s TLS failed: %v", addr, err)
		return nil, err
	}
	d.reached()
	if r, ok := ctx.Value(refusalKey{}).(*refusal); ok {
		return &capturingConn{Conn: tc, refusal: r}, nil
	}
	return tc, nil
}

// refusal keeps the text of the refusal of the proxy to one connection
// attempt (connector.Connect), captured until the attempt is over (stop).
type refusal struct {
	mu      sync.Mutex
	msg     string
	stopped bool
}

func (r *refusal) set(m string) {
	r.mu.Lock()
	if !r.stopped {
		r.msg = m
	}
	r.mu.Unlock()
}

// stop ends the capture: the login is over.
func (r *refusal) stop() { r.mu.Lock(); r.stopped = true; r.mu.Unlock() }

func (r *refusal) isStopped() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stopped
}

// take returns and forgets the last refusal text.
func (r *refusal) take() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.msg
	r.msg = ""
	return m
}

// capturingConn looks for the error text of a TNS refusal in the first bytes
// received ("…(ERROR=(CODE=Failed to connect to target…)…"), during the
// connection attempt only.
type capturingConn struct {
	net.Conn
	refusal *refusal
	head    []byte
	done    bool
}

var reRefusal = regexp.MustCompile(`\(CODE=([^()]+)\)`)

func (c *capturingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if !c.done && c.refusal.isStopped() {
		c.done, c.head = true, nil // logged in: the session's data is not looked at
	}
	if !c.done && n > 0 {
		c.head = append(c.head, p[:n]...)
		if m := reRefusal.FindSubmatch(c.head); m != nil {
			msg := strings.TrimSpace(string(m[1]))
			tracef("oracle proxy refusal: %s", msg)
			c.refusal.set(msg)
			c.done = true
		} else if len(c.head) > 8192 {
			c.done, c.head = true, nil
		}
	}
	return n, err
}

// proxyRefusedError is a connection refused by the proxy, with its text.
type proxyRefusedError struct {
	msg string
	err error
}

func (e *proxyRefusedError) Error() string { return e.msg }
func (e *proxyRefusedError) Unwrap() error { return e.err }

func openDB(p ConnParams, maxConns int) *sql.DB {
	base := goora.NewConnector(connString(p))
	if oc, ok := base.(*goora.OracleConnector); ok {
		oc.Dialer(proxyDialer{tls: tlsConfig(p), onStage: p.OnStage})
	}
	db := sql.OpenDB(connector{base: base})
	db.SetMaxOpenConns(maxConns)
	db.SetMaxIdleConns(maxConns)
	db.SetConnMaxIdleTime(5 * time.Minute)
	return db
}

func (t *tab) db() (*sql.DB, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, errNotConnected()
	}
	if t.pool == nil {
		t.pool = openDB(t.params, poolMaxConns)
	}
	return t.pool, nil
}

func (t *tab) close() {
	t.mu.Lock()
	t.closed = true
	pool, consoles := t.pool, t.consoles
	t.pool, t.consoles = nil, map[string]*console{}
	t.mu.Unlock()
	for _, c := range consoles {
		c.close()
	}
	if pool != nil {
		_ = pool.Close()
	}
}

// Open connects a tab to the service p.Database.
func (m *Manager) Open(tabID string, p ConnParams) (ServerInfo, error) {
	if p.Port == 0 {
		p.Port = 2484
	}
	if strings.TrimSpace(p.Database) == "" {
		return ServerInfo{}, i18n.Error("oracle.service_required")
	}
	m.Close(tabID)
	p, stopStages := sqldb.ScopeStage(p)
	defer stopStages()
	t := &tab{params: p, consoles: map[string]*console{}}
	pool, _ := t.db()
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout+10*time.Second)
	defer cancel()
	info := ServerInfo{Dialect: sqldb.DialectOracle, DefaultDatabase: p.Database}
	if err := pool.QueryRowContext(ctx, `SELECT USER FROM dual`).Scan(&info.CurrentUser); err != nil {
		t.close()
		return ServerInfo{}, connectError(err)
	}
	_ = pool.QueryRowContext(ctx, `SELECT version FROM product_component_version WHERE product LIKE 'Oracle%' AND ROWNUM = 1`).Scan(&info.Version)
	var dba int
	_ = pool.QueryRowContext(ctx, `SELECT COUNT(*) FROM session_roles WHERE role = 'DBA'`).Scan(&dba)
	info.Superuser = dba > 0
	m.store(tabID, t)
	return info, nil
}

// store records a connected tab; a tab stored meanwhile under the same ID (two
// concurrent Open) is closed, not leaked.
func (m *Manager) store(tabID string, t *tab) {
	m.mu.Lock()
	old := m.tabs[tabID]
	m.tabs[tabID] = t
	m.mu.Unlock()
	if old != nil && old != t {
		old.close()
	}
}

func connectError(err error) error {
	tracef("oracle connection failed: %v", err)
	var pr *proxyRefusedError
	if errors.As(err, &pr) {
		return i18n.Errorf("oracle.connection_refused", pr.msg)
	}
	var oe *network.OracleError
	if errors.As(err, &oe) {
		return i18n.Errorf("oracle.connection_refused", oe.ErrMsg)
	}
	return i18n.Errorf("oracle.cannot_connect", err)
}

// Close disconnects a tab.
func (m *Manager) Close(tabID string) {
	m.mu.Lock()
	t := m.tabs[tabID]
	delete(m.tabs, tabID)
	m.mu.Unlock()
	if t != nil {
		t.close()
	}
}

// CloseAll disconnects every tab.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	tabs := m.tabs
	m.tabs = map[string]*tab{}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, t := range tabs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t.close()
		}()
	}
	wg.Wait()
}

func (m *Manager) tab(tabID string) (*tab, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.tabs[tabID]
	if t == nil {
		return nil, errNotConnected()
	}
	return t, nil
}

func (m *Manager) poolOf(tabID string) (*sql.DB, error) {
	t, err := m.tab(tabID)
	if err != nil {
		return nil, err
	}
	return t.db()
}

func metaCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), metaTimeout)
}

// ---------------------------------------------------------------- quoting

// reserved are the Oracle reserved words that cannot be bare identifiers.
var reserved = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`ACCESS ADD ALL ALTER AND ANY AS ASC AUDIT BETWEEN BY CHAR CHECK CLUSTER COLUMN
COMMENT COMPRESS CONNECT CREATE CURRENT DATE DECIMAL DEFAULT DELETE DESC DISTINCT DROP ELSE EXCLUSIVE EXISTS
FILE FLOAT FOR FROM GRANT GROUP HAVING IDENTIFIED IMMEDIATE IN INCREMENT INDEX INITIAL INSERT INTEGER INTERSECT
INTO IS LEVEL LIKE LOCK LONG MAXEXTENTS MINUS MLSLABEL MODE MODIFY NOAUDIT NOCOMPRESS NOT NOWAIT NULL NUMBER OF
OFFLINE ON ONLINE OPTION OR ORDER PCTFREE PRIOR PUBLIC RAW RENAME RESOURCE REVOKE ROW ROWID ROWNUM ROWS SELECT
SESSION SET SHARE SIZE SMALLINT START SUCCESSFUL SYNONYM SYSDATE TABLE THEN TO TRIGGER UID UNION UNIQUE UPDATE
USER VALIDATE VALUES VARCHAR VARCHAR2 VIEW WHENEVER WHERE WITH`) {
		reserved[w] = true
	}
}

// QuoteIdent quotes an identifier unless it is a plain upper-case name
// (Oracle folds unquoted names to upper case).
func QuoteIdent(name string) string {
	plain := name != "" && !reserved[name]
	for i, r := range name {
		if !(r >= 'A' && r <= 'Z' || r == '_' || r == '$' || r == '#' || i > 0 && r >= '0' && r <= '9') {
			plain = false
			break
		}
	}
	if plain {
		return name
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func qualify(schema, name string) string {
	if schema == "" {
		return QuoteIdent(name)
	}
	return QuoteIdent(schema) + "." + QuoteIdent(name)
}

// quoteString is a string literal.
func quoteString(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// literal is the SQL literal of a cell value (string, nil, JSON number or
// boolean: sqldb.FormatValue).
func literal(v interface{}) string {
	if s, ok := sqldb.FormatValue(v, true); ok {
		return quoteString(s)
	}
	return "NULL"
}

// ---------------------------------------------------------------- values

// textValue formats a value read by the driver as text (nil = NULL), in the
// session formats (sessionSetup).
func textValue(v any) *string { return columnText(v, false) }

// columnText is textValue for a column; withTZ: a TIMESTAMP WITH TIME ZONE
// column, shown with its offset (NLS_TIMESTAMP_TZ_FORMAT): without it, the
// value edited and saved back would be read in the session's time zone, a
// different instant.
func columnText(v any, withTZ bool) *string {
	var s string
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		s = x
	case []byte:
		s = fmt.Sprintf("%X", x) // RAW, BLOB: hexadecimal, as SQL*Plus shows them
	case time.Time:
		s = formatTime(x)
		if withTZ {
			s = formatTimeTZ(x)
		}
	case float64:
		if math.Trunc(x) == x && math.Abs(x) < 1e15 {
			s = strconv.FormatFloat(x, 'f', 0, 64)
		} else {
			s = strconv.FormatFloat(x, 'f', -1, 64)
		}
	case float32:
		s = strconv.FormatFloat(float64(x), 'f', -1, 32)
	case int64:
		s = strconv.FormatInt(x, 10)
	case bool:
		s = map[bool]string{true: "TRUE", false: "FALSE"}[x]
	case fmt.Stringer:
		s = x.String()
	default:
		s = fmt.Sprint(x)
	}
	return &s
}

// timeZoneTypes are go-ora's names of the TIMESTAMP WITH TIME ZONE types
// (DatabaseTypeName).
var timeZoneTypes = map[string]bool{"TIMESTAMPTZ_DTY": true, "TIMESTAMPTZ": true}

// formatTimeTZ writes a TIMESTAMP WITH TIME ZONE value as
// NLS_TIMESTAMP_TZ_FORMAT reads it back ('YYYY-MM-DD HH24:MI:SS.FF
// TZH:TZM'): the fraction is always written (".0" at least), so that the
// offset is not read as fractional seconds.
func formatTimeTZ(t time.Time) string {
	s := formatTime(t)
	if t.Nanosecond() == 0 {
		s += ".0"
	}
	return s + t.Format(" -07:00")
}

func formatTime(t time.Time) string {
	if t.Nanosecond() == 0 {
		return t.Format("2006-01-02 15:04:05")
	}
	return strings.TrimRight(t.Format("2006-01-02 15:04:05.000000000"), "0")
}
