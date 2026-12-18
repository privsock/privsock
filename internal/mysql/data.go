package mysql

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// TableData returns a page of a table or view for the data editor (schema is
// the database). Rows are identified by the primary key (or the unique NOT
// NULL index standing for it); without one the table is read-only.
func (m *Manager) TableData(tabID, db, schema, table string, req DataRequest) (TableData, error) {
	if schema == "" {
		schema = db
	}
	t, err := m.tab(tabID)
	if err != nil {
		return TableData{}, err
	}
	pool, err := t.pool("")
	if err != nil {
		return TableData{}, err
	}
	ctx, cancel := metaCtx()
	defer cancel()
	info, err := tableDetails(ctx, pool, schema, table, m.noBackslash(tabID))
	if err != nil {
		return TableData{}, err
	}
	out := TableData{KeyColumns: info.PrimaryKey, Total: -1, Editable: info.Kind == "table" && len(info.PrimaryKey) > 0}
	from := " FROM " + qualify(schema, table)
	where := ""
	if w := strings.TrimSpace(req.Where); w != "" {
		where = "\nWHERE " + w
	}
	order := ""
	if o := strings.TrimSpace(req.OrderBy); o != "" {
		order = "\nORDER BY " + o
	} else if len(info.PrimaryKey) > 0 {
		order = "\nORDER BY " + quoteList(info.PrimaryKey)
	}
	limit := req.Limit
	if limit <= 0 {
		limit = defaultPageSize
	}
	offset := max(req.Offset, 0)
	out.SQL = "SELECT *" + from + where + order + fmt.Sprintf("\nLIMIT %d", limit)
	if offset > 0 {
		out.SQL += fmt.Sprintf(" OFFSET %d", offset)
	}
	// One statement: a filter typed by the user cannot chain others (the
	// driver sends one statement, without multi-statements).
	if strings.Contains(stripStrings(where+order), ";") {
		return TableData{}, i18n.Error("mysql.one_statement_only")
	}

	conn, err := pool.Conn(ctx)
	if err != nil {
		return TableData{}, connectError(err)
	}
	defer conn.Close()
	sets, _, qerr, err := runStatement(ctx, conn, out.SQL, 0)
	if err != nil {
		return TableData{}, i18n.Errorf("mysql.connection_lost", err)
	}
	if qerr != nil {
		return TableData{}, errors.New(qerr.Message)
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
func (m *Manager) ApplyChanges(tabID, db, schema, table string, changes []RowChange, dryRun bool) (string, error) {
	if schema == "" {
		schema = db
	}
	pool, err := m.poolOf(tabID, "")
	if err != nil {
		return "", err
	}
	ctx, cancel := metaCtx()
	defer cancel()
	nb := m.noBackslash(tabID)
	info, err := tableDetails(ctx, pool, schema, table, nb)
	if err != nil {
		return "", err
	}
	if info.Kind != "table" {
		return "", i18n.Errorf("pg.not_editable_table", schema, table)
	}
	keys := info.PrimaryKey
	if len(keys) == 0 {
		return "", i18n.Errorf("pg.not_editable_no_primary", schema, table)
	}
	columns := make([]string, len(info.Columns))
	binary := map[string]bool{}
	for i, c := range info.Columns {
		columns[i] = c.Name
		if isBinaryType(c.Type) {
			binary[c.Name] = true
		}
	}
	qname := qualify(schema, table)
	type stmt struct {
		preview string // with literals, shown to the user
		sql     string // with placeholders
		args    []any
		single  bool // must affect exactly one row
	}
	var stmts []stmt
	for _, ch := range changes {
		ch.Key, ch.Values = decodeBinary(ch.Key, binary), decodeBinary(ch.Values, binary)
		switch ch.Kind {
		case "insert":
			cols := sqldb.OrderedKeys(ch.Values, columns)
			if len(cols) == 0 {
				s := "INSERT INTO " + qname + " () VALUES ();"
				stmts = append(stmts, stmt{preview: s, sql: s})
				continue
			}
			names := make([]string, len(cols))
			lits := make([]string, len(cols))
			marks := make([]string, len(cols))
			args := make([]any, len(cols))
			for i, c := range cols {
				names[i], lits[i], marks[i], args[i] = QuoteIdent(c), literal(ch.Values[c], nb), "?", arg(ch.Values[c])
			}
			head := fmt.Sprintf("INSERT INTO %s (%s)\nVALUES ", qname, strings.Join(names, ", "))
			stmts = append(stmts, stmt{preview: head + "(" + strings.Join(lits, ", ") + ");", sql: head + "(" + strings.Join(marks, ", ") + ")", args: args})
		case "update":
			cols := sqldb.OrderedKeys(ch.Values, columns)
			if len(cols) == 0 {
				continue
			}
			wPrev, wSQL, wArgs, err := keyCondition(keys, ch.Key, nb)
			if err != nil {
				return "", err
			}
			setPrev := make([]string, len(cols))
			setSQL := make([]string, len(cols))
			var args []any
			for i, c := range cols {
				setPrev[i] = QuoteIdent(c) + " = " + literal(ch.Values[c], nb)
				setSQL[i] = QuoteIdent(c) + " = ?"
				args = append(args, arg(ch.Values[c]))
			}
			stmts = append(stmts, stmt{
				preview: fmt.Sprintf("UPDATE %s\nSET %s\nWHERE %s;", qname, strings.Join(setPrev, ", "), wPrev),
				sql:     fmt.Sprintf("UPDATE %s SET %s WHERE %s", qname, strings.Join(setSQL, ", "), wSQL),
				args:    append(args, wArgs...), single: true})
		case "delete":
			wPrev, wSQL, wArgs, err := keyCondition(keys, ch.Key, nb)
			if err != nil {
				return "", err
			}
			stmts = append(stmts, stmt{preview: fmt.Sprintf("DELETE FROM %s\nWHERE %s;", qname, wPrev),
				sql: fmt.Sprintf("DELETE FROM %s WHERE %s", qname, wSQL), args: wArgs, single: true})
		default:
			return "", i18n.Errorf("pg.unknown_change_type", ch.Kind)
		}
	}
	previews := make([]string, len(stmts))
	for i, s := range stmts {
		previews[i] = s.preview
	}
	script := strings.Join(previews, "\n")
	if script != "" {
		script += "\n"
	}
	if dryRun || len(stmts) == 0 {
		return script, nil
	}
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return "", connectError(err)
	}
	for _, s := range stmts {
		r, err := tx.ExecContext(ctx, s.sql, s.args...)
		if err != nil {
			_ = tx.Rollback()
			return "", i18n.Errorf("pg.statement_failed", s.preview, err)
		}
		if s.single {
			if n, _ := r.RowsAffected(); n != 1 {
				_ = tx.Rollback()
				return "", i18n.Errorf("pg.rows_affected_instead_one", n, s.preview)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return "", i18n.Errorf("pg.commit_failed", err)
	}
	return script, nil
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

// keyCondition identifies a row by its key columns: the preview (literals)
// and the statement (placeholders).
func keyCondition(keys []string, values map[string]interface{}, noBackslash bool) (string, string, []any, error) {
	prev := make([]string, len(keys))
	conds := make([]string, len(keys))
	var args []any
	for i, k := range keys {
		v, ok := values[k]
		if !ok {
			return "", "", nil, i18n.Errorf("pg.missing_value_key", k)
		}
		if v == nil {
			prev[i] = QuoteIdent(k) + " IS NULL"
			conds[i] = prev[i]
			continue
		}
		prev[i] = QuoteIdent(k) + " = " + literal(v, noBackslash)
		conds[i] = QuoteIdent(k) + " = ?"
		args = append(args, arg(v))
	}
	return strings.Join(prev, " AND "), strings.Join(conds, " AND "), args, nil
}
