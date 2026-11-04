package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"privsock/internal/i18n"
	"privsock/internal/launch"
	"privsock/internal/sqldb"
	"privsock/internal/sshterm"
)

// Database tabs: PostgreSQL and MySQL / MariaDB through the PAM database
// proxy (explorer, SQL consoles, data editors, administration) and the
// command-line client (psql, mysql) in a terminal. Both engines have the same
// API (internal/sqldb types): each tab remembers its engine.

// dbEngine is a database engine of the tabs (internal/pg, internal/mysql).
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

// dbTabs remembers the engine of each database tab.
type dbTabs struct {
	mu   sync.Mutex
	tabs map[string]dbEngine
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
	a.dbs.mu.Lock()
	a.dbs.tabs = map[string]dbEngine{}
	a.dbs.mu.Unlock()
}

// DevDBConnection is the connection of the development mode: PRIVSOCK_DB_DEV
// holds libpq-style parameters of a local server (see tools/devpg; with
// "dialect=mysql" a MySQL server, see tools/devmysql), opened without the PAM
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
		case "dbname":
			p.Database = v
		case "sslmode":
			p.SSLMode = v
		}
	}
	if p.Port == 0 {
		p.Port = map[string]int{sqldb.DialectMySQL: 3306}[dialect]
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

// dbParams resolves the proxy connection of a database target (its dialect:
// "postgres" or "mysql"), with a fresh MFA caching token (DPA-DB).
func (a *App) dbParams(connectionID, db string) (string, sqldb.ConnParams, error) {
	if connectionID == DevDBConnection && os.Getenv("PRIVSOCK_DB_DEV") != "" {
		dialect, p := devDBParams(db)
		return dialect, p, nil
	}
	c, err := a.findConnection(connectionID)
	if err != nil {
		return "", sqldb.ConnParams{}, err
	}
	if c.Protocol != "postgres" && c.Protocol != "mysql" {
		return "", sqldb.ConnParams{}, i18n.Errorf("common.unsupported_protocol", c.Protocol)
	}
	client, err := a.clientFor(c)
	if err != nil {
		return "", sqldb.ConnParams{}, err
	}
	claims, err := client.Claims()
	if err != nil {
		return "", sqldb.ConnParams{}, err
	}
	token, err := client.MFACachingDBPassword()
	if err != nil {
		return "", sqldb.ConnParams{}, i18n.Errorf("db.database_mfa_caching_token", err)
	}
	s := a.store.Settings()
	p := sqldb.ConnParams{
		User:     launch.DBConnectionUser(claims.UniqueName, claims.Subdomain, c.TargetUser, c.Address, c.NetworkName),
		Password: token,
		Database: db,
		SSLMode:  s.DBSSLMode,
	}
	if c.Protocol == "mysql" {
		// No default database: the explorer lists them all.
		p.Host, p.Port = launch.MySQLProxy(claims.Subdomain, claims.PlatformDomain), launch.MySQLProxyPort
		return sqldb.DialectMySQL, p, nil
	}
	if p.Database == "" {
		p.Database = s.DBDefaultDatabase
	}
	if p.Database == "" {
		p.Database = "postgres"
	}
	p.Host, p.Port = launch.DBProxy(claims.Subdomain, claims.PlatformDomain), launch.DBProxyPort
	return sqldb.DialectPostgres, p, nil
}

// DBOpen connects a database tab to a PostgreSQL or MySQL target.
func (a *App) DBOpen(tabID, connectionID string) (sqldb.ServerInfo, error) {
	dialect, p, err := a.dbParams(connectionID, "")
	if err != nil {
		return sqldb.ServerInfo{}, err
	}
	var e dbEngine = a.pg
	if dialect == sqldb.DialectMySQL {
		e = a.my
	}
	info, err := e.Open(tabID, p)
	if err != nil {
		return info, err
	}
	a.dbs.mu.Lock()
	a.dbs.tabs[tabID] = e
	a.dbs.mu.Unlock()
	return info, nil
}

// DBClose disconnects a database tab.
func (a *App) DBClose(tabID string) {
	a.db(tabID).Close(tabID)
	a.dbs.mu.Lock()
	delete(a.dbs.tabs, tabID)
	a.dbs.mu.Unlock()
}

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
// psql (PostgreSQL) or mysql (MySQL / MariaDB), on a database. The token
// goes through the environment (PGPASSWORD, MYSQL_PWD), never on the command
// line. Output and input use the terminal API (SSHWrite, SSHResize, SSHClose).
func (a *App) DBPsqlStart(tabID, connectionID, db string, cols, rows int) error {
	dialect, p, err := a.dbParams(connectionID, db)
	if err != nil {
		return err
	}
	s := a.store.Settings()
	var cmd *sshterm.Command
	if dialect == sqldb.DialectMySQL {
		client := s.MySQLPath
		if client == "" {
			client = "mysql"
		}
		args := launch.MySQLCommand(client, p.Host, p.User, p.Database)[1:]
		if p.Port != launch.MySQLProxyPort {
			args[1] = "--port=" + strconv.Itoa(p.Port)
		}
		switch p.SSLMode {
		case "require":
			args[4] = "--ssl-mode=REQUIRED"
		case "disable":
			args = append(args[:3], args[5:]...) // no TLS: no clear text password either
		}
		cmd = &sshterm.Command{Path: client, Args: args, Env: []string{"MYSQL_PWD=" + p.Password}}
	} else {
		psql := s.PsqlPath
		if psql == "" {
			psql = "psql"
		}
		sslmode := p.SSLMode
		if sslmode == "" {
			sslmode = "verify-full"
		}
		if p.Port == 0 {
			p.Port = launch.DBProxyPort
		}
		conninfo := fmt.Sprintf("host=%s port=%s user=%s dbname=%s sslmode=%s application_name=privsock",
			p.Host, strconv.Itoa(p.Port), pgQuote(p.User), pgQuote(p.Database), sslmode)
		env := []string{"PGPASSWORD=" + p.Password}
		if sslmode == "verify-full" {
			// The proxy has a public certificate: the system roots verify it.
			env = append(env, "PGSSLROOTCERT=system")
		}
		cmd = &sshterm.Command{Path: psql, Args: []string{conninfo}, Env: env}
	}
	err = a.ssh.Open(tabID, sshterm.Params{Cols: cols, Rows: rows, Command: cmd})
	if err == nil {
		a.emit("sessions:changed")
	}
	return err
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
