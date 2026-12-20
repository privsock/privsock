package mysql

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/go-sql-driver/mysql"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// systemDatabases are listed last and marked as system.
var systemDatabases = map[string]bool{"information_schema": true, "mysql": true, "performance_schema": true, "sys": true}

// queryRows runs a metadata query and calls fn for each row, scanned into
// nullable strings.
func queryRows(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, query string, args []any, fn func(cols []sql.NullString)) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	names, _ := rows.Columns()
	vals := make([]sql.NullString, len(names))
	ptrs := make([]any, len(names))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		fn(vals)
	}
	return rows.Err()
}

// Databases lists the databases of the server (system ones included, last).
func (m *Manager) Databases(tabID string) ([]sqldb.Database, error) {
	pool, err := m.poolOf(tabID, "")
	if err != nil {
		return nil, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	out := []sqldb.Database{}
	err = queryRows(ctx, pool, `SELECT SCHEMA_NAME, DEFAULT_CHARACTER_SET_NAME, DEFAULT_COLLATION_NAME FROM information_schema.SCHEMATA`, nil,
		func(c []sql.NullString) {
			out = append(out, sqldb.Database{Name: c[0].String, Encoding: c[1].String, Collation: c[2].String, SizeBytes: -1, AllowConn: true})
		})
	if err != nil {
		return nil, metaError(err)
	}
	// Sizes, when the server computes them (best effort: without them the
	// sizes are shown as unknown, not wrong).
	sizes := map[string]int64{}
	_ = queryRows(ctx, pool, `SELECT TABLE_SCHEMA, SUM(COALESCE(DATA_LENGTH, 0) + COALESCE(INDEX_LENGTH, 0)) FROM information_schema.TABLES GROUP BY TABLE_SCHEMA`, nil,
		func(c []sql.NullString) { sizes[c[0].String] = sqldb.Atoi64(c[1].String) })
	for i := range out {
		if n, ok := sizes[out[i].Name]; ok {
			out[i].SizeBytes = n
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		si, sj := systemDatabases[out[i].Name], systemDatabases[out[j].Name]
		if si != sj {
			return !si
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Schemas returns the database itself: MySQL has no schemas inside a
// database (the interface does not show that level).
func (m *Manager) Schemas(tabID, db string) ([]sqldb.Schema, error) {
	if _, err := m.tabs.Get(tabID); err != nil {
		return nil, err
	}
	return []sqldb.Schema{{Name: db, System: systemDatabases[db]}}, nil
}

// Objects lists the tables, views and routines of a database (schema is the
// database).
func (m *Manager) Objects(tabID, db, schema string) (sqldb.SchemaObjects, error) {
	if schema == "" {
		schema = db
	}
	pool, err := m.poolOf(tabID, "")
	if err != nil {
		return sqldb.SchemaObjects{}, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	out := sqldb.SchemaObjects{Relations: []sqldb.Relation{}, Routines: []sqldb.Routine{}, Types: []string{}}
	err = queryRows(ctx, pool, `SELECT TABLE_NAME, TABLE_TYPE, TABLE_COMMENT, TABLE_ROWS, COALESCE(DATA_LENGTH, 0) + COALESCE(INDEX_LENGTH, 0)
		FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? ORDER BY TABLE_NAME`, []any{schema},
		func(c []sql.NullString) {
			r := sqldb.Relation{Name: c[0].String, Kind: "table", RowEstimate: -1, SizeBytes: -1}
			if strings.Contains(strings.ToUpper(c[1].String), "VIEW") {
				r.Kind = "view"
			} else {
				r.Comment = c[2].String
				if c[3].Valid {
					r.RowEstimate = sqldb.Atoi64(c[3].String)
				}
				if c[4].Valid {
					r.SizeBytes = sqldb.Atoi64(c[4].String)
				}
			}
			out.Relations = append(out.Relations, r)
		})
	if err != nil {
		return sqldb.SchemaObjects{}, metaError(err)
	}
	args := map[string]string{}
	err = queryRows(ctx, pool, `SELECT SPECIFIC_NAME, PARAMETER_MODE, PARAMETER_NAME, DTD_IDENTIFIER FROM information_schema.PARAMETERS
		WHERE SPECIFIC_SCHEMA = ? AND ORDINAL_POSITION > 0 ORDER BY SPECIFIC_NAME, ORDINAL_POSITION`, []any{schema},
		func(c []sql.NullString) {
			a := strings.TrimSpace(c[1].String + " " + c[2].String + " " + c[3].String)
			if args[c[0].String] != "" {
				a = args[c[0].String] + ", " + a
			}
			args[c[0].String] = a
		})
	if err != nil {
		return sqldb.SchemaObjects{}, metaError(err)
	}
	err = queryRows(ctx, pool, `SELECT ROUTINE_NAME, ROUTINE_TYPE, DTD_IDENTIFIER, ROUTINE_COMMENT, DEFINER
		FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = ? ORDER BY ROUTINE_NAME`, []any{schema},
		func(c []sql.NullString) {
			kind := strings.ToLower(c[1].String)
			r := sqldb.Routine{Name: c[0].String, Kind: kind, Arguments: args[c[0].String], Language: "sql", Owner: c[4].String, Comment: c[3].String}
			if kind == "function" {
				r.Returns = c[2].String
			}
			out.Routines = append(out.Routines, r)
		})
	if err != nil {
		return sqldb.SchemaObjects{}, metaError(err)
	}
	return out, nil
}

// TableDetails describes a table or view (schema is the database).
func (m *Manager) TableDetails(tabID, db, schema, table string) (sqldb.TableDetails, error) {
	if schema == "" {
		schema = db
	}
	pool, err := m.poolOf(tabID, "")
	if err != nil {
		return sqldb.TableDetails{}, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	return tableDetails(ctx, pool, schema, table, m.noBackslash(tabID))
}

func tableDetails(ctx context.Context, pool *sql.DB, schema, table string, noBackslash bool) (sqldb.TableDetails, error) {
	d := sqldb.TableDetails{Schema: schema, Name: table, Columns: []sqldb.Column{}, Constraints: []sqldb.Constraint{}, Indexes: []sqldb.Index{}, Triggers: []sqldb.Trigger{}, PrimaryKey: []string{}}
	found := false
	err := queryRows(ctx, pool, `SELECT TABLE_TYPE, TABLE_COMMENT FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?`,
		[]any{schema, table}, func(c []sql.NullString) {
			found = true
			d.Kind = "table"
			if strings.Contains(strings.ToUpper(c[0].String), "VIEW") {
				d.Kind = "view"
			} else {
				d.Comment = c[1].String
			}
		})
	if err != nil {
		return d, metaError(err)
	}
	if !found {
		return d, i18n.Errorf("mysql.table_not_found", schema, table)
	}
	pri, err := tableColumns(ctx, pool, &d, noBackslash)
	if err != nil {
		return d, err
	}
	if err := tableIndexes(ctx, pool, &d, pri); err != nil {
		return d, err
	}
	if err := tableConstraints(ctx, pool, &d); err != nil {
		return d, err
	}
	if err := tableTriggers(ctx, pool, &d); err != nil {
		return d, err
	}
	return d, nil
}

// tableColumns reads the columns of a table; it returns the columns with
// COLUMN_KEY = 'PRI' (the primary key, or the unique NOT NULL index MySQL
// promotes to it).
func tableColumns(ctx context.Context, pool *sql.DB, d *sqldb.TableDetails, noBackslash bool) ([]string, error) {
	schema, table := d.Schema, d.Name
	var pri []string // COLUMN_KEY = 'PRI': the primary key, or the unique NOT NULL index standing for it
	err := queryRows(ctx, pool, `SELECT COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE, COLUMN_DEFAULT, EXTRA, COLUMN_COMMENT, ORDINAL_POSITION, COLUMN_KEY
		FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? ORDER BY ORDINAL_POSITION`,
		[]any{schema, table}, func(c []sql.NullString) {
			col := sqldb.Column{Name: c[0].String, Type: c[1].String, Nullable: strings.EqualFold(c[2].String, "YES"), Comment: c[5].String, Position: int(sqldb.Atoi64(c[6].String))}
			extra := strings.ToLower(c[4].String)
			if c[3].Valid {
				col.Default = defaultExpr(c[3].String, col.Type, extra, noBackslash)
			}
			if strings.Contains(extra, "auto_increment") {
				col.Identity = "auto_increment"
			}
			// VIRTUAL / STORED (PERSISTENT) GENERATED; DEFAULT_GENERATED only
			// says that the default is an expression (MySQL 8).
			col.Generated = strings.Contains(strings.ReplaceAll(extra, "default_generated", ""), "generated")
			d.Columns = append(d.Columns, col)
			if strings.EqualFold(c[7].String, "PRI") {
				pri = append(pri, col.Name)
			}
		})
	if err != nil {
		return nil, metaError(err)
	}
	return pri, nil
}

// tableIndexes reads the indexes (SHOW INDEX lists them in order, PRIMARY
// included) with the primary key and unique constraints they stand for; pri
// is the primary key when there is no PRIMARY index.
func tableIndexes(ctx context.Context, pool *sql.DB, d *sqldb.TableDetails, pri []string) error {
	schema, table := d.Schema, d.Name
	byName := map[string]*sqldb.Index{}
	var order []string
	err := queryRows(ctx, pool, "SHOW INDEX FROM "+qualify(schema, table), nil, func(c []sql.NullString) {
		// Table, Non_unique, Key_name, Seq_in_index, Column_name, …, Index_type (10), …, Expression (14, MySQL 8)
		name := c[2].String
		ix := byName[name]
		if ix == nil {
			ix = &sqldb.Index{Name: name, Unique: c[1].String == "0", Primary: name == "PRIMARY", Columns: []string{}}
			if len(c) > 10 {
				ix.Method = strings.ToLower(c[10].String)
			}
			byName[name] = ix
			order = append(order, name)
		}
		col := c[4].String
		if !c[4].Valid && len(c) > 14 && c[14].Valid {
			col = "(" + c[14].String + ")"
		}
		ix.Columns = append(ix.Columns, col)
	})
	if err != nil {
		return metaError(err)
	}
	for _, n := range order {
		ix := byName[n]
		ix.Definition = indexDefinition(schema, table, *ix)
		d.Indexes = append(d.Indexes, *ix)
		switch {
		case ix.Primary:
			d.PrimaryKey = ix.Columns
			d.Constraints = append(d.Constraints, sqldb.Constraint{Name: "PRIMARY", Kind: "primary", Columns: ix.Columns, Definition: "PRIMARY KEY (" + sqldb.QuoteList(ix.Columns, QuoteIdent) + ")", RefColumns: []string{}})
		case ix.Unique:
			d.Constraints = append(d.Constraints, sqldb.Constraint{Name: ix.Name, Kind: "unique", Columns: ix.Columns, Definition: "UNIQUE (" + sqldb.QuoteList(ix.Columns, QuoteIdent) + ")", RefColumns: []string{}})
		}
	}
	if len(d.PrimaryKey) == 0 && len(pri) > 0 {
		d.PrimaryKey = pri
	}
	return nil
}

// tableConstraints reads the foreign keys and the check constraints.
func tableConstraints(ctx context.Context, pool *sql.DB, d *sqldb.TableDetails) error {
	schema, table := d.Schema, d.Name
	// Foreign keys.
	fks := map[string]*sqldb.Constraint{}
	var fkOrder []string
	err := queryRows(ctx, pool, `SELECT CONSTRAINT_NAME, COLUMN_NAME, REFERENCED_TABLE_SCHEMA, REFERENCED_TABLE_NAME, REFERENCED_COLUMN_NAME
		FROM information_schema.KEY_COLUMN_USAGE
		WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND REFERENCED_TABLE_NAME IS NOT NULL
		ORDER BY CONSTRAINT_NAME, ORDINAL_POSITION`, []any{schema, table}, func(c []sql.NullString) {
		fk := fks[c[0].String]
		if fk == nil {
			fk = &sqldb.Constraint{Name: c[0].String, Kind: "foreign", Columns: []string{}, RefSchema: c[2].String, RefTable: c[3].String, RefColumns: []string{}}
			fks[c[0].String] = fk
			fkOrder = append(fkOrder, c[0].String)
		}
		fk.Columns = append(fk.Columns, c[1].String)
		fk.RefColumns = append(fk.RefColumns, c[4].String)
	})
	if err != nil {
		return metaError(err)
	}
	for _, n := range fkOrder {
		fk := fks[n]
		ref := QuoteIdent(fk.RefTable)
		if fk.RefSchema != "" && fk.RefSchema != schema {
			ref = qualify(fk.RefSchema, fk.RefTable)
		}
		fk.Definition = "FOREIGN KEY (" + sqldb.QuoteList(fk.Columns, QuoteIdent) + ") REFERENCES " + ref + " (" + sqldb.QuoteList(fk.RefColumns, QuoteIdent) + ")"
		d.Constraints = append(d.Constraints, *fk)
	}

	// Check constraints (MySQL 8.0.16+, MariaDB 10.2+): older servers have no
	// CHECK_CONSTRAINTS view (and no check constraints), hence no error.
	_ = queryRows(ctx, pool, `SELECT cc.CONSTRAINT_NAME, cc.CHECK_CLAUSE FROM information_schema.CHECK_CONSTRAINTS cc
		JOIN information_schema.TABLE_CONSTRAINTS tc ON tc.CONSTRAINT_SCHEMA = cc.CONSTRAINT_SCHEMA AND tc.CONSTRAINT_NAME = cc.CONSTRAINT_NAME
		WHERE tc.TABLE_SCHEMA = ? AND tc.TABLE_NAME = ? AND tc.CONSTRAINT_TYPE = 'CHECK'`, []any{schema, table}, func(c []sql.NullString) {
		d.Constraints = append(d.Constraints, sqldb.Constraint{Name: c[0].String, Kind: "check", Columns: []string{}, Definition: "CHECK (" + c[1].String + ")", RefColumns: []string{}})
	})
	return nil
}

// tableTriggers reads the triggers.
func tableTriggers(ctx context.Context, pool *sql.DB, d *sqldb.TableDetails) error {
	schema, table := d.Schema, d.Name
	err := queryRows(ctx, pool, `SELECT TRIGGER_NAME, ACTION_TIMING, EVENT_MANIPULATION, ACTION_STATEMENT FROM information_schema.TRIGGERS
		WHERE EVENT_OBJECT_SCHEMA = ? AND EVENT_OBJECT_TABLE = ? ORDER BY ACTION_ORDER`, []any{schema, table}, func(c []sql.NullString) {
		d.Triggers = append(d.Triggers, sqldb.Trigger{Name: c[0].String, Enabled: true,
			Definition: "CREATE TRIGGER " + QuoteIdent(c[0].String) + " " + c[1].String + " " + c[2].String + " ON " + QuoteIdent(table) + " FOR EACH ROW " + c[3].String})
	})
	if err != nil {
		return metaError(err)
	}
	return nil
}

// defaultExpr writes COLUMN_DEFAULT as an SQL expression: MySQL gives the
// raw value of a literal default ("x" for DEFAULT 'x') and the expression
// otherwise (MariaDB already quotes literals).
func defaultExpr(v, typ, extra string, noBackslash bool) string {
	upper := strings.ToUpper(v)
	switch {
	case strings.Contains(extra, "default_generated"), strings.HasPrefix(v, "'"), upper == "NULL":
		return v
	case strings.HasPrefix(upper, "CURRENT_TIMESTAMP"), strings.HasPrefix(upper, "NOW("):
		return v
	}
	t := strings.ToLower(typ)
	numeric := strings.Contains(t, "int") || strings.HasPrefix(t, "decimal") || strings.HasPrefix(t, "float") ||
		strings.HasPrefix(t, "double") || strings.HasPrefix(t, "bit") || strings.HasPrefix(t, "year")
	if numeric && v != "" {
		return v
	}
	return quoteString(v, noBackslash)
}

func indexDefinition(schema, table string, ix sqldb.Index) string {
	if ix.Primary {
		return "ALTER TABLE " + qualify(schema, table) + " ADD PRIMARY KEY (" + sqldb.QuoteList(ix.Columns, QuoteIdent) + ")"
	}
	kw := "CREATE INDEX "
	if ix.Unique {
		kw = "CREATE UNIQUE INDEX "
	}
	def := kw + QuoteIdent(ix.Name) + " ON " + qualify(schema, table) + " (" + sqldb.QuoteList(ix.Columns, QuoteIdent) + ")"
	if m := strings.ToUpper(ix.Method); m == "HASH" || m == "BTREE" {
		def += " USING " + m
	}
	return def
}

// Roles lists the accounts of the server ('user'@'host') with their global
// privileges and granted roles (MySQL 8). Needs read access to mysql.user;
// otherwise the accounts seen by information_schema.USER_PRIVILEGES.
func (m *Manager) Roles(tabID string) ([]sqldb.Role, error) {
	pool, err := m.poolOf(tabID, "")
	if err != nil {
		return nil, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	return rolesOf(ctx, pool)
}

func rolesOf(ctx context.Context, pool *sql.DB) ([]sqldb.Role, error) {
	accounts := map[string]*sqldb.Role{}
	var order []string
	add := func(user, host string) *sqldb.Role {
		key := user + "@" + host
		if r := accounts[key]; r != nil {
			return r
		}
		r := &sqldb.Role{Name: user, Host: host, Login: true, Inherit: true, ConnLimit: -1, Privileges: []string{}, MemberOf: []string{}, Members: []string{},
			System: strings.HasPrefix(user, "mysql.") || user == "mariadb.sys"}
		accounts[key] = r
		order = append(order, key)
		return r
	}
	// mysql.user and mysql.role_edges are readable by administrators only
	// (and role_edges is MySQL 8's, account_locked MySQL 5.7's): without
	// them, the accounts information_schema shows.
	if err := queryRows(ctx, pool, `SELECT User, Host FROM mysql.user`, nil, func(c []sql.NullString) { add(c[0].String, c[1].String) }); err == nil {
		_ = queryRows(ctx, pool, `SELECT User, Host, account_locked FROM mysql.user`, nil, func(c []sql.NullString) {
			if r := accounts[c[0].String+"@"+c[1].String]; r != nil && strings.EqualFold(c[2].String, "Y") {
				r.Login = false
			}
		})
	}
	err := queryRows(ctx, pool, `SELECT GRANTEE, PRIVILEGE_TYPE FROM information_schema.USER_PRIVILEGES`, nil, func(c []sql.NullString) {
		user, host := parseGrantee(c[0].String)
		r := add(user, host)
		p := strings.ToUpper(c[1].String)
		if p != "USAGE" {
			r.Privileges = append(r.Privileges, p)
		}
	})
	if err != nil {
		return nil, metaError(err)
	}
	// MySQL 8 roles granted to accounts.
	_ = queryRows(ctx, pool, `SELECT FROM_USER, FROM_HOST, TO_USER, TO_HOST FROM mysql.role_edges`, nil, func(c []sql.NullString) {
		role := add(c[0].String, c[1].String)
		role.IsRole = true
		grantee := add(c[2].String, c[3].String)
		grantee.MemberOf = append(grantee.MemberOf, accountName(c[0].String, c[1].String))
		role.Members = append(role.Members, accountName(c[2].String, c[3].String))
	})
	out := make([]sqldb.Role, 0, len(order))
	for _, k := range order {
		r := accounts[k]
		r.Superuser = hasAll(r.Privileges)
		r.CreateDB = slices.Contains(r.Privileges, "CREATE")
		r.CreateRole = slices.Contains(r.Privileges, "CREATE USER")
		sort.Strings(r.Privileges)
		out = append(out, *r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].System != out[j].System {
			return !out[i].System
		}
		return out[i].Name+"@"+out[i].Host < out[j].Name+"@"+out[j].Host
	})
	return out, nil
}

// accountName is user@host as shown in lists (granted roles).
func accountName(user, host string) string { return user + "@" + host }

// parseGrantee splits "'user'@'host'" (GRANTEE of information_schema) at the
// last @: the user names of the PAM proxy accounts contain some.
func parseGrantee(g string) (string, string) {
	i := strings.LastIndexByte(g, '@')
	if i < 0 {
		return unquoteAccountPart(g), ""
	}
	return unquoteAccountPart(g[:i]), unquoteAccountPart(g[i+1:])
}

// unquoteAccountPart removes the quotes around a user or host name ('x', `x`
// or "x"), the doubled quotes inside it undone.
func unquoteAccountPart(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '`' || s[0] == '"') && s[len(s)-1] == s[0] {
		q := string(s[0])
		return strings.ReplaceAll(s[1:len(s)-1], q+q, q)
	}
	return s
}

// hasAll reports the privileges of an administrator account.
func hasAll(privs []string) bool {
	return slices.Contains(privs, "SUPER") || (slices.Contains(privs, "CREATE USER") && slices.Contains(privs, "GRANT OPTION") && slices.Contains(privs, "CREATE") && slices.Contains(privs, "DROP"))
}

// Completion returns the databases, and the columns of the tables of db
// (as "table" and "db.table").
func (m *Manager) Completion(tabID, db string) (sqldb.Completion, error) {
	pool, err := m.poolOf(tabID, "")
	if err != nil {
		return sqldb.Completion{}, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	out := sqldb.Completion{Schemas: []string{}, Tables: map[string][]string{}}
	err = queryRows(ctx, pool, `SELECT SCHEMA_NAME FROM information_schema.SCHEMATA ORDER BY SCHEMA_NAME`, nil, func(c []sql.NullString) {
		out.Schemas = append(out.Schemas, c[0].String)
	})
	if err != nil {
		return sqldb.Completion{}, metaError(err)
	}
	if db == "" {
		return out, nil
	}
	err = queryRows(ctx, pool, `SELECT TABLE_NAME, COLUMN_NAME FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ? ORDER BY TABLE_NAME, ORDINAL_POSITION`,
		[]any{db}, func(c []sql.NullString) {
			out.Tables[c[0].String] = append(out.Tables[c[0].String], c[1].String)
			out.Tables[db+"."+c[0].String] = append(out.Tables[db+"."+c[0].String], c[1].String)
		})
	if err != nil {
		return sqldb.Completion{}, metaError(err)
	}
	return out, nil
}

// metaError reports an error of a metadata query.
func metaError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return i18n.Error("db.statement_timeout")
	}
	if q := toQueryError(err); q != nil {
		return i18n.Errorf("mysql.server_error", q.Message)
	}
	if isConnError(err) {
		return i18n.Errorf("mysql.connection_lost", err)
	}
	// Neither the server nor the network: a request the driver refused
	// (e.g. arguments of a statement), not a lost connection.
	return i18n.Errorf("mysql.request_failed", err)
}

// isConnError tells a network or connection failure (the connection is gone).
func isConnError(err error) bool {
	return sqldb.IsConnError(err) || errors.Is(err, mysql.ErrInvalidConn)
}
