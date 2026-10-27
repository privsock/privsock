package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"pam-desktop-manager/internal/i18n"
	"pam-desktop-manager/internal/launch"
	"pam-desktop-manager/internal/pg"
	"pam-desktop-manager/internal/sshterm"
)

// Database tabs: PostgreSQL through the PAM database proxy (explorer, SQL
// consoles, data editors, administration) and psql in a terminal (CLI).

// DevDBConnection is the connection of the development mode: PAM_DB_DEV
// holds libpq parameters of a local server (see tools/devpg), opened without
// the PAM proxy nor login.
const DevDBConnection = "dev:local"

func devDBParams(db string) (pg.ConnParams, error) {
	p := pg.ConnParams{Port: 5432, SSLMode: "disable", Database: "postgres"}
	for _, kv := range strings.Fields(os.Getenv("PAM_DB_DEV")) {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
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
	if db != "" {
		p.Database = db
	}
	return p, nil
}

// dbParams resolves the proxy connection of a database target, with a fresh
// MFA caching token (DPA-DB).
func (a *App) dbParams(connectionID, db string) (pg.ConnParams, error) {
	if connectionID == DevDBConnection && os.Getenv("PAM_DB_DEV") != "" {
		return devDBParams(db)
	}
	c, err := a.findConnection(connectionID)
	if err != nil {
		return pg.ConnParams{}, err
	}
	if c.Protocol != "postgres" {
		return pg.ConnParams{}, i18n.Errorf("protocole non supporté : %s", c.Protocol)
	}
	client, err := a.currentClient()
	if err != nil {
		return pg.ConnParams{}, err
	}
	claims, err := client.Claims()
	if err != nil {
		return pg.ConnParams{}, err
	}
	token, err := client.MFACachingDBPassword()
	if err != nil {
		return pg.ConnParams{}, i18n.Errorf("jeton MFA caching de base de données indisponible : %w", err)
	}
	s := a.store.Settings()
	if db == "" {
		db = s.DBDefaultDatabase
	}
	if db == "" {
		db = "postgres"
	}
	return pg.ConnParams{
		Host:     launch.DBProxy(claims.Subdomain, claims.PlatformDomain),
		Port:     launch.DBProxyPort,
		User:     launch.DBConnectionUser(claims.UniqueName, claims.Subdomain, c.TargetUser, c.Address, c.NetworkName),
		Password: token,
		Database: db,
		SSLMode:  s.DBSSLMode,
	}, nil
}

// DBOpen connects a database tab to a PostgreSQL target.
func (a *App) DBOpen(tabID, connectionID string) (pg.ServerInfo, error) {
	p, err := a.dbParams(connectionID, "")
	if err != nil {
		return pg.ServerInfo{}, err
	}
	return a.pg.Open(tabID, p)
}

// DBClose disconnects a database tab.
func (a *App) DBClose(tabID string) { a.pg.Close(tabID) }

// DBDatabases lists the databases of the server.
func (a *App) DBDatabases(tabID string) ([]pg.Database, error) { return a.pg.Databases(tabID) }

// DBSchemas lists the schemas of a database.
func (a *App) DBSchemas(tabID, db string) ([]pg.Schema, error) { return a.pg.Schemas(tabID, db) }

// DBObjects lists the objects of a schema.
func (a *App) DBObjects(tabID, db, schema string) (pg.SchemaObjects, error) {
	return a.pg.Objects(tabID, db, schema)
}

// DBTableDetails describes a relation.
func (a *App) DBTableDetails(tabID, db, schema, table string) (pg.TableDetails, error) {
	return a.pg.TableDetails(tabID, db, schema, table)
}

// DBRoles lists the roles of the server.
func (a *App) DBRoles(tabID string) ([]pg.Role, error) { return a.pg.Roles(tabID) }

// DBDDL returns the SQL definition of an object.
func (a *App) DBDDL(tabID, db, kind, schema, name string) (string, error) {
	return a.pg.DDL(tabID, db, kind, schema, name)
}

// DBCompletion returns the metadata of the SQL editor completion.
func (a *App) DBCompletion(tabID, db string) (pg.Completion, error) {
	return a.pg.Completion(tabID, db)
}

// DBQuery runs a script in a console.
func (a *App) DBQuery(tabID, consoleID, db, sql string) (pg.QueryResult, error) {
	maxRows := a.store.Settings().DBMaxRows
	if maxRows <= 0 {
		maxRows = 500
	}
	return a.pg.Query(context.Background(), tabID, consoleID, db, sql, maxRows)
}

// DBCancel cancels the statement running in a console.
func (a *App) DBCancel(tabID, consoleID string) { a.pg.Cancel(tabID, consoleID) }

// DBSetAutoCommit switches a console between auto-commit and manual transactions.
func (a *App) DBSetAutoCommit(tabID, consoleID string, auto bool) error {
	return a.pg.SetAutoCommit(tabID, consoleID, auto)
}

// DBCommit commits the transaction of a console.
func (a *App) DBCommit(tabID, consoleID string) (pg.QueryResult, error) {
	return a.pg.Commit(tabID, consoleID)
}

// DBRollback rolls back the transaction of a console.
func (a *App) DBRollback(tabID, consoleID string) (pg.QueryResult, error) {
	return a.pg.Rollback(tabID, consoleID)
}

// DBCloseConsole closes the connection of a console.
func (a *App) DBCloseConsole(tabID, consoleID string) { a.pg.CloseConsole(tabID, consoleID) }

// DBTableData returns a page of a relation.
func (a *App) DBTableData(tabID, db, schema, table string, req pg.DataRequest) (pg.TableData, error) {
	return a.pg.TableData(tabID, db, schema, table, req)
}

// DBApplyChanges saves the editions of a data editor (or previews their SQL).
func (a *App) DBApplyChanges(tabID, db, schema, table string, changes []pg.RowChange, dryRun bool) (string, error) {
	return a.pg.ApplyChanges(tabID, db, schema, table, changes, dryRun)
}

// DBBuildSQL turns an administration operation into SQL, for review.
func (a *App) DBBuildSQL(tabID string, op pg.Operation) (string, error) {
	return a.pg.BuildSQL(tabID, op)
}

// DBExec runs administration SQL in auto-commit.
func (a *App) DBExec(tabID, db, sql string) (pg.QueryResult, error) { return a.pg.Exec(tabID, db, sql) }

// DBPsqlStart opens psql in a terminal tab (CLI) on a database of the target.
// The token goes through PGPASSWORD, never on the command line. Output and
// input use the terminal API (SSHWrite, SSHResize, SSHClose).
func (a *App) DBPsqlStart(tabID, connectionID, db string, cols, rows int) error {
	p, err := a.dbParams(connectionID, db)
	if err != nil {
		return err
	}
	s := a.store.Settings()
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
	conninfo := fmt.Sprintf("host=%s port=%s user=%s dbname=%s sslmode=%s application_name=pam-desktop-manager",
		p.Host, strconv.Itoa(p.Port), pgQuote(p.User), pgQuote(p.Database), sslmode)
	env := []string{"PGPASSWORD=" + p.Password}
	if sslmode == "verify-full" {
		// The proxy has a public certificate: the system roots verify it.
		env = append(env, "PGSSLROOTCERT=system")
	}
	err = a.ssh.Open(tabID, sshterm.Params{
		Cols: cols, Rows: rows,
		Command: &sshterm.Command{Path: psql, Args: []string{conninfo}, Env: env},
	})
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
