// Package mysql is the MySQL / MariaDB client of the database tabs, the
// counterpart of internal/pg with the same API and the same types
// (internal/sqldb): connections through the PAM database proxy, introspection
// for the explorer tree, SQL consoles, table data editing and generation of the
// administration SQL shown to the user before it runs.
//
// MySQL has no schemas inside a database: the explorer shows the databases
// directly, Schemas returns the database itself (the interface skips that
// level) and the schema argument of the other calls is the database.
package mysql

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-sql-driver/mysql"

	"privsock/internal/i18n"
	"privsock/internal/netproxy"
	"privsock/internal/sqldb"
)

// Through the PAM proxy, a first connection can be slow (authentication,
// connection to the target, ephemeral account of a ZSP access). A variable
// for the tests.
var connectTimeout = 60 * time.Second

const (
	poolMaxConns = 4
	countTimeout = 3 * time.Second // count(*) of the data editor
)

// Manager owns the connections of the database tabs. A tab connects to one
// server (one PAM target); the explorer and the data editors share a pool per
// database (the default database of the connection); each SQL console has its
// own connection (session state, manual transactions).
type Manager struct {
	tabs sqldb.Registry[*tab]
}

// tab is a connected database tab.
type tab struct {
	params   sqldb.ConnParams
	consoles sqldb.Registry[*console]
	mariadb  bool // from the version, set by Open before the tab is shared
	// noBackslash: the sql_mode of the server has NO_BACKSLASH_ESCAPES (a
	// backslash in a string literal is an ordinary character), set by Open.
	noBackslash bool

	mu     sync.Mutex
	closed bool
	pools  map[string]*sql.DB // by database ("" = none)
}

// NewManager creates the manager.
func NewManager() *Manager { return &Manager{} }

// config builds the driver configuration of a connection to db.
func config(p sqldb.ConnParams, db string) (*mysql.Config, error) {
	cfg := mysql.NewConfig()
	cfg.User = p.User
	cfg.Passwd = p.Password
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
	cfg.DBName = db
	cfg.Timeout = connectTimeout
	// Through the network proxy when one applies (the proxy resolves the name).
	cfg.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(ctx, connectTimeout)
		defer cancel()
		return netproxy.Dial(ctx, network, addr)
	}
	cfg.Collation = "utf8mb4_general_ci"
	// UPDATE reports the matched rows (the data editor checks that each
	// change hits exactly one row, even when the values do not change).
	cfg.ClientFoundRows = true
	cfg.MultiStatements = false // scripts are split and run statement by statement
	// Query arguments are escaped into the statement by the driver instead of
	// a server-side prepared statement: the PAM proxy does not relay
	// COM_STMT_PREPARE properly (it reports 0 parameters, hence "sql: expected
	// 0 arguments, got 1"). Safe with utf8mb4.
	cfg.InterpolateParams = true
	switch p.SSLMode {
	case "disable":
	case "require":
		cfg.TLS = &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12} //nolint:gosec // "no verification" setting
	default:
		roots, err := x509.SystemCertPool()
		if err != nil {
			return nil, i18n.Errorf("db.invalid_connection_parameters", err)
		}
		cfg.TLS = &tls.Config{RootCAs: roots, ServerName: p.Host, MinVersion: tls.VersionTLS12}
	}
	// The MFA caching token is checked by the proxy, which needs it in clear
	// text: allowed over TLS only.
	cfg.AllowCleartextPasswords = cfg.TLS != nil
	return cfg, nil
}

// pool returns the connection pool of a database, created on first use; ""
// is the default database of the tab (the one Open connected to).
func (t *tab) pool(db string) (*sql.DB, error) {
	if db == "" {
		db = t.params.Database
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, sqldb.ErrNotConnected()
	}
	if p := t.pools[db]; p != nil {
		return p, nil
	}
	cfg, err := config(t.params, db)
	if err != nil {
		return nil, err
	}
	conn, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, i18n.Errorf("db.invalid_connection_parameters", err)
	}
	p := sql.OpenDB(conn)
	p.SetMaxOpenConns(poolMaxConns)
	p.SetMaxIdleConns(poolMaxConns)
	p.SetConnMaxIdleTime(5 * time.Minute)
	t.pools[db] = p
	return p, nil
}

// Close disconnects the tab: its consoles, then its pools.
func (t *tab) Close() {
	t.mu.Lock()
	t.closed = true
	pools := t.pools
	t.pools = map[string]*sql.DB{}
	t.mu.Unlock()
	t.consoles.Close()
	for _, p := range pools {
		_ = p.Close()
	}
}

// Open connects a tab (to p.Database, "" = no default database) and keeps p
// to open the other databases.
func (m *Manager) Open(tabID string, p sqldb.ConnParams) (sqldb.ServerInfo, error) {
	m.Close(tabID)
	t := &tab{params: p, pools: map[string]*sql.DB{}}
	pool, err := t.pool(p.Database)
	if err != nil {
		return sqldb.ServerInfo{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout+10*time.Second)
	defer cancel()
	info := sqldb.ServerInfo{Dialect: sqldb.DialectMySQL, DefaultDatabase: p.Database}
	if err := pool.QueryRowContext(ctx, `SELECT VERSION(), CURRENT_USER()`).Scan(&info.Version, &info.CurrentUser); err != nil {
		t.Close()
		return sqldb.ServerInfo{}, connectError(err)
	}
	t.mariadb = strings.Contains(strings.ToLower(info.Version), "mariadb")
	var mode sql.NullString
	if err := pool.QueryRowContext(ctx, `SELECT @@SESSION.sql_mode`).Scan(&mode); err == nil {
		t.noBackslash = noBackslashEscapes(mode.String)
	}
	info.Superuser = isSuperuser(ctx, pool)
	m.tabs.Put(tabID, t)
	return info, nil
}

// isSuperuser reports whether the current account has every privilege on
// *.* (or SUPER), which the interface uses to offer the account administration.
func isSuperuser(ctx context.Context, pool *sql.DB) bool {
	rows, err := pool.QueryContext(ctx, `SHOW GRANTS`)
	if err != nil {
		return false
	}
	defer rows.Close()
	var grants []string
	for rows.Next() {
		var g string
		if rows.Scan(&g) == nil {
			grants = append(grants, g)
		}
	}
	return superuserGrants(grants)
}

// superuserGrants tells, from the lines of SHOW GRANTS, an account with every
// privilege on *.* or the privileges of an administrator (hasAll). Only the
// privilege list of the global grants counts ("GRANT <privileges> ON *.* TO
// …"): a name or a host containing SUPER does not.
func superuserGrants(lines []string) bool {
	var privs []string
	for _, g := range lines {
		privList, rest, ok := strings.Cut(g, " ON ")
		if !ok || !strings.HasPrefix(strings.ToUpper(privList), "GRANT ") {
			continue // granted role: GRANT `role`@`%` TO …
		}
		object, _, _ := strings.Cut(strings.TrimSpace(rest), " ")
		if object != "*.*" {
			continue
		}
		for _, p := range strings.Split(privList[len("GRANT "):], ",") {
			p = strings.ToUpper(strings.Join(strings.Fields(p), " "))
			if p == "ALL" || p == "ALL PRIVILEGES" {
				return true
			}
			privs = append(privs, p)
		}
		if strings.Contains(strings.ToUpper(rest), " WITH GRANT OPTION") {
			privs = append(privs, "GRANT OPTION")
		}
	}
	return hasAll(privs)
}

// connectError explains a connection failure: a refusal of the PAM proxy (or
// of the server) keeps its message.
func connectError(err error) error {
	var myErr *mysql.MySQLError
	if errors.As(err, &myErr) {
		return i18n.Errorf("mysql.connection_refused", myErr.Message)
	}
	return i18n.Errorf("mysql.cannot_connect", err)
}

// Close disconnects a tab (pools and consoles).
func (m *Manager) Close(tabID string) { m.tabs.Remove(tabID) }

// CloseAll disconnects every tab.
func (m *Manager) CloseAll() { m.tabs.CloseAll() }

// poolOf returns the pool of a database of a tab; "" is the default database
// of the tab.
func (m *Manager) poolOf(tabID, db string) (*sql.DB, error) {
	t, err := m.tabs.Get(tabID)
	if err != nil {
		return nil, err
	}
	return t.pool(db)
}

// ---------------------------------------------------------------- quoting

// QuoteIdent quotes an identifier with backticks.
func QuoteIdent(name string) string { return "`" + strings.ReplaceAll(name, "`", "``") + "`" }

// qualify is db.name, both quoted.
func qualify(db, name string) string {
	if db == "" {
		return QuoteIdent(name)
	}
	return QuoteIdent(db) + "." + QuoteIdent(name)
}

// noBackslashEscapes reports NO_BACKSLASH_ESCAPES in a sql_mode value.
func noBackslashEscapes(mode string) bool {
	for _, m := range strings.Split(mode, ",") {
		if strings.EqualFold(strings.TrimSpace(m), "NO_BACKSLASH_ESCAPES") {
			return true
		}
	}
	return false
}

// noBackslash tells the sql_mode of a tab (false for an unknown tab).
func (m *Manager) noBackslash(tabID string) bool {
	t, err := m.tabs.Get(tabID)
	return err == nil && t.noBackslash
}

// quoteString is a string literal for the sql_mode of the server: backslashes
// escaped in the default mode, kept as they are with NO_BACKSLASH_ESCAPES
// (doubling them would change the value: a password would become another
// one). The data editor sends its values as parameters.
func quoteString(s string, noBackslash bool) string {
	if noBackslash {
		return "'" + strings.ReplaceAll(s, "'", "''") + "'"
	}
	return "'" + strings.NewReplacer(`\`, `\\`, "'", "''", "\x00", `\0`).Replace(s) + "'"
}

// literal is the SQL literal of a cell value (string, nil, JSON number or
// boolean: sqldb.FormatValue).
func literal(v interface{}, noBackslash bool) string {
	if b, ok := v.([]byte); ok {
		return hexLiteral(b) // binary column (decodeBinary)
	}
	if s, ok := sqldb.FormatValue(v, true); ok {
		return quoteString(s, noBackslash)
	}
	return "NULL"
}

// account is 'user'@'host'.
func account(user, host string, noBackslash bool) string {
	if host == "" {
		host = "%"
	}
	return quoteString(user, noBackslash) + "@" + quoteString(host, noBackslash)
}
