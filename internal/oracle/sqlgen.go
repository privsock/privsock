package oracle

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// BuildSQL turns an administration operation into Oracle SQL, for review
// before it runs (alter_column and alter_role compare with the server).
// Operations without Oracle equivalent from a client (creating, dropping or
// renaming the database, its owner, creating or renaming a schema: a schema
// is a user, created in the role editor) are refused.
//
// Fields by kind (besides Kind):
//   - drop_schema: Name (the user, dropped with its objects: CASCADE).
//   - create_table: Schema, Name, Columns, Comment; drop/rename/truncate_table:
//     Schema, Name, NewName, Cascade (CASCADE CONSTRAINTS).
//   - add_column, drop_column, rename_column, alter_column: as PostgreSQL.
//   - create_index: Schema, Name (table), NewName (index, generated when
//     empty), Unique, IndexColumns; drop_index: Schema, Name (index).
//   - drop_view, drop_matview, refresh_matview, drop_sequence: Schema, Name;
//     drop_function: Schema, Name, Target (function, procedure, package).
//   - create_role: Role (IsRole: CREATE ROLE; otherwise CREATE USER with
//     Password, Login = CREATE SESSION and not locked, Superuser = DBA role,
//     Privileges: system privileges, MemberOf: granted roles); alter_role: Role
//     (new state, compared with the server); drop_role: Name; grant_role /
//     revoke_role: Target granted to / revoked from Name.
//   - comment: Target (table, view, matview, column), Schema, Name, Column.
func (m *Manager) BuildSQL(tabID string, op sqldb.Operation) (string, error) {
	switch op.Kind {
	case "create_index":
		// The interface sends the names of the chosen columns: a column of
		// the table is quoted as a name whatever its characters; anything
		// else stays an expression (indexColumn).
		if pool, err := m.poolOf(tabID); err == nil {
			ctx, cancel := sqldb.MetaCtx()
			defer cancel()
			if d, err := tableDetails(ctx, pool, op.Schema, op.Name); err == nil {
				op.IndexColumns = sqldb.QuoteColumns(op.IndexColumns, columnNames(d), QuoteIdent)
			}
		}
	case "alter_column", "alter_role":
		pool, err := m.poolOf(tabID)
		if err != nil {
			return "", err
		}
		ctx, cancel := sqldb.MetaCtx()
		defer cancel()
		if op.Kind == "alter_column" {
			return alterColumnSQL(ctx, pool, op)
		}
		return alterRoleSQL(ctx, pool, op)
	}
	return buildSQL(op)
}

func unsupported(kind string) error { return i18n.Errorf("oracle.operation_not_supported", kind) }

// buildSQL generates the operations that do not need the server, by object
// family.
func buildSQL(op sqldb.Operation) (string, error) {
	switch op.Kind {
	case "drop_schema":
		if err := sqldb.RequireAll(op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		return "DROP USER " + QuoteIdent(op.Name) + " CASCADE;\n", nil
	case "create_table", "drop_table", "rename_table", "truncate_table", "add_column", "drop_column",
		"rename_column":
		return tableSQL(op)
	case "create_index":
		return createIndexSQL(op)
	case "drop_view", "drop_matview", "drop_sequence", "drop_index", "refresh_matview", "drop_function":
		return objectSQL(op)
	case "create_role", "drop_role", "grant_role", "revoke_role":
		return roleSQL(op)
	case "comment":
		return commentOpSQL(op)
	case "create_database", "drop_database", "rename_database", "alter_database_owner", "create_schema", "rename_schema", "rename_role":
		return "", unsupported(op.Kind)
	}
	return "", unknownOperation(op.Kind)
}

func unknownOperation(kind string) error { return i18n.Errorf("db.unknown_operation", kind) }

// tableSQL generates the operations on tables and columns.
func tableSQL(op sqldb.Operation) (string, error) {
	qname := qualify(op.Schema, op.Name)
	switch op.Kind {
	case "create_table":
		return createTableSQL(op)
	case "drop_table":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		s := "DROP TABLE " + qname
		if op.Cascade {
			s += " CASCADE CONSTRAINTS"
		}
		return s + ";\n", nil
	case "rename_table":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_name"), op.NewName, i18n.T("db.field_new_name")); err != nil {
			return "", err
		}
		return fmt.Sprintf("ALTER TABLE %s RENAME TO %s;\n", qname, QuoteIdent(op.NewName)), nil
	case "truncate_table":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		s := "TRUNCATE TABLE " + qname
		if op.Cascade {
			s += " CASCADE"
		}
		return s + ";\n", nil
	case "add_column":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_table")); err != nil {
			return "", err
		}
		if len(op.Columns) == 0 {
			return "", i18n.Error("db.missing_column_definition")
		}
		c := op.Columns[0]
		def, err := columnSQL(c, true)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("ALTER TABLE %s ADD (%s);\n", qname, def) + commentSQL("COLUMN", qname+"."+QuoteIdent(c.Name), c.Comment), nil
	case "drop_column":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_table"), op.Column, i18n.T("db.field_column")); err != nil {
			return "", err
		}
		s := fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s", qname, QuoteIdent(op.Column))
		if op.Cascade {
			s += " CASCADE CONSTRAINTS"
		}
		return s + ";\n", nil
	case "rename_column":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_table"), op.Column, i18n.T("db.field_column"), op.NewName, i18n.T("db.field_new_name")); err != nil {
			return "", err
		}
		return fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s;\n", qname, QuoteIdent(op.Column), QuoteIdent(op.NewName)), nil
	}
	return "", unknownOperation(op.Kind)
}

// createIndexSQL generates CREATE INDEX.
func createIndexSQL(op sqldb.Operation) (string, error) {
	qname := qualify(op.Schema, op.Name)
	if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_table")); err != nil {
		return "", err
	}
	if len(op.IndexColumns) == 0 {
		return "", i18n.Error("db.missing_index_columns")
	}
	cols := make([]string, len(op.IndexColumns))
	for i, c := range op.IndexColumns {
		cols[i] = sqldb.IndexColumn(c, QuoteIdent, "")
	}
	index := op.NewName
	if index == "" {
		parts := []string{op.Name}
		for _, c := range op.IndexColumns {
			parts = append(parts, sqldb.IdentPart(strings.Fields(c + " ")[0]))
		}
		index = strings.ToUpper(strings.Join(append(parts, "IDX"), "_"))
		if len(index) > 128 {
			index = index[:128]
		}
	}
	s := "CREATE "
	if op.Unique {
		s += "UNIQUE "
	}
	if strings.EqualFold(op.Method, "bitmap") {
		s += "BITMAP "
	}
	return s + "INDEX " + qualify(op.Schema, index) + " ON " + qname + " (" + strings.Join(cols, ", ") + ");\n", nil
}

// objectSQL generates the operations on views, materialized views, sequences
// and routines, and DROP INDEX (the same form as DROP VIEW).
func objectSQL(op sqldb.Operation) (string, error) {
	qname := qualify(op.Schema, op.Name)
	switch op.Kind {
	case "drop_view", "drop_matview", "drop_sequence", "drop_index":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		what := map[string]string{"drop_view": "VIEW", "drop_matview": "MATERIALIZED VIEW", "drop_sequence": "SEQUENCE", "drop_index": "INDEX"}[op.Kind]
		s := "DROP " + what + " " + qname
		if op.Kind == "drop_view" && op.Cascade {
			s += " CASCADE CONSTRAINTS"
		}
		return s + ";\n", nil
	case "refresh_matview":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		// The list of DBMS_MVIEW.REFRESH is parsed as SQL names: quoted, so
		// that lower-case or special names are found.
		return "BEGIN\n  DBMS_MVIEW.REFRESH(" + quoteString(qualify(op.Schema, op.Name)) + ");\nEND;\n/\n", nil
	case "drop_function":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		fname := op.Name
		if i := strings.IndexByte(fname, '('); i > 0 {
			fname = fname[:i]
		}
		what := map[string]string{"procedure": "PROCEDURE", "package": "PACKAGE"}[op.Target]
		if what == "" {
			what = "FUNCTION"
		}
		return "DROP " + what + " " + qualify(op.Schema, fname) + ";\n", nil
	}
	return "", unknownOperation(op.Kind)
}

// roleSQL generates the operations on users and roles.
func roleSQL(op sqldb.Operation) (string, error) {
	switch op.Kind {
	case "create_role":
		return createRoleSQL(op)
	case "drop_role":
		if err := sqldb.RequireAll(op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		if op.Target == "role" {
			return "DROP ROLE " + QuoteIdent(op.Name) + ";\n", nil
		}
		return "DROP USER " + QuoteIdent(op.Name) + " CASCADE;\n", nil
	case "grant_role":
		if err := sqldb.RequireAll(op.Name, i18n.T("db.field_name"), op.Target, i18n.T("db.field_granted_role")); err != nil {
			return "", err
		}
		return fmt.Sprintf("GRANT %s TO %s;\n", QuoteIdent(op.Target), QuoteIdent(op.Name)), nil
	case "revoke_role":
		if err := sqldb.RequireAll(op.Name, i18n.T("db.field_name"), op.Target, i18n.T("db.field_revoked_role")); err != nil {
			return "", err
		}
		return fmt.Sprintf("REVOKE %s FROM %s;\n", QuoteIdent(op.Target), QuoteIdent(op.Name)), nil
	}
	return "", unknownOperation(op.Kind)
}

// commentOpSQL generates COMMENT ON tables, views and columns.
func commentOpSQL(op sqldb.Operation) (string, error) {
	qname := qualify(op.Schema, op.Name)
	switch op.Target {
	case "table", "view":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		return "COMMENT ON TABLE " + qname + " IS " + quoteString(op.Comment) + ";\n", nil
	case "matview":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_name")); err != nil {
			return "", err
		}
		return "COMMENT ON MATERIALIZED VIEW " + qname + " IS " + quoteString(op.Comment) + ";\n", nil
	case "column":
		if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_table"), op.Column, i18n.T("db.field_column")); err != nil {
			return "", err
		}
		return "COMMENT ON COLUMN " + qname + "." + QuoteIdent(op.Column) + " IS " + quoteString(op.Comment) + ";\n", nil
	}
	return "", unsupported("comment " + op.Target)
}

// commentSQL is COMMENT ON … IS …, "" without comment.
func commentSQL(what, name, comment string) string {
	if comment == "" {
		return ""
	}
	return "COMMENT ON " + what + " " + name + " IS " + quoteString(comment) + ";\n"
}

// columnSQL is a column definition (CREATE TABLE, ADD).
func columnSQL(c sqldb.ColumnDef, inlinePK bool) (string, error) {
	if err := sqldb.RequireAll(c.Name, i18n.T("db.field_column_name"), c.Type, i18n.T("db.field_column_type")); err != nil {
		return "", err
	}
	s := QuoteIdent(c.Name) + " " + strings.TrimSpace(c.Type)
	if c.Default != "" {
		s += " DEFAULT " + c.Default
	}
	if !c.Nullable && !(inlinePK && c.PrimaryKey) {
		s += " NOT NULL"
	}
	if inlinePK && c.PrimaryKey {
		s += " PRIMARY KEY"
	} else if c.Unique {
		s += " UNIQUE"
	}
	return s, nil
}

func createTableSQL(op sqldb.Operation) (string, error) {
	if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_name")); err != nil {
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
	qname := qualify(op.Schema, op.Name)
	lines := make([]string, 0, len(op.Columns)+1)
	var comments strings.Builder
	for _, c := range op.Columns {
		if c.PrimaryKey {
			c.Nullable = false
		}
		def, err := columnSQL(c, inline)
		if err != nil {
			return "", err
		}
		lines = append(lines, "    "+def)
		comments.WriteString(commentSQL("COLUMN", qname+"."+QuoteIdent(c.Name), c.Comment))
	}
	if len(pk) > 1 {
		lines = append(lines, "    PRIMARY KEY ("+sqldb.QuoteList(pk, QuoteIdent)+")")
	}
	return "CREATE TABLE " + qname + " (\n" + strings.Join(lines, ",\n") + "\n);\n" +
		commentSQL("TABLE", qname, op.Comment) + comments.String(), nil
}

// alterColumnSQL compares the new definition of a column with the server:
// MODIFY type / default / nullability, comment.
func alterColumnSQL(ctx context.Context, q querier, op sqldb.Operation) (string, error) {
	if err := sqldb.RequireAll(op.Schema, i18n.T("db.field_schema"), op.Name, i18n.T("db.field_table"), op.Column, i18n.T("db.field_column")); err != nil {
		return "", err
	}
	if len(op.Columns) == 0 {
		return "", i18n.Error("db.missing_column_definition")
	}
	d, err := tableDetails(ctx, q, op.Schema, op.Name)
	if err != nil {
		return "", err
	}
	var cur *sqldb.Column
	for i := range d.Columns {
		if d.Columns[i].Name == op.Column {
			cur = &d.Columns[i]
		}
	}
	if cur == nil {
		return "", i18n.Errorf("oracle.object_not_found", op.Name+"."+op.Column)
	}
	next := op.Columns[0]
	qname := qualify(op.Schema, op.Name)
	col := QuoteIdent(op.Column)
	var parts []string
	if t := strings.TrimSpace(next.Type); t != "" && !strings.EqualFold(t, cur.Type) {
		parts = append(parts, t)
	}
	if strings.TrimSpace(next.Default) != strings.TrimSpace(cur.Default) {
		if next.Default == "" {
			parts = append(parts, "DEFAULT NULL")
		} else {
			parts = append(parts, "DEFAULT "+next.Default)
		}
	}
	if next.Nullable != cur.Nullable {
		parts = append(parts, map[bool]string{true: "NULL", false: "NOT NULL"}[next.Nullable])
	}
	var out string
	if len(parts) > 0 {
		out = fmt.Sprintf("ALTER TABLE %s MODIFY (%s %s);\n", qname, col, strings.Join(parts, " "))
	}
	if next.Comment != cur.Comment {
		out += "COMMENT ON COLUMN " + qname + "." + col + " IS " + quoteString(next.Comment) + ";\n"
	}
	if out == "" {
		return sqldb.NoChanges(), nil
	}
	return out, nil
}

// privilegesOf lists the system privileges a role definition asks for; a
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
		if !slices.Contains(p, x) {
			p = append(p, x)
		}
	}
	if !r.IsRole && r.Login && !slices.Contains(p, "CREATE SESSION") {
		p = append(p, "CREATE SESSION")
	}
	if r.CreateDB && !slices.Contains(p, "CREATE TABLE") {
		p = append(p, "CREATE TABLE")
	}
	if r.CreateRole && !slices.Contains(p, "CREATE ROLE") {
		p = append(p, "CREATE ROLE")
	}
	slices.Sort(p)
	return p, nil
}

func createRoleSQL(op sqldb.Operation) (string, error) {
	if op.Role == nil {
		return "", i18n.Error("db.missing_role_definition")
	}
	r := *op.Role
	if err := sqldb.RequireAll(r.Name, i18n.T("db.field_name")); err != nil {
		return "", err
	}
	name := QuoteIdent(r.Name)
	password, err := passwordLiteral(r.Password)
	if err != nil {
		return "", err
	}
	privileges, err := privilegesOf(r)
	if err != nil {
		return "", err
	}
	var s string
	if r.IsRole {
		s = "CREATE ROLE " + name
		if r.Password != "" {
			s += " IDENTIFIED BY " + password
		}
		s += ";\n"
	} else {
		if r.Password == "" {
			return "", i18n.Error("oracle.password_required")
		}
		s = "CREATE USER " + name + " IDENTIFIED BY " + password
		if !r.Login {
			s += " ACCOUNT LOCK"
		}
		s += ";\n"
	}
	if len(privileges) > 0 {
		s += "GRANT " + strings.Join(privileges, ", ") + " TO " + name + ";\n"
	}
	roles := slices.Clone(r.MemberOf)
	if r.Superuser && !slices.Contains(roles, "DBA") {
		roles = append(roles, "DBA")
	}
	for _, role := range roles {
		s += "GRANT " + QuoteIdent(role) + " TO " + name + ";\n"
	}
	return s, nil
}

// passwordLiteral writes a password of IDENTIFIED BY: a quoted identifier
// (Oracle passwords are identifiers; quoted, any character but '"' is
// allowed: a password with one is refused, not changed behind the user's
// back).
func passwordLiteral(p string) (string, error) {
	if strings.ContainsRune(p, '"') {
		return "", i18n.Error("oracle.password_double_quote")
	}
	return `"` + p + `"`, nil
}

// alterRoleSQL compares the new state of a user or role with the server:
// password, lock, system privileges, granted roles (DBA for Superuser).
func alterRoleSQL(ctx context.Context, q querier, op sqldb.Operation) (string, error) {
	if op.Role == nil {
		return "", i18n.Error("db.missing_role_definition")
	}
	r := *op.Role
	name := op.Name
	if name == "" {
		name = r.Name
	}
	if _, err := privilegesOf(r); err != nil {
		return "", err // checked before reading the server
	}
	roles, err := rolesOf(ctx, q)
	if err != nil {
		return "", err
	}
	var cur *sqldb.Role
	for i := range roles {
		if roles[i].Name == name {
			cur = &roles[i]
		}
	}
	if cur == nil {
		return "", i18n.Errorf("oracle.object_not_found", name)
	}
	r.IsRole = cur.IsRole
	qn := QuoteIdent(name)
	var out []string
	if r.Password != "" {
		password, err := passwordLiteral(r.Password)
		if err != nil {
			return "", err
		}
		if cur.IsRole {
			out = append(out, "ALTER ROLE "+qn+" IDENTIFIED BY "+password+";")
		} else {
			out = append(out, "ALTER USER "+qn+" IDENTIFIED BY "+password+";")
		}
	}
	if !cur.IsRole && r.Login != cur.Login {
		if r.Login {
			out = append(out, "ALTER USER "+qn+" ACCOUNT UNLOCK;")
		} else {
			out = append(out, "ALTER USER "+qn+" ACCOUNT LOCK;")
		}
	}
	want, _ := privilegesOf(r) // checked above
	if !r.Login && !cur.IsRole {
		want = slices.DeleteFunc(want, func(p string) bool { return p == "CREATE SESSION" })
		if slices.Contains(cur.Privileges, "CREATE SESSION") {
			want = append(want, "CREATE SESSION") // a locked user keeps its privileges
		}
	}
	var grant, revoke []string
	for _, p := range want {
		if !slices.Contains(cur.Privileges, p) {
			grant = append(grant, p)
		}
	}
	for _, p := range cur.Privileges {
		if !slices.Contains(want, p) {
			revoke = append(revoke, p)
		}
	}
	if len(grant) > 0 {
		out = append(out, "GRANT "+strings.Join(grant, ", ")+" TO "+qn+";")
	}
	if len(revoke) > 0 {
		out = append(out, "REVOKE "+strings.Join(revoke, ", ")+" FROM "+qn+";")
	}
	wantRoles := slices.Clone(r.MemberOf)
	if r.Superuser && !slices.Contains(wantRoles, "DBA") {
		wantRoles = append(wantRoles, "DBA")
	}
	if !r.Superuser {
		wantRoles = slices.DeleteFunc(wantRoles, func(x string) bool { return x == "DBA" })
	}
	for _, role := range wantRoles {
		if !slices.Contains(cur.MemberOf, role) {
			out = append(out, "GRANT "+QuoteIdent(role)+" TO "+qn+";")
		}
	}
	for _, role := range cur.MemberOf {
		if !slices.Contains(wantRoles, role) {
			out = append(out, "REVOKE "+QuoteIdent(role)+" FROM "+qn+";")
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
