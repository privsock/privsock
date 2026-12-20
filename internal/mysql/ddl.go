package mysql

import (
	"context"
	"database/sql"
	"strings"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// DDL returns the SQL definition of an object: kind is database, table, view,
// function, procedure, trigger, index (schema = database, name = table.index
// or the index with the table in schema "db.table") or role (name =
// user@host). The definitions come from the server (SHOW CREATE …).
func (m *Manager) DDL(tabID, db, kind, schema, name string) (string, error) {
	if schema == "" {
		schema = db
	}
	// On a connection to the object's database (some servers need it for
	// SHOW CREATE VIEW / TRIGGER).
	pool, err := m.poolOf(tabID, schema)
	if err != nil {
		return "", err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	// Routines come as "name(arguments)" from the tree.
	if i := strings.IndexByte(name, '('); i > 0 && (kind == "function" || kind == "procedure") {
		name = name[:i]
	}
	switch kind {
	case "database":
		return showCreate(ctx, pool, "SHOW CREATE DATABASE "+QuoteIdent(name), 1)
	case "table":
		return showCreate(ctx, pool, "SHOW CREATE TABLE "+qualify(schema, name), 1)
	case "view":
		return showCreate(ctx, pool, "SHOW CREATE VIEW "+qualify(schema, name), 1)
	case "function":
		return showCreate(ctx, pool, "SHOW CREATE FUNCTION "+qualify(schema, name), 2)
	case "procedure":
		return showCreate(ctx, pool, "SHOW CREATE PROCEDURE "+qualify(schema, name), 2)
	case "trigger":
		return showCreate(ctx, pool, "SHOW CREATE TRIGGER "+qualify(schema, name), 2)
	case "index":
		table, index, ok := strings.Cut(name, ".")
		if !ok {
			return "", i18n.Errorf("mysql.object_not_found", name)
		}
		d, err := tableDetails(ctx, pool, schema, table, m.noBackslash(tabID))
		if err != nil {
			return "", err
		}
		for _, ix := range d.Indexes {
			if ix.Name == index {
				return ix.Definition + ";\n", nil
			}
		}
		return "", i18n.Errorf("mysql.object_not_found", name)
	case "role":
		user, host := splitAccount(name)
		acct := account(user, host, m.noBackslash(tabID))
		def, err := showCreate(ctx, pool, "SHOW CREATE USER "+acct, 0)
		if err != nil {
			def = "CREATE USER " + acct + ";\n"
		}
		var grants []string
		// SHOW GRANTS FOR another account needs privileges: the definition
		// without its grants then.
		_ = queryRows(ctx, pool, "SHOW GRANTS FOR "+acct, nil, func(c []sql.NullString) { grants = append(grants, c[0].String+";") })
		if len(grants) > 0 {
			def += strings.Join(grants, "\n") + "\n"
		}
		return def, nil
	}
	return "", i18n.Errorf("mysql.operation_not_supported", kind)
}

// showCreate returns column col of a SHOW CREATE statement, ending with ";".
func showCreate(ctx context.Context, pool *sql.DB, query string, col int) (string, error) {
	var def string
	err := queryRows(ctx, pool, query, nil, func(c []sql.NullString) {
		if col < len(c) {
			def = c[col].String
		}
	})
	if err != nil {
		return "", metaError(err)
	}
	if def == "" {
		return "", i18n.Error("mysql.definition_not_available")
	}
	return strings.TrimRight(def, "; \n") + ";\n", nil
}

// splitAccount splits "user@host" (the last @: user names of the PAM proxy
// accounts may contain one).
func splitAccount(name string) (string, string) {
	i := strings.LastIndexByte(name, '@')
	if i < 0 {
		return name, "%"
	}
	return name[:i], name[i+1:]
}
