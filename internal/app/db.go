package app

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/launch"
	"privsock/internal/netproxy"
	"privsock/internal/oracle"
	"privsock/internal/pam"
	"privsock/internal/sqldb"
	"privsock/internal/sshterm"
)

// Database tabs: PostgreSQL, MySQL / MariaDB and Oracle through the PAM database
// proxy (explorer, SQL consoles, data editors, administration) and the
// command-line client (psql, mysql, sqlplus / SQLcl) in a terminal. The
// engines have the same API (internal/sqldb types): each tab remembers its
// engine.

// dbEngine is a database engine of the tabs (internal/pg, internal/mysql,
// internal/oracle).
type dbEngine interface {
	Open(tabID string, p sqldb.ConnParams) (sqldb.ServerInfo, error)
	Close(tabID string)
	CloseAll()
	Databases(tabID string) ([]sqldb.Database, error)
	Schemas(tabID, db string) ([]sqldb.Schema, error)
	Objects(tabID, db, schema string) (sqldb.SchemaObjects, error)
	TableDetails(tabID, db, schema, table string) (sqldb.TableDetails, error)
	Roles(tabID string) ([]sqldb.Role, error)
	DDL(tabID, db, kind, schema, name string) (string, error)
	Completion(tabID, db string) (sqldb.Completion, error)
	Query(ctx context.Context, tabID, consoleID, db, sql string, maxRows int) (sqldb.QueryResult, error)
	Cancel(tabID, consoleID string)
	SetAutoCommit(tabID, consoleID string, auto bool) error
	Commit(tabID, consoleID string) (sqldb.QueryResult, error)
	Rollback(tabID, consoleID string) (sqldb.QueryResult, error)
	CloseConsole(tabID, consoleID string)
	TableData(tabID, db, schema, table string, req sqldb.DataRequest) (sqldb.TableData, error)
	ApplyChanges(tabID, db, schema, table string, changes []sqldb.RowChange, dryRun bool) (string, error)
	BuildSQL(tabID string, op sqldb.Operation) (string, error)
	Exec(tabID, db, sql string) (sqldb.QueryResult, error)
}

// dbTabs remembers the engine of each database tab, its server information
// and the snapshot of its interface state while it moves between windows.
type dbTabs struct {
	mu     sync.Mutex
	tabs   map[string]dbEngine
	infos  map[string]sqldb.ServerInfo
	states map[string]string
}

// dbOpen reports whether a database tab is connected.
func (a *App) dbOpen(tabID string) bool {
	a.dbs.mu.Lock()
	defer a.dbs.mu.Unlock()
	return a.dbs.tabs[tabID] != nil
}

// db returns the engine of a tab (PostgreSQL when unknown: the calls then
// fail with "not connected").
func (a *App) db(tabID string) dbEngine {
	a.dbs.mu.Lock()
	defer a.dbs.mu.Unlock()
	if e := a.dbs.tabs[tabID]; e != nil {
		return e
	}
	return a.pg
}

// closeAllDB disconnects every database tab.
func (a *App) closeAllDB() {
	a.pg.CloseAll()
	a.my.CloseAll()
	a.ora.CloseAll()
	a.dbs.mu.Lock()
	a.dbs.tabs = map[string]dbEngine{}
	a.dbs.infos = map[string]sqldb.ServerInfo{}
	a.dbs.states = map[string]string{}
	a.dbs.mu.Unlock()
}

// DevDBConnection is the connection of the development mode: PRIVSOCK_DB_DEV
// holds libpq-style parameters of a local server (see tools/devpg; with
// "dialect=mysql" a MySQL server, see tools/devmysql; with "dialect=oracle"
// an Oracle server, "service=" its service name), opened without the PAM
// proxy nor login.
const DevDBConnection = "dev:local"

// devDBParams returns the dialect and the parameters of the development server.
func devDBParams(db string) (string, sqldb.ConnParams) {
	dialect := sqldb.DialectPostgres
	p := sqldb.ConnParams{SSLMode: "disable"}
	for _, kv := range strings.Fields(os.Getenv("PRIVSOCK_DB_DEV")) {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "dialect":
			dialect = v
		case "host":
			p.Host = v
		case "port":
			p.Port, _ = strconv.Atoi(v)
		case "user":
			p.User = v
		case "password":
			p.Password = v
		case "dbname", "service":
			p.Database = v
		case "sslmode":
			p.SSLMode = v
		}
	}
	if p.Port == 0 {
		p.Port = map[string]int{sqldb.DialectMySQL: 3306, sqldb.DialectOracle: 1521}[dialect]
		if p.Port == 0 {
			p.Port = 5432
		}
	}
	if p.Database == "" && dialect == sqldb.DialectPostgres {
		p.Database = "postgres"
	}
	if db != "" {
		p.Database = db
	}
	return dialect, p
}

// dbCredentialSource gives the MFA caching credentials of the database
// proxy: a *pam.Client (a fake in the tests).
type dbCredentialSource interface {
	MFACachingDBPassword() (string, error)
	MFACachingOracleWallet() (*pam.OracleWallet, error)
	MFACachingOracleWalletFiles() (map[string][]byte, error)
}

// dbCredentials returns the credential source of a tenant's client.
var dbCredentials = func(c *pam.Client) dbCredentialSource { return c }

// dbTarget is a resolved database target, without its credentials.
type dbTarget struct {
	dialect string           // sqldb.DialectPostgres, DialectMySQL or DialectOracle
	params  sqldb.ConnParams // proxy endpoint, user, database, Oracle target: no token nor certificate
	creds   dbCredentialSource
	// creds is nil for the development server, whose password is in params.
}

// password returns the password of a PostgreSQL or MySQL target: a fresh
// MFA caching token (DPA-DB) through the proxy, the configured one on the
// development server.
func (t dbTarget) password() (string, error) {
	if t.creds == nil {
		return t.params.Password, nil
	}
	token, err := t.creds.MFACachingDBPassword()
	if err != nil {
		return "", i18n.Errorf("db.database_mfa_caching_token", err)
	}
	return token, nil
}

// resolveDBTarget resolves the proxy endpoint of a database target (its
// dialect: PostgreSQL, MySQL or Oracle) and its user, without asking for
// credentials: the database tab and the command-line clients each ask for
// the ones they need.
func (a *App) resolveDBTarget(connectionID, db string) (dbTarget, error) {
	if connectionID == DevDBConnection && os.Getenv("PRIVSOCK_DB_DEV") != "" {
		dialect, p := devDBParams(db)
		return dbTarget{dialect: dialect, params: p}, nil
	}
	c, err := a.findConnection(connectionID)
	if err != nil {
		return dbTarget{}, err
	}
	if !isDBProtocol(c.Protocol) {
		return dbTarget{}, i18n.Errorf("common.unsupported_protocol", c.Protocol)
	}
	// Oracle: a service name is needed (checked before asking for a token).
	if c.Protocol == protoOracle && a.dbService(c) == "" {
		return dbTarget{}, i18n.Error("oracle.service_required")
	}
	client, claims, err := a.session(c)
	if err != nil {
		return dbTarget{}, err
	}
	s := a.store.Settings()
	t := dbTarget{creds: dbCredentials(client)}
	p := sqldb.ConnParams{SSLMode: s.DBSSLMode}
	switch c.Protocol {
	case protoOracle:
		// The proxy authenticates the user by the MFA caching certificate of
		// the short-lived wallet (mutual TLS, external authentication: no
		// user, no password; it resets TLS connections without one) and
		// finds the target in the service name, "[<account>@]<address>@<service>",
		// as in the client configuration the platform generates.
		t.dialect = sqldb.DialectOracle
		p.Database, p.Target = a.dbService(c), launch.OracleTarget(c.TargetUser, c.Address)
		p.Host, p.Port = launch.OracleProxy(claims.Subdomain, claims.PlatformDomain), launch.OracleProxyPort
	case protoMySQL:
		// No default database: the explorer lists them all.
		t.dialect = sqldb.DialectMySQL
		p.User, p.Database = dbUser(claims, c), db
		p.Host, p.Port = launch.MySQLProxy(claims.Subdomain, claims.PlatformDomain), launch.MySQLProxyPort
	default:
		t.dialect = sqldb.DialectPostgres
		p.User, p.Database = dbUser(claims, c), db
		if p.Database == "" {
			p.Database = s.DBDefaultDatabase
		}
		if p.Database == "" {
			p.Database = "postgres"
		}
		p.Host, p.Port = launch.DBProxy(claims.Subdomain, claims.PlatformDomain), launch.DBProxyPort
	}
	t.params = p
	return t, nil
}

// dbParams resolves the connection of a database tab with its credentials:
// a fresh MFA caching token (DPA-DB) for PostgreSQL and MySQL, the PEM form
// of the MFA caching wallet for Oracle.
func (a *App) dbParams(connectionID, db string) (string, sqldb.ConnParams, error) {
	t, err := a.resolveDBTarget(connectionID, db)
	if err != nil {
		return "", sqldb.ConnParams{}, err
	}
	p := t.params
	if t.creds == nil {
		return t.dialect, p, nil
	}
	if t.dialect == sqldb.DialectOracle {
		wallet, err := t.creds.MFACachingOracleWallet()
		if err != nil {
			return "", sqldb.ConnParams{}, err
		}
		p.ClientCert, p.ExtraCAs = &wallet.Certificate, wallet.CAs
		if oracle.Tracing() {
			a.traceOracleWallet(wallet)
		}
		return t.dialect, p, nil
	}
	if p.Password, err = t.password(); err != nil {
		return "", sqldb.ConnParams{}, err
	}
	return t.dialect, p, nil
}

// traceOracleWallet writes the wallet certificates to the diagnostic log
// (subjects, issuers and expiry only).
func (a *App) traceOracleWallet(w *pam.OracleWallet) {
	if leaf := w.Certificate.Leaf; leaf != nil {
		a.dbTrace("oracle wallet: client %q issued by %q, valid until %s", leaf.Subject.String(), leaf.Issuer.String(), leaf.NotAfter.Format(time.RFC3339))
	}
	for _, c := range w.CAs {
		a.dbTrace("oracle wallet: certificate %q issued by %q", c.Subject.String(), c.Issuer.String())
	}
}

// dbService is the Oracle service name of a connection: chosen for it, or
// the local entry's.
func (a *App) dbService(c Connection) string {
	if s := a.store.DBService(c.ID); s != "" {
		return s
	}
	return c.Service
}

// DBTargetInfo tells the database tab what it connects to before it does.
type DBTargetInfo struct {
	Protocol string `json:"protocol"` // postgres, mysql, oracle
	Service  string `json:"service"`  // Oracle: the service name ("" = to ask)
}

// DBTarget describes the target of a database tab (Oracle: its service name,
// asked when unknown).
func (a *App) DBTarget(connectionID string) (DBTargetInfo, error) {
	if connectionID == DevDBConnection && os.Getenv("PRIVSOCK_DB_DEV") != "" {
		dialect, p := devDBParams("")
		return DBTargetInfo{Protocol: dialect, Service: p.Database}, nil
	}
	c, err := a.findConnection(connectionID)
	if err != nil {
		return DBTargetInfo{}, err
	}
	info := DBTargetInfo{Protocol: c.Protocol}
	if c.Protocol == protoOracle {
		info.Service = a.dbService(c)
	}
	return info, nil
}

// SetDBService remembers the Oracle service name of a connection.
func (a *App) SetDBService(connectionID, service string) error {
	return a.store.SetDBService(connectionID, strings.TrimSpace(service))
}

// DBOpen connects a database tab to a PostgreSQL, MySQL or Oracle target.
// Stages: credentials (database token or Oracle wallet), gateway (the
// proxy), session (proxy reached: TCP and TLS up, the login runs;
// PostgreSQL and Oracle only), done.
func (a *App) DBOpen(tabID, connectionID string) (info sqldb.ServerInfo, err error) {
	st := a.stages(tabID, connectionID)
	defer func() { st.fail(err) }()
	op := a.beginOpen(tabID)
	defer a.endOpen(op)
	st.stage(stageCredentials)
	dialect, p, err := a.dbParams(connectionID, "")
	if err != nil {
		return sqldb.ServerInfo{}, err
	}
	st.stage(stageGateway)
	p.OnStage = st.dbStage
	var e dbEngine = a.pg
	switch dialect {
	case sqldb.DialectMySQL:
		e = a.my
	case sqldb.DialectOracle:
		e = a.ora
	}
	if a.openClosed(op) {
		return sqldb.ServerInfo{}, errTabClosed()
	}
	info, err = e.Open(tabID, p)
	if err != nil {
		return info, err
	}
	kept := a.keepOpened(op, func() {
		a.dbs.mu.Lock()
		a.dbs.tabs[tabID] = e
		a.dbs.infos[tabID] = info
		a.dbs.mu.Unlock()
	})
	if !kept {
		// Closed while connecting: DBClose did not know the engine yet.
		e.Close(tabID)
		return sqldb.ServerInfo{}, errTabClosed()
	}
	st.stage(stageDone)
	return info, nil
}

// DBClose disconnects a database tab (its consoles included), closes its
// detached window and forgets its interface snapshot. A tab still
// connecting is disconnected once connected (DBOpen).
func (a *App) DBClose(tabID string) {
	a.markClosed(tabID)
	a.attach(tabID)
	a.db(tabID).Close(tabID)
	a.dbs.mu.Lock()
	delete(a.dbs.tabs, tabID)
	delete(a.dbs.infos, tabID)
	delete(a.dbs.states, tabID)
	a.dbs.mu.Unlock()
}

// DBInfo returns the server information of a connected database tab: a
// window showing the tab (detached, or the main window again) attaches to
// the engine tab without connecting again.
func (a *App) DBInfo(tabID string) (sqldb.ServerInfo, error) {
	a.dbs.mu.Lock()
	defer a.dbs.mu.Unlock()
	info, ok := a.dbs.infos[tabID]
	if !ok || a.dbs.tabs[tabID] == nil {
		return sqldb.ServerInfo{}, i18n.Error("db.database_connection_closed")
	}
	return info, nil
}

// maxDBTabState bounds a database tab snapshot (console texts included).
const maxDBTabState = 16 << 20

// DBTabStateSet keeps the snapshot of a database tab's interface (inner
// tabs, console texts and IDs, selected database, explorer state: plain
// JSON written by the interface) while the tab moves between windows; ""
// forgets it. In memory only, dropped when the tab closes (DBClose).
func (a *App) DBTabStateSet(tabID, state string) error {
	if len(state) > maxDBTabState {
		return i18n.Error("db.tab_state_too_large")
	}
	a.dbs.mu.Lock()
	defer a.dbs.mu.Unlock()
	if state == "" {
		delete(a.dbs.states, tabID)
	} else {
		a.dbs.states[tabID] = state
	}
	return nil
}

// DBTabStateGet returns the snapshot of a database tab ("" when none).
func (a *App) DBTabStateGet(tabID string) string {
	a.dbs.mu.Lock()
	defer a.dbs.mu.Unlock()
	return a.dbs.states[tabID]
}

// DBOpenCLI asks the main window to open the command-line client of a
// database tab's target on a database (from a detached window: the
// terminal tabs live in the main window).
func (a *App) DBOpenCLI(tabID, db string) { a.emit("db:open-cli", tabID, db) }

// DBDatabases lists the databases of the server.
func (a *App) DBDatabases(tabID string) ([]sqldb.Database, error) {
	return a.db(tabID).Databases(tabID)
}

// DBSchemas lists the schemas of a database (MySQL: the database itself).
func (a *App) DBSchemas(tabID, db string) ([]sqldb.Schema, error) {
	return a.db(tabID).Schemas(tabID, db)
}

// DBObjects lists the objects of a schema.
func (a *App) DBObjects(tabID, db, schema string) (sqldb.SchemaObjects, error) {
	return a.db(tabID).Objects(tabID, db, schema)
}

// DBTableDetails describes a relation.
func (a *App) DBTableDetails(tabID, db, schema, table string) (sqldb.TableDetails, error) {
	return a.db(tabID).TableDetails(tabID, db, schema, table)
}

// DBRoles lists the roles (MySQL: accounts) of the server.
func (a *App) DBRoles(tabID string) ([]sqldb.Role, error) { return a.db(tabID).Roles(tabID) }

// DBDDL returns the SQL definition of an object.
func (a *App) DBDDL(tabID, db, kind, schema, name string) (string, error) {
	return a.db(tabID).DDL(tabID, db, kind, schema, name)
}

// DBCompletion returns the metadata of the SQL editor completion.
func (a *App) DBCompletion(tabID, db string) (sqldb.Completion, error) {
	return a.db(tabID).Completion(tabID, db)
}

// DBQuery runs a script in a console.
func (a *App) DBQuery(tabID, consoleID, db, sql string) (sqldb.QueryResult, error) {
	maxRows := a.store.Settings().DBMaxRows
	if maxRows <= 0 {
		maxRows = 500
	}
	return a.db(tabID).Query(context.Background(), tabID, consoleID, db, sql, maxRows)
}

// DBCancel cancels the statement running in a console.
func (a *App) DBCancel(tabID, consoleID string) { a.db(tabID).Cancel(tabID, consoleID) }

// DBSetAutoCommit switches a console between auto-commit and manual transactions.
func (a *App) DBSetAutoCommit(tabID, consoleID string, auto bool) error {
	return a.db(tabID).SetAutoCommit(tabID, consoleID, auto)
}

// DBCommit commits the transaction of a console.
func (a *App) DBCommit(tabID, consoleID string) (sqldb.QueryResult, error) {
	return a.db(tabID).Commit(tabID, consoleID)
}

// DBRollback rolls back the transaction of a console.
func (a *App) DBRollback(tabID, consoleID string) (sqldb.QueryResult, error) {
	return a.db(tabID).Rollback(tabID, consoleID)
}

// DBCloseConsole closes the connection of a console.
func (a *App) DBCloseConsole(tabID, consoleID string) { a.db(tabID).CloseConsole(tabID, consoleID) }

// DBTableData returns a page of a relation.
func (a *App) DBTableData(tabID, db, schema, table string, req sqldb.DataRequest) (sqldb.TableData, error) {
	return a.db(tabID).TableData(tabID, db, schema, table, req)
}

// DBApplyChanges saves the editions of a data editor (or previews their SQL).
func (a *App) DBApplyChanges(tabID, db, schema, table string, changes []sqldb.RowChange, dryRun bool) (string, error) {
	return a.db(tabID).ApplyChanges(tabID, db, schema, table, changes, dryRun)
}

// DBBuildSQL turns an administration operation into SQL, for review.
func (a *App) DBBuildSQL(tabID string, op sqldb.Operation) (string, error) {
	return a.db(tabID).BuildSQL(tabID, op)
}

// DBExec runs administration SQL in auto-commit.
func (a *App) DBExec(tabID, db, sql string) (sqldb.QueryResult, error) {
	return a.db(tabID).Exec(tabID, db, sql)
}

// DBPsqlStart opens the command-line client of the target in a terminal tab:
// psql (PostgreSQL), mysql (MySQL / MariaDB) or sqlplus / SQLcl (Oracle), on
// a database. The token goes through the environment (PGPASSWORD,
// MYSQL_PWD), never on the command line; Oracle uses the auto-login wallet.
// Output and input use the terminal API (SSHWrite, SSHResize, SSHClose).
func (a *App) DBPsqlStart(tabID, connectionID, db string, cols, rows int) error {
	op := a.beginOpen(tabID)
	defer a.endOpen(op)
	cmd, err := a.dbCLICommand(connectionID, db)
	if err != nil {
		return err
	}
	if a.openClosed(op) {
		// The tab closed while the credentials came.
		if cmd.Cleanup != nil {
			cmd.Cleanup()
		}
		return errTabClosed()
	}
	err = a.ssh.Open(tabID, sshterm.Params{Cols: cols, Rows: rows, Command: cmd})
	if err != nil {
		if cmd.Cleanup != nil {
			cmd.Cleanup()
		}
		return err
	}
	if a.openClosed(op) {
		a.ssh.Close(tabID) // runs cmd.Cleanup
		return errTabClosed()
	}
	a.emit("sessions:changed")
	return nil
}

// dbCLICommand builds the command-line client of a database target, asking
// only for the credentials it needs.
func (a *App) dbCLICommand(connectionID, db string) (*sshterm.Command, error) {
	t, err := a.resolveDBTarget(connectionID, db)
	if err != nil {
		return nil, err
	}
	s := a.store.Settings()
	switch t.dialect {
	case sqldb.DialectOracle:
		return oracleCLICommand(s.OraclePath, t)
	case sqldb.DialectMySQL:
		client := s.MySQLPath
		if client == "" {
			client = "mysql"
		}
		password, err := t.password()
		if err != nil {
			return nil, err
		}
		p := t.params
		if p.Port == 0 {
			p.Port = launch.MySQLProxyPort
		}
		o := launch.MySQLOptions{Port: p.Port, SSLMode: p.SSLMode, Database: p.Database}
		host := p.Host
		fwd, err := cliForwarder(p.Host, p.Port)
		if err != nil {
			return nil, err
		}
		if fwd != nil {
			// The client cannot go through a proxy: to a local forwarder,
			// whose address cannot match the proxy's certificate (verified
			// against the authorities only).
			host, o.Port, o.Forwarded = "127.0.0.1", fwd.Port(), true
		}
		args := launch.MySQLCommand(client, host, p.User, o)
		return &sshterm.Command{Path: client, Args: args[1:], Env: []string{"MYSQL_PWD=" + password}, Cleanup: fwd.cleanup()}, nil
	}
	psql := s.PsqlPath
	if psql == "" {
		psql = "psql"
	}
	password, err := t.password()
	if err != nil {
		return nil, err
	}
	p := t.params
	if p.Port == 0 {
		p.Port = launch.DBProxyPort
	}
	sslmode, env := psqlTLS(p.SSLMode)
	hostaddr := ""
	fwd, err := cliForwarder(p.Host, p.Port)
	if err != nil {
		return nil, err
	}
	if fwd != nil {
		// psql cannot go through a proxy: to a local forwarder (hostaddr),
		// the certificate still checked against the proxy's name (host).
		hostaddr, p.Port = " hostaddr=127.0.0.1", fwd.Port()
	}
	conninfo := fmt.Sprintf("host=%s%s port=%s user=%s dbname=%s sslmode=%s application_name=privsock",
		p.Host, hostaddr, strconv.Itoa(p.Port), pgQuote(p.User), pgQuote(p.Database), sslmode)
	return &sshterm.Command{Path: psql, Args: []string{conninfo}, Env: append([]string{"PGPASSWORD=" + password}, env...),
		Cleanup: fwd.cleanup()}, nil
}

// cliForward is the local forwarder of a command-line client to a proxied
// target, for its session.
type cliForward struct{ f *netproxy.Forwarder }

// cliForwarder starts a local forwarder to host:port when the connection
// goes through a network proxy (nil when it goes directly). A variable for
// the tests.
var cliForwarder = func(host string, port int) (*cliForward, error) {
	if netproxy.RouteFor(host, port).Direct() {
		return nil, nil
	}
	f, err := netproxy.Forward(net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	return &cliForward{f}, nil
}

// Port is the forwarder's local port.
func (c *cliForward) Port() int { return c.f.Port() }

// cleanup stops the forwarder when the session ends (nil without one).
func (c *cliForward) cleanup() func() {
	if c == nil {
		return nil
	}
	return c.f.Close
}

// psqlTLS returns the psql sslmode of a TLS setting ("" = verify-full) and
// its environment: with verify-full the proxy's public certificate is
// checked against the system authorities (psql 16 or later).
func psqlTLS(mode string) (string, []string) {
	if mode == "" {
		mode = "verify-full"
	}
	if mode == "verify-full" {
		return mode, []string{"PGSSLROOTCERT=system"}
	}
	return mode, nil
}

// oracleCLICommand builds the sqlplus (or SQLcl, a client path ending with
// "sql") command line of an Oracle target. Through the proxy: the auto-login
// wallet in a private temporary folder (TNS_ADMIN, removed with the
// session), with a tnsnames.ora alias of the proxy; the wallet authenticates
// the user ("/"). On a development server: user and password, the password
// typed at the prompt (sqlplus reads no password variable), TCP or TCPS.
func oracleCLICommand(client string, t dbTarget) (*sshterm.Command, error) {
	if client == "" {
		client = "sqlplus"
	}
	login := func(connect string) []string {
		if strings.HasSuffix(client, "sql") { // SQLcl has no -L
			return []string{connect}
		}
		return []string{"-L", connect}
	}
	p := t.params
	if t.creds == nil {
		scheme := "tcps"
		if p.SSLMode == "disable" {
			scheme = "tcp"
		}
		connect := launch.OracleConnect(scheme, p.Host, p.Port, p.User, p.Database)
		return &sshterm.Command{Path: client, Args: login(connect), Prompt: "assword:", Answer: p.Password}, nil
	}
	files, err := t.creds.MFACachingOracleWalletFiles()
	if err != nil {
		return nil, err
	}
	descriptor := launch.OracleDescriptor(p.Host, p.Port, launch.OracleService(p.Target, p.Database), oracleProxy(p.Host, p.Port))
	dir, err := writeOracleWallet(files, descriptor, p.SSLMode != "require")
	if err != nil {
		return nil, err
	}
	var once sync.Once
	return &sshterm.Command{Path: client, Args: login("/@" + oracleAlias), Env: []string{"TNS_ADMIN=" + dir},
		Cleanup: func() { once.Do(func() { _ = os.RemoveAll(dir) }) }}, nil
}

// oracleProxy is the HTTP proxy of an Oracle client's connection to the
// proxy (the local relay, which routes it; "" when it goes directly): the
// Oracle clients tunnel TCPS through an HTTP proxy themselves (HTTPS_PROXY of
// the descriptor's address).
func oracleProxy(host string, port int) string {
	if netproxy.RouteFor(host, port).Direct() {
		return ""
	}
	return relayAddr()
}

// oracleAlias is the tnsnames.ora alias of the proxy for the Oracle clients.
const oracleAlias = "PRIVSOCK"

// writeOracleWallet writes the auto-login wallet of the Oracle clients to a
// private temporary folder, with the sqlnet.ora that uses it (client
// certificate, and the proxy's certificate name checked when verify) and a
// tnsnames.ora with the descriptor of the proxy (oracleAlias).
func writeOracleWallet(files map[string][]byte, descriptor string, verify bool) (string, error) {
	dir, err := os.MkdirTemp("", "privsock-oracle-*")
	if err != nil {
		return "", err
	}
	_ = os.Chmod(dir, 0o700)
	for name, data := range files {
		// Plain file names only: ours replace sqlnet.ora / tnsnames.ora, and
		// "", ".", "..", a path or a reserved Windows name would name the
		// folder, leave it or a device.
		if name == "sqlnet.ora" || name == "tnsnames.ora" || name == "." || !filepath.IsLocal(name) || strings.ContainsAny(name, `/\`) {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
	}
	match := "FALSE"
	if verify {
		match = "TRUE"
	}
	sqlnet := fmt.Sprintf("WALLET_LOCATION = (SOURCE = (METHOD = FILE) (METHOD_DATA = (DIRECTORY = \"%s\")))\n"+
		"SSL_CLIENT_AUTHENTICATION = TRUE\nSSL_SERVER_DN_MATCH = %s\n", dir, match)
	if err := os.WriteFile(filepath.Join(dir, "sqlnet.ora"), []byte(sqlnet), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "tnsnames.ora"), []byte(oracleAlias+" = "+descriptor+"\n"), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

// pgQuote quotes a libpq connection string value.
func pgQuote(v string) string {
	out := []byte{'\''}
	for i := 0; i < len(v); i++ {
		if v[i] == '\'' || v[i] == '\\' {
			out = append(out, '\\')
		}
		out = append(out, v[i])
	}
	return string(append(out, '\''))
}
