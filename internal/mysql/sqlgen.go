package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// BuildSQL turns an administration operation into MySQL SQL, for review
// before it runs (alter_column, alter_role and column comments compare with
// the server). Schema is the database. Operations without MySQL equivalent
// (schemas, sequences, materialized views, renaming a database, database
// owner) are refused.
//
// Fields by kind (besides Kind):
//   - create_database: Name, Encoding (character set), Collation;
//     drop_database: Name.
//   - create_table: Schema, Name, Columns, Comment; drop/rename/truncate_table,
//     drop_view: Schema, Name, NewName.
//   - add_column: Schema, Name (table), Columns[0]; drop/rename_column:
//     Schema, Name, Column, NewName; alter_column: Schema, Name, Column (current
//     name), Columns[0] (new definition: CHANGE when the name differs).
//   - create_index: Schema, Name (table), NewName (index), Unique, Method,
//     IndexColumns; drop_index: Schema, Table, Name (index).
//   - drop_function: Schema, Name ("fname" or "fname(arguments)"), Target
//     "procedure" for a procedure.
//   - create_role: Role (Name, Host, Password, Login = not locked, Superuser,
//     CreateDB, CreateRole, Privileges, MemberOf as user@host); alter_role:
//     Role (new state, compared with the account); drop_role: Name
//     (user@host); rename_role: Name, NewName; grant_role / revoke_role:
//     Target (role, user@host) granted to / revoked from Name.
//   - comment: Target (table, column, function, procedure), Schema, Name (the
//     table for a column), Column, Comment.
func (m *Manager) BuildSQL(tabID string, op sqldb.Operation) (string, error) {
	nb := m.noBackslash(tabID)
	switch op.Kind {
	case "create_index":
		// The interface sends the names of the chosen columns: a column of
		// the table is quoted as a name whatever its characters; anything
		// else stays an expression or a prefix (indexColumn).
		if pool, err := m.poolOf(tabID, ""); err == nil {
			ctx, cancel := sqldb.MetaCtx()
			defer cancel()
			if d, err := tableDetails(ctx, pool, op.Schema, op.Name, nb); err == nil {
				op.IndexColumns = sqldb.QuoteColumns(op.IndexColumns, columnNames(d), QuoteIdent)
			}
		}
	case "alter_column", "alter_role", "comment":
		pool, err := m.poolOf(tabID, "")
		if err != nil {
			return "", err
		}
		ctx, cancel := sqldb.MetaCtx()
		defer cancel()
		switch {
		case op.Kind == "alter_column":
			return alterColumnSQL(ctx, pool, op, nb)
		case op.Kind == "alter_role":
			return alterRoleSQL(ctx, pool, op, nb)
		case op.Target == "column":
			return commentColumnSQL(ctx, pool, op, nb)
		}
	}
	return buildSQL(op, nb)
}

func unsupported(kind string) error { return i18n.Errorf("mysql.operation_not_supported", kind) }

// buildSQL generates the operations that do not need the server, by object
// family (noBackslash: sql_mode of the server, for the string literals).
func buildSQL(op sqldb.Operation, noBackslash bool) (string, error) {
	switch op.Kind {
	case "create_database", "drop_database":
		return databaseSQL(op)
	case "create_table", "drop_table", "drop_view", "rename_table", "truncate_table", "add_column",
		"drop_column", "rename_column":
		return tableSQL(op, noBackslash)
	case "create_index", "drop_index":
		return indexSQL(op)
	case "drop_function":
		return dropFunctionSQL(op)
	case "create_role", "drop_role", "rename_role", "grant_role", "revoke_role":
		return roleSQL(op, noBackslash)
	case "comment":
		return commentOpSQL(op, noBackslash)
	case "rename_database", "alter_database_owner", "create_schema", "drop_schema", "rename_schema",
		"drop_matview", "refresh_matview", "drop_sequence":
		return "", unsupported(op.Kind)
	}
	return "", unknownOperation(op.Kind)
}

func unknownOperation(kind string) error { return i18n.Errorf("db.unknown_operation", kind) }

// databaseSQL generates the operations on databases.
func databaseSQL(op sqldb.Operation) (string, error) {
	name := QuoteIdent(op.Name)
	switch op.Kind {
	case "create_database":
		if err := sqldb.RequireAll(op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		// Character set and collation are names written as is: checked.
		for _, v := range []string{op.Encoding, op.Collation} {
			if v != "" && !reCharsetName.MatchString(v) {
				return "", i18n.Errorf("mysql.invalid_charset_name", v)
			}
		}
		s := "CREATE DATABASE " + name
		if op.Encoding != "" {
			s += "\n    CHARACTER SET " + op.Encoding
		}
		if op.Collation != "" {
			s += "\n    COLLATE " + op.Collation
		}
		return s + ";\n", nil
	case "drop_database":
		if err := sqldb.RequireAll(op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		return "DROP DATABASE " + name + ";\n", nil
	}
	return "", unknownOperation(op.Kind)
}

// tableSQL generates the operations on tables and columns (DROP VIEW too:
// the same form).
func tableSQL(op sqldb.Operation, noBackslash bool) (string, error) {
	qname := qualify(op.Schema, op.Name)
	switch op.Kind {
	case "create_table":
		return createTableSQL(op, noBackslash)
	case "drop_table", "drop_view":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		what := map[string]string{"drop_table": "TABLE", "drop_view": "VIEW"}[op.Kind]
		return "DROP " + what + " " + qname + ";\n", nil
	case "rename_table":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Name, i18n.T("db.field_name"), op.NewName, i18n.T("db.field_new_name")); err != nil {
			return "", err
		}
		return fmt.Sprintf("RENAME TABLE %s TO %s;\n", qname, qualify(op.Schema, op.NewName)), nil
	case "truncate_table":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		return "TRUNCATE TABLE " + qname + ";\n", nil
	case "add_column":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Name, i18n.T("db.field_table")); err != nil {
			return "", err
		}
		if len(op.Columns) == 0 {
			return "", i18n.Error("db.missing_column_definition")
		}
		def, err := columnSQL(op.Columns[0], true, "", "", noBackslash)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s;\n", qname, def), nil
	case "drop_column":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Name, i18n.T("db.field_table"), op.Column, i18n.T("db.field_column")); err != nil {
			return "", err
		}
		return fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s;\n", qname, QuoteIdent(op.Column)), nil
	case "rename_column":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Name, i18n.T("db.field_table"), op.Column, i18n.T("db.field_column"), op.NewName, i18n.T("db.field_new_name")); err != nil {
			return "", err
		}
		return fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s;\n", qname, QuoteIdent(op.Column), QuoteIdent(op.NewName)), nil
	}
	return "", unknownOperation(op.Kind)
}

// indexSQL generates the operations on indexes.
func indexSQL(op sqldb.Operation) (string, error) {
	name := QuoteIdent(op.Name)
	qname := qualify(op.Schema, op.Name)
	switch op.Kind {
	case "create_index":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Name, i18n.T("db.field_table")); err != nil {
			return "", err
		}
		if len(op.IndexColumns) == 0 {
			return "", i18n.Error("db.missing_index_columns")
		}
		cols := make([]string, len(op.IndexColumns))
		for i, c := range op.IndexColumns {
			cols[i] = sqldb.IndexColumn(c, QuoteIdent, "`")
		}
		index := op.NewName
		if index == "" {
			// CREATE INDEX needs a name: idx_<table>_<columns>.
			parts := []string{"idx", op.Name}
			for _, c := range op.IndexColumns {
				parts = append(parts, sqldb.IdentPart(strings.Fields(c + " ")[0]))
			}
			index = strings.Join(parts, "_")
			if len(index) > 64 {
				index = index[:64]
			}
		}
		s := "CREATE "
		if op.Unique {
			s += "UNIQUE "
		}
		s += "INDEX " + QuoteIdent(index) + " ON " + qname + " (" + strings.Join(cols, ", ") + ")"
		if m := strings.ToUpper(op.Method); m == "BTREE" || m == "HASH" {
			s += " USING " + m
		}
		return s + ";\n", nil
	case "drop_index":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Table, i18n.T("db.field_table"), op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		if op.Name == "PRIMARY" {
			return "ALTER TABLE " + qualify(op.Schema, op.Table) + " DROP PRIMARY KEY;\n", nil
		}
		return "DROP INDEX " + name + " ON " + qualify(op.Schema, op.Table) + ";\n", nil
	}
	return "", unknownOperation(op.Kind)
}

// dropFunctionSQL generates DROP FUNCTION / PROCEDURE.
func dropFunctionSQL(op sqldb.Operation) (string, error) {
	if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Name, i18n.T("db.field_name")); err != nil {
		return "", err
	}
	fname := op.Name
	if i := strings.IndexByte(fname, '('); i > 0 {
		fname = fname[:i]
	}
	what := "FUNCTION"
	if op.Target == "procedure" {
		what = "PROCEDURE"
	}
	return "DROP " + what + " " + qualify(op.Schema, fname) + ";\n", nil
}

// roleSQL generates the operations on accounts.
func roleSQL(op sqldb.Operation, noBackslash bool) (string, error) {
	switch op.Kind {
	case "create_role":
		return createRoleSQL(op, noBackslash)
	case "drop_role":
		if err := sqldb.RequireAll(op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		return "DROP USER " + accountOf(op.Name, noBackslash) + ";\n", nil
	case "rename_role":
		if err := sqldb.RequireAll(op.Name, i18n.T("db.field_name"), op.NewName, i18n.T("db.field_new_name")); err != nil {
			return "", err
		}
		_, host := splitAccount(op.Name)
		newName := op.NewName
		if !strings.Contains(newName, "@") {
			newName += "@" + host
		}
		return fmt.Sprintf("RENAME USER %s TO %s;\n", accountOf(op.Name, noBackslash), accountOf(newName, noBackslash)), nil
	case "grant_role":
		if err := sqldb.RequireAll(op.Name, i18n.T("db.field_name"), op.Target, i18n.T("db.field_granted_role")); err != nil {
			return "", err
		}
		return fmt.Sprintf("GRANT %s TO %s;\n", accountOf(op.Target, noBackslash), accountOf(op.Name, noBackslash)), nil
	case "revoke_role":
		if err := sqldb.RequireAll(op.Name, i18n.T("db.field_name"), op.Target, i18n.T("db.field_revoked_role")); err != nil {
			return "", err
		}
		return fmt.Sprintf("REVOKE %s FROM %s;\n", accountOf(op.Target, noBackslash), accountOf(op.Name, noBackslash)), nil
	}
	return "", unknownOperation(op.Kind)
}

// commentOpSQL generates COMMENT of tables and routines (columns need the
// server: commentColumnSQL).
func commentOpSQL(op sqldb.Operation, noBackslash bool) (string, error) {
	qname := qualify(op.Schema, op.Name)
	switch op.Target {
	case "table":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		return fmt.Sprintf("ALTER TABLE %s COMMENT = %s;\n", qname, quoteString(op.Comment, noBackslash)), nil
	case "function", "procedure":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		fname := op.Name
		if i := strings.IndexByte(fname, '('); i > 0 {
			fname = fname[:i]
		}
		return fmt.Sprintf("ALTER %s %s COMMENT %s;\n", strings.ToUpper(op.Target), qualify(op.Schema, fname), quoteString(op.Comment, noBackslash)), nil
	}
	return "", unsupported("comment " + op.Target)
}

// accountOf quotes "user@host" as 'user'@'host'.
func accountOf(name string, noBackslash bool) string {
	user, host := splitAccount(name)
	return account(user, host, noBackslash)
}

// reCharsetName is a character set or collation name.
var reCharsetName = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// columnSQL is a column definition (CREATE TABLE, ADD / MODIFY COLUMN);
// charset follows the type (CHARACTER SET … COLLATE … of the current column),
// extra the default (ON UPDATE, AUTO_INCREMENT, INVISIBLE of the current
// column).
func columnSQL(c sqldb.ColumnDef, inlinePK bool, charset, extra string, noBackslash bool) (string, error) {
	if err := sqldb.RequireAll(c.Name, i18n.T("db.field_column_name"), c.Type, i18n.T("db.field_column_type")); err != nil {
		return "", err
	}
	s := QuoteIdent(c.Name) + " " + strings.TrimSpace(c.Type)
	if charset != "" {
		s += " " + charset
	}
	if !c.Nullable || (inlinePK && c.PrimaryKey) {
		s += " NOT NULL"
	} else {
		s += " NULL"
	}
	if c.Default != "" {
		s += " DEFAULT " + c.Default
	}
	if extra != "" {
		s += " " + extra
	}
	if inlinePK && c.PrimaryKey {
		s += " PRIMARY KEY"
	} else if c.Unique {
		s += " UNIQUE"
	}
	if c.Comment != "" {
		s += " COMMENT " + quoteString(c.Comment, noBackslash)
	}
	return s, nil
}

func createTableSQL(op sqldb.Operation, noBackslash bool) (string, error) {
	if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Name, i18n.T("db.field_name")); err != nil {
		return "", err
	}
	if len(op.Columns) == 0 {
		return "", i18n.Error("db.missing_column_definition")
	}
	var pk []string
	for _, c := range op.Columns {
		if c.PrimaryKey {
			pk = append(pk, c.Name)
		}
	}
	inline := len(pk) == 1
	lines := make([]string, 0, len(op.Columns)+1)
	for _, c := range op.Columns {
		if c.PrimaryKey {
			c.Nullable = false // key columns cannot be NULL
		}
		def, err := columnSQL(c, inline, "", "", noBackslash)
		if err != nil {
			return "", err
		}
		lines = append(lines, "    "+def)
	}
	if len(pk) > 1 {
		lines = append(lines, "    PRIMARY KEY ("+sqldb.QuoteList(pk, QuoteIdent)+")")
	}
	s := "CREATE TABLE " + qualify(op.Schema, op.Name) + " (\n" + strings.Join(lines, ",\n") + "\n)"
	if op.Comment != "" {
		s += " COMMENT = " + quoteString(op.Comment, noBackslash)
	}
	return s + ";\n", nil
}

// columnAttrs are the attributes of a column that MODIFY COLUMN must repeat
// (they are lost otherwise) and Column does not carry.
type columnAttrs struct {
	extra     string // EXTRA: auto_increment, on update …, INVISIBLE, DEFAULT_GENERATED…
	charset   string // CHARACTER_SET_NAME ("" for non-character types)
	collation string // COLLATION_NAME
}

// currentColumn reads a column of a table, with the attributes MODIFY
// COLUMN must repeat.
func currentColumn(ctx context.Context, pool *sql.DB, schema, table, column string, noBackslash bool) (sqldb.Column, columnAttrs, error) {
	d, err := tableDetails(ctx, pool, schema, table, noBackslash)
	if err != nil {
		return sqldb.Column{}, columnAttrs{}, err
	}
	for _, c := range d.Columns {
		if c.Name != column {
			continue
		}
		var a columnAttrs
		err := queryRows(ctx, pool, `SELECT EXTRA, CHARACTER_SET_NAME, COLLATION_NAME FROM information_schema.COLUMNS
			WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND COLUMN_NAME = ?`, []any{schema, table, column}, func(v []sql.NullString) {
			a = columnAttrs{extra: v[0].String, charset: v[1].String, collation: v[2].String}
		})
		if err != nil {
			return sqldb.Column{}, columnAttrs{}, metaError(err)
		}
		return c, a, nil
	}
	return sqldb.Column{}, columnAttrs{}, i18n.Errorf("mysql.object_not_found", table+"."+column)
}

var reOnUpdate = regexp.MustCompile(`(?i)\bon\s+update\s+([a-z_]+(?:\s*\(\s*\d*\s*\))?)`)

// keptAttributes turns the EXTRA of a column into the clauses MODIFY COLUMN
// repeats (ON UPDATE, AUTO_INCREMENT, INVISIBLE); an attribute it does not
// know is refused rather than silently dropped.
func keptAttributes(extra string) (string, error) {
	var out []string
	rest := extra
	if m := reOnUpdate.FindStringSubmatch(rest); m != nil {
		out = append(out, "ON UPDATE "+strings.Join(strings.Fields(m[1]), ""))
		rest = strings.Replace(rest, m[0], " ", 1)
	}
	for _, w := range strings.Fields(strings.ToLower(rest)) {
		switch w {
		case "auto_increment":
			out = append(out, "AUTO_INCREMENT")
		case "invisible":
			out = append(out, "INVISIBLE")
		case "default_generated": // the default is an expression, written as such
		default:
			return "", unsupported("alter_column (" + extra + ")")
		}
	}
	return strings.Join(out, " "), nil
}

// textTypes are the types that take CHARACTER SET / COLLATE.
var textTypes = []string{"char", "varchar", "tinytext", "text", "mediumtext", "longtext", "enum", "set"}

// charsetClause is the CHARACTER SET … COLLATE … to repeat for a column of
// type typ (MODIFY COLUMN converts it to the table's otherwise): "" for a
// non-character type, a column without character set, or a type that names
// its own.
func charsetClause(typ string, a columnAttrs) string {
	t := strings.ToLower(strings.TrimSpace(typ))
	if a.charset == "" || strings.Contains(t, "character set") || strings.Contains(t, "charset") || strings.Contains(t, "collate") ||
		!reCharsetName.MatchString(a.charset) {
		return ""
	}
	base := t
	if i := strings.IndexAny(base, "( "); i >= 0 {
		base = base[:i]
	}
	if !slices.Contains(textTypes, base) {
		return ""
	}
	s := "CHARACTER SET " + a.charset
	if a.collation != "" && reCharsetName.MatchString(a.collation) {
		s += " COLLATE " + a.collation
	}
	return s
}

// alterColumnSQL is MODIFY COLUMN (CHANGE COLUMN to rename) with the full new
// definition, the attributes of the current column kept (character set and
// collation, ON UPDATE, AUTO_INCREMENT, INVISIBLE); no statement when nothing
// changes.
func alterColumnSQL(ctx context.Context, pool *sql.DB, op sqldb.Operation, noBackslash bool) (string, error) {
	if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Name, i18n.T("db.field_table"), op.Column, i18n.T("db.field_column")); err != nil {
		return "", err
	}
	if len(op.Columns) == 0 {
		return "", i18n.Error("db.missing_column_definition")
	}
	cur, attrs, err := currentColumn(ctx, pool, op.Schema, op.Name, op.Column, noBackslash)
	if err != nil {
		return "", err
	}
	if cur.Generated {
		return "", unsupported("alter_column (generated)")
	}
	next := op.Columns[0]
	next.PrimaryKey, next.Unique = false, false // keys are left as they are
	if next.Name == cur.Name && strings.EqualFold(strings.TrimSpace(next.Type), cur.Type) && next.Nullable == cur.Nullable &&
		strings.TrimSpace(next.Default) == strings.TrimSpace(cur.Default) && next.Comment == cur.Comment {
		return sqldb.NoChanges(), nil
	}
	extra, err := keptAttributes(attrs.extra)
	if err != nil {
		return "", err
	}
	def, err := columnSQL(next, false, charsetClause(next.Type, attrs), extra, noBackslash)
	if err != nil {
		return "", err
	}
	if next.Name != op.Column {
		return fmt.Sprintf("ALTER TABLE %s CHANGE COLUMN %s %s;\n", qualify(op.Schema, op.Name), QuoteIdent(op.Column), def), nil
	}
	return fmt.Sprintf("ALTER TABLE %s MODIFY COLUMN %s;\n", qualify(op.Schema, op.Name), def), nil
}

// commentColumnSQL changes the comment of a column: MODIFY COLUMN with its
// current definition.
func commentColumnSQL(ctx context.Context, pool *sql.DB, op sqldb.Operation, noBackslash bool) (string, error) {
	if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_database"), op.Name, i18n.T("db.field_table"), op.Column, i18n.T("db.field_column")); err != nil {
		return "", err
	}
	cur, _, err := currentColumn(ctx, pool, op.Schema, op.Name, op.Column, noBackslash)
	if err != nil {
		return "", err
	}
	return alterColumnSQL(ctx, pool, sqldb.Operation{Schema: op.Schema, Name: op.Name, Column: op.Column, Columns: []sqldb.ColumnDef{{
		Name: cur.Name, Type: cur.Type, Nullable: cur.Nullable, Default: cur.Default, Comment: op.Comment,
	}}}, noBackslash)
}

// privilegesOf lists the global privileges a role definition asks for; a
// name that is not a privilege name is refused (it goes into the GRANT as is).
func privilegesOf(r sqldb.RoleDef) ([]string, error) {
	var p []string
	for _, x := range r.Privileges {
		if strings.TrimSpace(x) == "" {
			continue
		}
		x, err := sqldb.Privilege(x)
		if err != nil {
			return nil, err
		}
		if x != "USAGE" && !slices.Contains(p, x) {
			p = append(p, x)
		}
	}
	if r.CreateDB && !slices.Contains(p, "CREATE") {
		p = append(p, "CREATE")
	}
	if r.CreateRole && !slices.Contains(p, "CREATE USER") {
		p = append(p, "CREATE USER")
	}
	slices.Sort(p)
	return p, nil
}

func createRoleSQL(op sqldb.Operation, noBackslash bool) (string, error) {
	if op.Role == nil {
		return "", i18n.Error("db.missing_role_definition")
	}
	r := *op.Role
	if err := sqldb.RequireAll(r.Name, i18n.T("db.field_name")); err != nil {
		return "", err
	}
	privileges, err := privilegesOf(r)
	if err != nil {
		return "", err
	}
	acct := account(r.Name, r.Host, noBackslash)
	s := "CREATE USER " + acct
	if r.Password != "" {
		s += " IDENTIFIED BY " + quoteString(r.Password, noBackslash)
	}
	if !r.Login {
		s += " ACCOUNT LOCK"
	}
	s += ";\n"
	if r.Superuser {
		s += "GRANT ALL PRIVILEGES ON *.* TO " + acct + " WITH GRANT OPTION;\n"
	} else if len(privileges) > 0 {
		s += "GRANT " + strings.Join(privileges, ", ") + " ON *.* TO " + acct + ";\n"
	}
	for _, role := range r.MemberOf {
		s += "GRANT " + accountOf(role, noBackslash) + " TO " + acct + ";\n"
	}
	return s, nil
}

// alterRoleSQL compares the new state of an account with the server: password,
// lock, global privileges, granted roles.
func alterRoleSQL(ctx context.Context, pool *sql.DB, op sqldb.Operation, noBackslash bool) (string, error) {
	if op.Role == nil {
		return "", i18n.Error("db.missing_role_definition")
	}
	r := *op.Role
	name := r.Name
	host := r.Host
	if op.Name != "" {
		name, host = splitAccount(op.Name)
		if !strings.Contains(op.Name, "@") {
			host = r.Host
		}
	}
	if host == "" {
		host = "%"
	}
	want, err := privilegesOf(r)
	if err != nil {
		return "", err
	}
	roles, err := rolesOf(ctx, pool)
	if err != nil {
		return "", err
	}
	var cur *sqldb.Role
	for i := range roles {
		if roles[i].Name == name && roles[i].Host == host {
			cur = &roles[i]
		}
	}
	if cur == nil {
		return "", i18n.Errorf("mysql.object_not_found", name+"@"+host)
	}
	acct := account(name, host, noBackslash)
	var out []string
	if r.Password != "" {
		out = append(out, "ALTER USER "+acct+" IDENTIFIED BY "+quoteString(r.Password, noBackslash)+";")
	}
	if r.Login != cur.Login {
		lock := "ACCOUNT LOCK"
		if r.Login {
			lock = "ACCOUNT UNLOCK"
		}
		out = append(out, "ALTER USER "+acct+" "+lock+";")
	}
	switch {
	case r.Superuser && !cur.Superuser:
		out = append(out, "GRANT ALL PRIVILEGES ON *.* TO "+acct+" WITH GRANT OPTION;")
	case !r.Superuser && cur.Superuser:
		out = append(out, "REVOKE ALL PRIVILEGES, GRANT OPTION FROM "+acct+";")
		if len(want) > 0 {
			out = append(out, "GRANT "+strings.Join(want, ", ")+" ON *.* TO "+acct+";")
		}
	case !r.Superuser:
		var grant, revoke []string
		for _, p := range want {
			if !slices.Contains(cur.Privileges, p) {
				grant = append(grant, p)
			}
		}
		for _, p := range cur.Privileges {
			if !slices.Contains(want, p) && p != "GRANT OPTION" {
				revoke = append(revoke, p)
			}
		}
		if len(grant) > 0 {
			out = append(out, "GRANT "+strings.Join(grant, ", ")+" ON *.* TO "+acct+";")
		}
		if len(revoke) > 0 {
			out = append(out, "REVOKE "+strings.Join(revoke, ", ")+" ON *.* FROM "+acct+";")
		}
	}
	for _, role := range r.MemberOf {
		if !slices.Contains(cur.MemberOf, role) {
			out = append(out, "GRANT "+accountOf(role, noBackslash)+" TO "+acct+";")
		}
	}
	for _, role := range cur.MemberOf {
		if !slices.Contains(r.MemberOf, role) {
			out = append(out, "REVOKE "+accountOf(role, noBackslash)+" FROM "+acct+";")
		}
	}
	if len(out) == 0 {
		return sqldb.NoChanges(), nil
	}
	return strings.Join(out, "\n") + "\n", nil
}

// columnNames lists the column names of a table.
func columnNames(d sqldb.TableDetails) []string {
	names := make([]string, len(d.Columns))
	for i, c := range d.Columns {
		names[i] = c.Name
	}
	return names
}
