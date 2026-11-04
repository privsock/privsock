package mysql

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"privsock/internal/i18n"
)

// TableData returns a page of a table or view for the data editor (schema is
// the database). Rows are identified by the primary key (or the unique NOT
// NULL index standing for it); without one the table is read-only.
func (m *Manager) TableData(tabID, db, schema, table string, req DataRequest) (TableData, error) {
	if schema == "" {
		schema = db
	}
	pool, err := m.poolOf(tabID, "")
	if err != nil {
		return TableData{}, err
	}
	ctx, cancel := metaCtx()
	defer cancel()
	info, err := tableDetails(ctx, pool, schema, table)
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
	// Total, abandoned (-1) when it takes too long.
	cctx, ccancel := context.WithTimeout(ctx, countTimeout)
	var total int64
	if conn.QueryRowContext(cctx, "SELECT COUNT(*)"+from+where).Scan(&total) == nil {
		out.Total = total
	}
	ccancel()
	return out, nil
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
	info, err := tableDetails(ctx, pool, schema, table)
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
	for i, c := range info.Columns {
		columns[i] = c.Name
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
		switch ch.Kind {
		case "insert":
			cols := orderedKeys(ch.Values, columns)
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
				names[i], lits[i], marks[i], args[i] = QuoteIdent(c), literal(ch.Values[c]), "?", arg(ch.Values[c])
			}
			head := fmt.Sprintf("INSERT INTO %s (%s)\nVALUES ", qname, strings.Join(names, ", "))
			stmts = append(stmts, stmt{preview: head + "(" + strings.Join(lits, ", ") + ");", sql: head + "(" + strings.Join(marks, ", ") + ")", args: args})
		case "update":
			cols := orderedKeys(ch.Values, columns)
			if len(cols) == 0 {
				continue
			}
			wPrev, wSQL, wArgs, err := keyCondition(keys, ch.Key)
			if err != nil {
				return "", err
			}
			setPrev := make([]string, len(cols))
			setSQL := make([]string, len(cols))
			var args []any
			for i, c := range cols {
				setPrev[i] = QuoteIdent(c) + " = " + literal(ch.Values[c])
				setSQL[i] = QuoteIdent(c) + " = ?"
				args = append(args, arg(ch.Values[c]))
			}
			stmts = append(stmts, stmt{
				preview: fmt.Sprintf("UPDATE %s\nSET %s\nWHERE %s;", qname, strings.Join(setPrev, ", "), wPrev),
				sql:     fmt.Sprintf("UPDATE %s SET %s WHERE %s", qname, strings.Join(setSQL, ", "), wSQL),
				args:    append(args, wArgs...), single: true})
		case "delete":
			wPrev, wSQL, wArgs, err := keyCondition(keys, ch.Key)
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

// arg is the driver argument of a cell value (string or nil).
func arg(v interface{}) any {
	if s, ok := v.(string); ok {
		return s
	}
	return nil
}

// keyCondition identifies a row by its key columns: the preview (literals)
// and the statement (placeholders).
func keyCondition(keys []string, values map[string]interface{}) (string, string, []any, error) {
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
		prev[i] = QuoteIdent(k) + " = " + literal(v)
		conds[i] = QuoteIdent(k) + " = ?"
		args = append(args, arg(v))
	}
	return strings.Join(prev, " AND "), strings.Join(conds, " AND "), args, nil
}

// orderedKeys returns the keys of m in the order of the table columns
// (unknown names last, sorted).
func orderedKeys(m map[string]interface{}, columns []string) []string {
	keys := make([]string, 0, len(m))
	seen := map[string]bool{}
	for _, c := range columns {
		if _, ok := m[c]; ok {
			keys = append(keys, c)
			seen[c] = true
		}
	}
	var rest []string
	for k := range m {
		if !seen[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	return append(keys, rest...)
}
