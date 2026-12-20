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
func (m *Manager) TableData(tabID, db, schema, table string, req sqldb.DataRequest) (sqldb.TableData, error) {
	pool, err := m.poolOf(tabID)
	if err != nil {
		return sqldb.TableData{}, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	info, err := tableDetails(ctx, pool, schema, table)
	if err != nil {
		return sqldb.TableData{}, err
	}
	out := sqldb.TableData{KeyColumns: []string{}, Total: -1}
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
		order = "\nORDER BY " + sqldb.QuoteList(info.PrimaryKey, QuoteIdent)
	}
	if strings.Contains(stripStrings(where+order), ";") {
		return sqldb.TableData{}, i18n.Error("oracle.one_statement_only")
	}
	limit, offset := req.Page()
	out.SQL = "SELECT " + selectList + from + where + order
	if offset > 0 {
		out.SQL += fmt.Sprintf("\nOFFSET %d ROWS", offset)
	}
	out.SQL += fmt.Sprintf("\nFETCH NEXT %d ROWS ONLY", limit)

	set, err := querySet(ctx, pool, out.SQL, 0)
	if err != nil {
		if q := toQueryError(err, out.SQL); q != nil {
			return sqldb.TableData{}, errors.New(q.Message)
		}
		return sqldb.TableData{}, i18n.Errorf("oracle.connection_lost", err)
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
func (m *Manager) ApplyChanges(tabID, db, schema, table string, changes []sqldb.RowChange, dryRun bool) (string, error) {
	pool, err := m.poolOf(tabID)
	if err != nil {
		return "", err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	info, err := tableDetails(ctx, pool, schema, table)
	if err != nil {
		return "", err
	}
	if info.Kind != "table" {
		return "", i18n.Errorf("db.not_editable_table", schema, table)
	}
	keys := info.PrimaryKey
	if len(keys) == 0 {
		keys = []string{"ROWID"}
	}
	columns := make([]string, len(info.Columns))
	for i, c := range info.Columns {
		columns[i] = c.Name
	}
	stmts, err := sqldb.BuildChanges(changeDialect(columns), qualify(schema, table), columns, keys, changes)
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

// changeDialect writes the statements of the data editor on a table with
// these columns: values sent as numbered binds, rows identified by the
// primary key or by ROWID.
func changeDialect(columns []string) sqldb.ChangeDialect {
	return sqldb.ChangeDialect{
		Quote:       QuoteIdent,
		Literal:     literal,
		Placeholder: func(n int) string { return fmt.Sprintf(":%d", n) },
		Arg:         arg,
		EmptyInsert: func(table string) sqldb.ChangeStatement {
			s := "INSERT INTO " + table + " (" + QuoteIdent(columns[0]) + ") VALUES (DEFAULT)" // every column at its default
			return sqldb.ChangeStatement{Preview: s + ";", SQL: s}
		},
		RowID:          "ROWID",
		RowIDCondition: func(v string) string { return "ROWID = CHARTOROWID(" + v + ")" },
	}
}

// arg is the driver argument of a cell value (string, nil, JSON number or
// boolean: sqldb.FormatValue), sent as text.
func arg(v interface{}) any {
	if s, ok := sqldb.FormatValue(v, true); ok {
		return s
	}
	return nil
}
