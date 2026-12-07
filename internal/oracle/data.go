package oracle

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// TableData returns a page of a table, view or materialized view for the data
// editor. Rows of a table are identified by the primary key, otherwise by
// ROWID (read first, hidden).
func (m *Manager) TableData(tabID, db, schema, table string, req DataRequest) (TableData, error) {
	pool, err := m.poolOf(tabID)
	if err != nil {
		return TableData{}, err
	}
	ctx, cancel := metaCtx()
	defer cancel()
	info, err := tableDetails(ctx, pool, schema, table)
	if err != nil {
		return TableData{}, err
	}
	out := TableData{KeyColumns: []string{}, Total: -1}
	selectList := "t.*"
	switch {
	case len(info.PrimaryKey) > 0:
		out.KeyColumns = info.PrimaryKey
		out.Editable = info.Kind == "table"
	case info.Kind == "table":
		selectList = "ROWIDTOCHAR(t.ROWID) AS \"ROWID\", t.*"
		out.HiddenCtid = true
		out.KeyColumns = []string{"ROWID"}
		out.Editable = true
	}
	from := " FROM " + qualify(schema, table) + " t"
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
	if strings.Contains(stripStrings(where+order), ";") {
		return TableData{}, i18n.Error("oracle.one_statement_only")
	}
	limit := req.Limit
	if limit <= 0 {
		limit = defaultPageSize
	}
	offset := max(req.Offset, 0)
	out.SQL = "SELECT " + selectList + from + where + order
	if offset > 0 {
		out.SQL += fmt.Sprintf("\nOFFSET %d ROWS", offset)
	}
	out.SQL += fmt.Sprintf("\nFETCH NEXT %d ROWS ONLY", limit)

	set, err := querySet(ctx, pool, out.SQL, 0)
	if err != nil {
		if q := toQueryError(err, out.SQL); q != nil {
			return TableData{}, errors.New(q.Message)
		}
		return TableData{}, i18n.Errorf("oracle.connection_lost", err)
	}
	out.Result = set
	cctx, ccancel := context.WithTimeout(ctx, countTimeout)
	var total int64
	if pool.QueryRowContext(cctx, "SELECT COUNT(*)"+from+where).Scan(&total) == nil {
		out.Total = total
	}
	ccancel()
	return out, nil
}

// stripStrings removes the quoted parts of an SQL fragment.
func stripStrings(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if c := s[i]; c == '\'' || c == '"' {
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
// rolled back. The values are sent as parameters (text, converted by the
// server in the session formats).
func (m *Manager) ApplyChanges(tabID, db, schema, table string, changes []RowChange, dryRun bool) (string, error) {
	pool, err := m.poolOf(tabID)
	if err != nil {
		return "", err
	}
	ctx, cancel := metaCtx()
	defer cancel()
	info, err := tableDetails(ctx, pool, schema, table)
	if err != nil {
		return "", err
	}
	if info.Kind != "table" {
		return "", i18n.Errorf("pg.not_editable_table", schema, table)
	}
	keys := info.PrimaryKey
	if len(keys) == 0 {
		keys = []string{"ROWID"}
	}
	columns := make([]string, len(info.Columns))
	for i, c := range info.Columns {
		columns[i] = c.Name
	}
	qname := qualify(schema, table)
	type stmt struct {
		preview, sql string
		args         []any
		single       bool
	}
	var stmts []stmt
	n := 0
	mark := func() string { n++; return fmt.Sprintf(":%d", n) }
	for _, ch := range changes {
		n = 0
		switch ch.Kind {
		case "insert":
			cols := sqldb.OrderedKeys(ch.Values, columns, "ROWID")
			if len(cols) == 0 {
				s := "INSERT INTO " + qname + " (" + QuoteIdent(columns[0]) + ") VALUES (DEFAULT)" // every column at its default
				stmts = append(stmts, stmt{preview: s + ";", sql: s})
				continue
			}
			names := make([]string, len(cols))
			lits := make([]string, len(cols))
			marks := make([]string, len(cols))
			args := make([]any, len(cols))
			for i, c := range cols {
				names[i], lits[i], marks[i], args[i] = QuoteIdent(c), literal(ch.Values[c]), mark(), arg(ch.Values[c])
			}
			head := fmt.Sprintf("INSERT INTO %s (%s)\nVALUES ", qname, strings.Join(names, ", "))
			stmts = append(stmts, stmt{preview: head + "(" + strings.Join(lits, ", ") + ");", sql: head + "(" + strings.Join(marks, ", ") + ")", args: args})
		case "update":
			cols := sqldb.OrderedKeys(ch.Values, columns, "ROWID")
			if len(cols) == 0 {
				continue
			}
			setPrev := make([]string, len(cols))
			setSQL := make([]string, len(cols))
			var args []any
			for i, c := range cols {
				setPrev[i] = QuoteIdent(c) + " = " + literal(ch.Values[c])
				setSQL[i] = QuoteIdent(c) + " = " + mark()
				args = append(args, arg(ch.Values[c]))
			}
			wPrev, wSQL, wArgs, err := keyCondition(keys, ch.Key, mark)
			if err != nil {
				return "", err
			}
			stmts = append(stmts, stmt{
				preview: fmt.Sprintf("UPDATE %s\nSET %s\nWHERE %s;", qname, strings.Join(setPrev, ", "), wPrev),
				sql:     fmt.Sprintf("UPDATE %s SET %s WHERE %s", qname, strings.Join(setSQL, ", "), wSQL),
				args:    append(args, wArgs...), single: true})
		case "delete":
			wPrev, wSQL, wArgs, err := keyCondition(keys, ch.Key, mark)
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
// boolean: sqldb.FormatValue), sent as text.
func arg(v interface{}) any {
	if s, ok := sqldb.FormatValue(v, true); ok {
		return s
	}
	return nil
}

// keyCondition identifies a row by its key columns (or ROWID): the preview
// and the statement with placeholders.
func keyCondition(keys []string, values map[string]interface{}, mark func() string) (string, string, []any, error) {
	prev := make([]string, len(keys))
	conds := make([]string, len(keys))
	var args []any
	for i, k := range keys {
		v, ok := values[k]
		if !ok || (k == "ROWID" && v == nil) {
			return "", "", nil, i18n.Errorf("pg.missing_value_key", k)
		}
		col := QuoteIdent(k)
		if k == "ROWID" && len(keys) == 1 {
			prev[i] = "ROWID = CHARTOROWID(" + literal(v) + ")"
			conds[i] = "ROWID = CHARTOROWID(" + mark() + ")"
			args = append(args, arg(v))
			continue
		}
		if v == nil {
			prev[i] = col + " IS NULL"
			conds[i] = prev[i]
			continue
		}
		prev[i] = col + " = " + literal(v)
		conds[i] = col + " = " + mark()
		args = append(args, arg(v))
	}
	return strings.Join(prev, " AND "), strings.Join(conds, " AND "), args, nil
}
