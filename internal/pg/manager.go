package pg

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"
	"github.com/jackc/pgx/v5/pgxpool"

	"privsock/internal/i18n"
	"privsock/internal/netproxy"
	"privsock/internal/sqldb"
)

// Through the PAM proxy, a first connection can be slow (authentication,
// connection to the target, ephemeral account of a ZSP access). A variable
// for the tests.
var connectTimeout = 60 * time.Second

const (
	appName         = "privsock"
	poolMaxConns    = 4
	metaTimeout     = 2 * time.Minute // introspection, DDL, BuildSQL
	countTimeout    = "3s"            // count(*) of the data editor
	closeTimeout    = 5 * time.Second
	cancelDeadline  = 10 * time.Second // connection dropped when a cancel request is not honoured
	defaultPageSize = 500
)

// Manager owns the connections of the database tabs. A tab connects to one
// server (one PAM target); the explorer and the data editors share a pool per
// database (a PostgreSQL connection is bound to one database); each SQL
// console has its own connection (session state, manual transactions).
type Manager struct {
	mu   sync.Mutex
	tabs map[string]*tab
}

// tab is a connected database tab.
type tab struct {
	params ConnParams

	mu       sync.Mutex
	closed   bool
	pools    map[string]*pgxpool.Pool // by database
	consoles map[string]*console
	types    map[string]map[uint32]string   // type names by database and OID (types unknown to pgtype)
	sinks    map[*pgconn.PgConn]*noticeSink // notices of the pooled connections, during Exec

	firstStages *stageTracker // stages of the first connection (Open), consumed by pool(), detached when Open returns
}

// NewManager creates the manager.
func NewManager() *Manager { return &Manager{tabs: map[string]*tab{}} }

func errNotConnected() error { return i18n.Error("pg.database_tab_not_connected") }

// Open connects a tab (to p.Database) and keeps p to open the other databases.
func (m *Manager) Open(tabID string, p ConnParams) (ServerInfo, error) {
	if p.Database == "" {
		p.Database = "postgres"
	}
	if p.Port == 0 {
		p.Port = 5432
	}
	if _, err := connString(p, p.Database); err != nil {
		return ServerInfo{}, err
	}
	m.Close(tabID)
	p, stopStages := sqldb.ScopeStage(p)
	defer stopStages()
	t := &tab{params: p, pools: map[string]*pgxpool.Pool{}, consoles: map[string]*console{}, types: map[string]map[uint32]string{}, sinks: map[*pgconn.PgConn]*noticeSink{}}
	stages := &stageTracker{onStage: p.OnStage}
	t.firstStages = stages
	// The tracker stays in the pool's configuration: the connections opened
	// later are not traced as if they were Open's.
	defer stages.detach()
	pool, err := t.pool(p.Database)
	if err != nil {
		return ServerInfo{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout+10*time.Second)
	defer cancel()
	info := ServerInfo{Dialect: sqldb.DialectPostgres, DefaultDatabase: p.Database}
	err = pool.QueryRow(ctx, `SELECT current_setting('server_version'), current_user::text, current_setting('is_superuser') = 'on'`).
		Scan(&info.Version, &info.CurrentUser, &info.Superuser)
	if err != nil {
		t.close()
		return ServerInfo{}, stages.explain(err)
	}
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

// Close disconnects a tab (pools and consoles).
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

// poolOf returns the pool of a database of a tab ("" = initial database).
func (m *Manager) poolOf(tabID, db string) (*pgxpool.Pool, error) {
	t, err := m.tab(tabID)
	if err != nil {
		return nil, err
	}
	return t.pool(db)
}

func (t *tab) close() {
	t.mu.Lock()
	t.closed = true
	consoles := t.consoles
	pools := t.pools
	t.consoles = map[string]*console{}
	t.pools = map[string]*pgxpool.Pool{}
	t.mu.Unlock()
	for _, c := range consoles {
		c.close()
	}
	for _, p := range pools {
		p.Close()
	}
}

// pool returns the pool of a database, created on first use.
func (t *tab) pool(db string) (*pgxpool.Pool, error) {
	if db == "" {
		db = t.params.Database
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, errNotConnected()
	}
	if p := t.pools[db]; p != nil {
		return p, nil
	}
	cs, err := connString(t.params, db)
	if err != nil {
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(cs)
	if err != nil {
		return nil, i18n.Errorf("pg.invalid_connection_parameters", err)
	}
	cfg.MaxConns = poolMaxConns
	cfg.MinConns = 0
	cfg.MaxConnIdleTime = 5 * time.Minute
	configureConn(cfg.ConnConfig)
	if t.firstStages != nil {
		// First connection of the tab (Open): stages followed for the diagnostic.
		t.firstStages.hook(&cfg.ConnConfig.Config)
		t.firstStages = nil
	}
	cfg.ConnConfig.OnNotice = t.poolNotice
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return nil, i18n.Errorf("pg.cannot_connect_to_postgresql", err)
	}
	t.pools[db] = p
	return p, nil
}

// closeDatabases closes the connections of the tab to the databases targets
// (before DROP DATABASE or a rename, which fail while other sessions use
// them), except db, the one the statement runs on: their pools, closed in
// the background (Close waits for the connections in use, which the server
// then reports as other sessions), and the connections of the consoles bound
// to them (the statement running there is canceled, an open transaction is
// rolled back by the server). It returns the notices telling which consoles
// were disconnected. Without known targets, the pools of the other databases
// are closed.
func (t *tab) closeDatabases(db string, targets []string) []string {
	if db == "" {
		db = t.params.Database
	}
	drop := map[string]bool{}
	for _, name := range targets {
		if name != db {
			drop[name] = true
		}
	}
	t.mu.Lock()
	var pools []*pgxpool.Pool
	for name, p := range t.pools {
		if name != db && (len(targets) == 0 || drop[name]) {
			pools = append(pools, p)
			delete(t.pools, name)
		}
	}
	consoles := make([]*console, 0, len(t.consoles))
	for _, c := range t.consoles {
		consoles = append(consoles, c)
	}
	t.mu.Unlock()
	for _, p := range pools {
		go p.Close()
	}
	var notices []string
	for name := range drop {
		n := 0
		for _, c := range consoles {
			if c.boundTo(name) {
				c.disconnect(name)
				n++
			}
		}
		if n > 0 {
			notices = append(notices, i18n.Tf("pg.consoles_disconnected_from_database", n, name))
		}
	}
	return notices
}

// disconnect closes the connection of a console bound to db: the running
// statement is canceled, then the connection closed once the console is free
// (waited for closeTimeout at most; it happens afterwards otherwise). The
// console reconnects on its next statement.
func (c *console) disconnect(db string) {
	c.cancelRunning()
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.conn != nil && c.boundTo(db) {
			c.dropConn()
		}
	}()
	select {
	case <-done:
	case <-time.After(closeTimeout):
	}
}

// connString builds the keyword/value connection string of a database. The
// values are quoted: the PAM proxy user contains '#' and '@', which a URL
// would mangle.
//
// SSLMode: "verify-full" (default, system roots), "require" (TLS without
// verification) or "disable" (no TLS: tests against a local server only, the
// application never sets it).
func connString(p ConnParams, db string) (string, error) {
	mode := p.SSLMode
	if mode == "" {
		mode = "verify-full"
	}
	switch mode {
	case "verify-full", "require", "disable":
	default:
		return "", i18n.Errorf("pg.unsupported_ssl_mode", mode)
	}
	if p.Host == "" {
		return "", i18n.Error("pg.missing_postgresql_host")
	}
	port := p.Port
	if port == 0 {
		port = 5432
	}
	return fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s connect_timeout=%d application_name=%s",
		kvQuote(p.Host), port, kvQuote(p.User), kvQuote(p.Password), kvQuote(db), mode,
		int(connectTimeout/time.Second), appName), nil
}

// kvQuote quotes a value of a keyword/value connection string.
func kvQuote(v string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range v {
		if r == '\'' || r == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('\'')
	return b.String()
}

// configureConn sets the options shared by the pools and the consoles: simple
// protocol (no prepared statements kept on the proxy, values as text), UTF-8
// client encoding (required by pgx in simple protocol; the server converts
// from a LATIN1 / SQL_ASCII database), and a context cancellation that
// cancels the running statement on the server instead of breaking the
// connection.
func configureConn(cfg *pgx.ConnConfig) {
	throughNetworkProxy(&cfg.Config)
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	cfg.RuntimeParams["client_encoding"] = "UTF8"
	cfg.RuntimeParams["application_name"] = appName
	cfg.BuildContextWatcherHandler = func(c *pgconn.PgConn) ctxwatch.Handler {
		return &pgconn.CancelRequestContextWatcherHandler{Conn: c, DeadlineDelay: cancelDeadline}
	}
}

// metaCtx is the context of the introspection queries.
func metaCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), metaTimeout)
}

// lookupHost resolves the name of a direct route (a variable for the tests).
var lookupHost = net.DefaultResolver.LookupHost

// throughNetworkProxy routes the connections with the network proxy
// configuration (netproxy): through a proxy, the name is not resolved here
// (the proxy does it; the local DNS may not know it) and the tunnel is opened
// to it; addresses resolved for a direct route are dialled directly.
func throughNetworkProxy(cfg *pgconn.Config) {
	port := int(cfg.Port)
	cfg.LookupFunc = func(ctx context.Context, host string) ([]string, error) {
		if !netproxy.RouteFor(host, port).Direct() {
			return []string{host}, nil
		}
		return lookupHost(ctx, host)
	}
	cfg.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if h, _, err := net.SplitHostPort(addr); err == nil && net.ParseIP(h) != nil {
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		}
		return netproxy.Dial(ctx, network, addr)
	}
}
