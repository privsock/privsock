package pg

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// TableData returns a page of a relation for the data editor.
func (m *Manager) TableData(tabID, db, schema, table string, req sqldb.DataRequest) (sqldb.TableData, error) {
	t, err := m.tabs.Get(tabID)
	if err != nil {
		return sqldb.TableData{}, err
	}
	pool, err := t.pool(db)
	if err != nil {
		return sqldb.TableData{}, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	info, err := relationInfo(ctx, pool, schema, table)
	if err != nil {
		return sqldb.TableData{}, err
	}
	out := sqldb.TableData{KeyColumns: []string{}, Total: -1}
	selectList := "*"
	switch {
	case len(info.PrimaryKey) > 0:
		out.KeyColumns = info.PrimaryKey
		out.Editable = info.Kind == "table" || info.Kind == "partitioned"
	case info.Kind == "table":
		selectList = "ctid, *"
		out.HiddenCtid = true
		out.KeyColumns = []string{"ctid"}
		out.Editable = true
	}
	from := " FROM " + qualify(schema, table)
	where := ""
	if w := strings.TrimSpace(req.Where); w != "" {
		where = "\nWHERE " + w
	}
	order := ""
	if o := strings.TrimSpace(req.OrderBy); o != "" {
		order = "\nORDER BY " + o
	} else if len(info.PrimaryKey) > 0 {
		cols := make([]string, len(info.PrimaryKey))
		for i, c := range info.PrimaryKey {
			cols[i] = quoteIdent(c)
		}
		order = "\nORDER BY " + strings.Join(cols, ", ")
	}
	out.SQL = "SELECT " + selectList + from + where + order + sqldb.LimitClause(req.Page())

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return sqldb.TableData{}, i18n.Errorf("pg.cannot_connect_to_postgresql", err)
	}
	defer conn.Release()
	pc := conn.Conn().PgConn()
	set, err := runSingle(ctx, pc, out.SQL)
	if err != nil {
		return sqldb.TableData{}, err
	}
	out.Result = set
	sets := []sqldb.ResultSet{out.Result}
	t.nameTypes(db, sets)
	out.Result = sets[0]

	// Total, abandoned (-1) when it takes too long.
	if _, qerr, err := runSQL(ctx, pc, "BEGIN READ ONLY", 0); err == nil && qerr == nil {
		_, _, _ = runSQL(ctx, pc, "SET LOCAL statement_timeout = '"+countTimeout+"'", 0)
		if cs, err := runSingle(ctx, pc, "SELECT count(*)"+from+where); err == nil && len(cs.Rows) == 1 && cs.Rows[0][0] != nil {
			fmt.Sscan(*cs.Rows[0][0], &out.Total)
		}
		_, _, _ = runSQL(ctx, pc, "ROLLBACK", 0)
	}
	return out, nil
}

// runSingle runs one statement with the extended protocol (a single
// statement: a filter typed by the user cannot chain other statements) and
// returns its rows as text.
func runSingle(ctx context.Context, pc *pgconn.PgConn, sql string) (sqldb.ResultSet, error) {
	start := time.Now()
	rr := pc.ExecParams(ctx, sql, nil, nil, nil, nil)
	set := sqldb.ResultSet{Rows: [][]*string{}}
	for rr.NextRow() {
		set.Rows = append(set.Rows, textRow(rr.Values()))
	}
	set.Columns = resultColumns(rr.FieldDescriptions())
	tag, err := rr.Close()
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			return sqldb.ResultSet{}, pgErrorText(pgErr)
		}
		return sqldb.ResultSet{}, err
	}
	if set.Columns == nil {
		set.Columns = []sqldb.ResultColumn{}
	}
	set.Command = tag.String()
	set.RowsAffected = tag.RowsAffected()
	set.DurationMs = sqldb.Millis(time.Since(start))
	return set, nil
}

// pgErrorText is a PostgreSQL error with its detail and hint, as psql shows it.
func pgErrorText(e *pgconn.PgError) error {
	msg := "ERROR:  " + e.Message
	if e.Detail != "" {
		msg += "\nDETAIL:  " + e.Detail
	}
	if e.Hint != "" {
		msg += "\nHINT:  " + e.Hint
	}
	return errors.New(msg)
}

// ApplyChanges runs the editions of the data editor in one transaction and
// returns the SQL executed; with dryRun it only returns the SQL (preview).
// Each UPDATE and DELETE must change exactly one row, otherwise everything
// is rolled back.
func (m *Manager) ApplyChanges(tabID, db, schema, table string, changes []sqldb.RowChange, dryRun bool) (string, error) {
	pool, err := m.poolOf(tabID, db)
	if err != nil {
		return "", err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	info, err := relationInfo(ctx, pool, schema, table)
	if err != nil {
		return "", err
	}
	keys := info.PrimaryKey
	if len(keys) == 0 {
		if info.Kind != "table" {
			return "", i18n.Errorf("db.not_editable_no_primary", schema, table)
		}
		keys = []string{"ctid"}
	}
	if info.Kind != "table" && info.Kind != "partitioned" {
		return "", i18n.Errorf("db.not_editable_table", schema, table)
	}
	stmts, err := sqldb.BuildChanges(changeDialect, qualify(schema, table), info.Columns, keys, changes)
	if err != nil {
		return "", err
	}
	script := sqldb.ChangesScript(stmts)
	if dryRun || len(stmts) == 0 {
		return script, nil
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return "", i18n.Errorf("pg.cannot_connect_to_postgresql", err)
	}
	defer conn.Release()
	pc := conn.Conn().PgConn()
	if _, qerr, err := runSQL(ctx, pc, "BEGIN", 0); err != nil || qerr != nil {
		if err == nil {
			err = errors.New(qerr.Message)
		}
		return "", err
	}
	rollback := func() { _, _, _ = runSQL(context.Background(), pc, "ROLLBACK", 0) }
	for _, s := range stmts {
		sets, qerr, err := runSQL(ctx, pc, s.SQL, 0)
		if err != nil {
			return "", i18n.Errorf("db.statement_failed", s.SQL, err)
		}
		if qerr != nil {
			rollback()
			return "", i18n.Errorf("db.statement_failed", s.SQL, queryErrorText(qerr))
		}
		if s.Single {
			var n int64
			if len(sets) > 0 {
				n = sets[0].RowsAffected
			}
			if n != 1 {
				rollback()
				return "", i18n.Errorf("db.rows_affected_instead_one", n, s.SQL)
			}
		}
	}
	if _, qerr, err := runSQL(ctx, pc, "COMMIT", 0); err != nil || qerr != nil {
		if err == nil {
			rollback()
			err = queryErrorText(qerr)
		}
		return "", i18n.Errorf("db.commit_failed", err)
	}
	return script, nil
}

func queryErrorText(q *sqldb.QueryError) error {
	return pgErrorText(&pgconn.PgError{Message: q.Message, Detail: q.Detail, Hint: q.Hint})
}

// changeDialect writes the statements of the data editor: values as text
// literals (the statements run as previewed), rows identified by the primary
// key or by ctid.
var changeDialect = sqldb.ChangeDialect{
	Quote:   quoteIdent,
	Literal: literal,
	EmptyInsert: func(table string) sqldb.ChangeStatement {
		s := "INSERT INTO " + table + " DEFAULT VALUES;"
		return sqldb.ChangeStatement{Preview: s, SQL: s}
	},
	RowID:          "ctid",
	RowIDCondition: func(v string) string { return "ctid = " + v + "::tid" },
}
