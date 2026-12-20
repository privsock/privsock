package mysql

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// TableData returns a page of a table or view for the data editor (schema is
// the database). Rows are identified by the primary key (or the unique NOT
// NULL index standing for it); without one the table is read-only.
func (m *Manager) TableData(tabID, db, schema, table string, req sqldb.DataRequest) (sqldb.TableData, error) {
	if schema == "" {
		schema = db
	}
	t, err := m.tabs.Get(tabID)
	if err != nil {
		return sqldb.TableData{}, err
	}
	pool, err := t.pool("")
	if err != nil {
		return sqldb.TableData{}, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	info, err := tableDetails(ctx, pool, schema, table, m.noBackslash(tabID))
	if err != nil {
		return sqldb.TableData{}, err
	}
	out := sqldb.TableData{KeyColumns: info.PrimaryKey, Total: -1, Editable: info.Kind == "table" && len(info.PrimaryKey) > 0}
	from := " FROM " + qualify(schema, table)
	where := ""
	if w := strings.TrimSpace(req.Where); w != "" {
		where = "\nWHERE " + w
	}
	order := ""
	if o := strings.TrimSpace(req.OrderBy); o != "" {
		order = "\nORDER BY " + o
	} else if len(info.PrimaryKey) > 0 {
		order = "\nORDER BY " + sqldb.QuoteList(info.PrimaryKey, QuoteIdent)
	}
	out.SQL = "SELECT *" + from + where + order + sqldb.LimitClause(req.Page())
	// One statement: a filter typed by the user cannot chain others (the
	// driver sends one statement, without multi-statements).
	if strings.Contains(stripStrings(where+order), ";") {
		return sqldb.TableData{}, i18n.Error("mysql.one_statement_only")
	}

	conn, err := pool.Conn(ctx)
	if err != nil {
		return sqldb.TableData{}, connectError(err)
	}
	defer conn.Close()
	sets, _, qerr, err := runStatement(ctx, conn, out.SQL, 0)
	if err != nil {
		return sqldb.TableData{}, i18n.Errorf("mysql.connection_lost", err)
	}
	if qerr != nil {
		return sqldb.TableData{}, errors.New(qerr.Message)
	}
	if len(sets) > 0 {
		out.Result = sets[0]
	}
	// Total, abandoned (-1) when it takes too long: stopped by the server
	// (the client deadline, a bit later, only covers a server that ignores the
	// limit, and costs the connection).
	cctx, ccancel := context.WithTimeout(ctx, countTimeout+2*time.Second)
	var total int64
	if conn.QueryRowContext(cctx, countSQL(t.mariadb, from+where)).Scan(&total) == nil {
		out.Total = total
	}
	ccancel()
	return out, nil
}

// countSQL counts the rows of "FROM … WHERE …" within countTimeout on the
// server: MAX_EXECUTION_TIME hint for MySQL (a comment for MariaDB), SET
// STATEMENT max_statement_time for MariaDB (a syntax error for MySQL).
func countSQL(mariadb bool, fromWhere string) string {
	if mariadb {
		return "SET STATEMENT max_statement_time = " + strconv.FormatFloat(countTimeout.Seconds(), 'f', -1, 64) + " FOR SELECT COUNT(*)" + fromWhere
	}
	return "SELECT /*+ MAX_EXECUTION_TIME(" + strconv.FormatInt(countTimeout.Milliseconds(), 10) + ") */ COUNT(*)" + fromWhere
}

// stripStrings removes the quoted parts of an SQL fragment.
func stripStrings(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if c := s[i]; c == '\'' || c == '"' || c == '`' {
			i = skipQuoted(s, i)
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// ApplyChanges runs the editions of the data editor in one transaction and
// returns the SQL executed; with dryRun it only returns the SQL (preview).
// Each UPDATE and DELETE must change exactly one row, otherwise everything is
// rolled back. The values are sent as parameters.
func (m *Manager) ApplyChanges(tabID, db, schema, table string, changes []sqldb.RowChange, dryRun bool) (string, error) {
	if schema == "" {
		schema = db
	}
	pool, err := m.poolOf(tabID, "")
	if err != nil {
		return "", err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	nb := m.noBackslash(tabID)
	info, err := tableDetails(ctx, pool, schema, table, nb)
	if err != nil {
		return "", err
	}
	if info.Kind != "table" {
		return "", i18n.Errorf("db.not_editable_table", schema, table)
	}
	keys := info.PrimaryKey
	if len(keys) == 0 {
		return "", i18n.Errorf("db.not_editable_no_primary", schema, table)
	}
	columns := make([]string, len(info.Columns))
	binary := map[string]bool{}
	for i, c := range info.Columns {
		columns[i] = c.Name
		if isBinaryType(c.Type) {
			binary[c.Name] = true
		}
	}
	decoded := make([]sqldb.RowChange, len(changes))
	for i, ch := range changes {
		ch.Key, ch.Values = decodeBinary(ch.Key, binary), decodeBinary(ch.Values, binary)
		decoded[i] = ch
	}
	stmts, err := sqldb.BuildChanges(changeDialect(nb), qualify(schema, table), columns, keys, decoded)
	if err != nil {
		return "", err
	}
	script := sqldb.ChangesScript(stmts)
	if dryRun || len(stmts) == 0 {
		return script, nil
	}
	if err := sqldb.ExecChanges(ctx, pool, stmts, connectError); err != nil {
		return "", err
	}
	return script, nil
}

// changeDialect writes the statements of the data editor: values sent as
// parameters, rows identified by the primary key.
func changeDialect(noBackslash bool) sqldb.ChangeDialect {
	return sqldb.ChangeDialect{
		Quote:       QuoteIdent,
		Literal:     func(v any) string { return literal(v, noBackslash) },
		Placeholder: func(int) string { return "?" },
		Arg:         arg,
		EmptyInsert: func(table string) sqldb.ChangeStatement {
			s := "INSERT INTO " + table + " () VALUES ();"
			return sqldb.ChangeStatement{Preview: s, SQL: s}
		},
	}
}

// arg is the driver argument of a cell value (string, nil, JSON number or
// boolean: sqldb.FormatValue, sent as text; bytes of a binary column).
func arg(v interface{}) any {
	if b, ok := v.([]byte); ok {
		return b // binary column (decodeBinary)
	}
	if s, ok := sqldb.FormatValue(v, true); ok {
		return s
	}
	return nil
}
