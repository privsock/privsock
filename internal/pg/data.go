package pg

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"pam-desktop-manager/internal/i18n"
)

// TableData returns a page of a relation for the data editor.
func (m *Manager) TableData(tabID, db, schema, table string, req DataRequest) (TableData, error) {
	t, err := m.tab(tabID)
	if err != nil {
		return TableData{}, err
	}
	pool, err := t.pool(db)
	if err != nil {
		return TableData{}, err
	}
	ctx, cancel := metaCtx()
	defer cancel()
	info, err := relationInfo(ctx, pool, schema, table)
	if err != nil {
		return TableData{}, err
	}
	out := TableData{KeyColumns: []string{}, Total: -1}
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
	limit := req.Limit
	if limit <= 0 {
		limit = defaultPageSize
	}
	offset := req.Offset
	if offset < 0 {
		offset = 0
	}
	out.SQL = "SELECT " + selectList + from + where + order + fmt.Sprintf("\nLIMIT %d", limit)
	if offset > 0 {
		out.SQL += fmt.Sprintf(" OFFSET %d", offset)
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return TableData{}, i18n.Errorf("connexion à PostgreSQL impossible : %w", err)
	}
	defer conn.Release()
	pc := conn.Conn().PgConn()
	set, err := runSingle(ctx, pc, out.SQL)
	if err != nil {
		return TableData{}, err
	}
	out.Result = set
	sets := []ResultSet{out.Result}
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
func runSingle(ctx context.Context, pc *pgconn.PgConn, sql string) (ResultSet, error) {
	start := time.Now()
	rr := pc.ExecParams(ctx, sql, nil, nil, nil, nil)
	set := ResultSet{Rows: [][]*string{}}
	for rr.NextRow() {
		set.Rows = append(set.Rows, textRow(rr.Values()))
	}
	set.Columns = resultColumns(rr.FieldDescriptions())
	tag, err := rr.Close()
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			return ResultSet{}, pgErrorText(pgErr)
		}
		return ResultSet{}, err
	}
	if set.Columns == nil {
		set.Columns = []ResultColumn{}
	}
	set.Command = tag.String()
	set.RowsAffected = tag.RowsAffected()
	set.DurationMs = float64(time.Since(start).Microseconds()) / 1000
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
func (m *Manager) ApplyChanges(tabID, db, schema, table string, changes []RowChange, dryRun bool) (string, error) {
	pool, err := m.poolOf(tabID, db)
	if err != nil {
		return "", err
	}
	ctx, cancel := metaCtx()
	defer cancel()
	info, err := relationInfo(ctx, pool, schema, table)
	if err != nil {
		return "", err
	}
	keys := info.PrimaryKey
	if len(keys) == 0 {
		if info.Kind != "table" {
			return "", i18n.Errorf("%s.%s n'est pas modifiable : pas de clé primaire", schema, table)
		}
		keys = []string{"ctid"}
	}
	if info.Kind != "table" && info.Kind != "partitioned" {
		return "", i18n.Errorf("%s.%s n'est pas une table modifiable", schema, table)
	}
	qname := qualify(schema, table)
	type stmt struct {
		sql    string
		single bool // must affect exactly one row
	}
	var stmts []stmt
	for _, ch := range changes {
		switch ch.Kind {
		case "insert":
			cols := orderedKeys(ch.Values, info.Columns)
			if len(cols) == 0 {
				stmts = append(stmts, stmt{sql: "INSERT INTO " + qname + " DEFAULT VALUES;"})
				continue
			}
			names := make([]string, len(cols))
			vals := make([]string, len(cols))
			for i, c := range cols {
				names[i] = quoteIdent(c)
				vals[i] = literal(ch.Values[c])
			}
			stmts = append(stmts, stmt{sql: fmt.Sprintf("INSERT INTO %s (%s)\nVALUES (%s);", qname,
				strings.Join(names, ", "), strings.Join(vals, ", "))})
		case "update":
			cols := orderedKeys(ch.Values, info.Columns)
			if len(cols) == 0 {
				continue
			}
			where, err := keyCondition(keys, ch.Key)
			if err != nil {
				return "", err
			}
			sets := make([]string, len(cols))
			for i, c := range cols {
				sets[i] = quoteIdent(c) + " = " + literal(ch.Values[c])
			}
			stmts = append(stmts, stmt{sql: fmt.Sprintf("UPDATE %s\nSET %s\nWHERE %s;", qname,
				strings.Join(sets, ", "), where), single: true})
		case "delete":
			where, err := keyCondition(keys, ch.Key)
			if err != nil {
				return "", err
			}
			stmts = append(stmts, stmt{sql: fmt.Sprintf("DELETE FROM %s\nWHERE %s;", qname, where), single: true})
		default:
			return "", i18n.Errorf("type de modification inconnu : %s", ch.Kind)
		}
	}
	all := make([]string, len(stmts))
	for i, s := range stmts {
		all[i] = s.sql
	}
	script := strings.Join(all, "\n")
	if script != "" {
		script += "\n"
	}
	if dryRun || len(stmts) == 0 {
		return script, nil
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return "", i18n.Errorf("connexion à PostgreSQL impossible : %w", err)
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
		sets, qerr, err := runSQL(ctx, pc, s.sql, 0)
		if err != nil {
			return "", i18n.Errorf("échec de l'instruction :\n%s\n%w", s.sql, err)
		}
		if qerr != nil {
			rollback()
			return "", i18n.Errorf("échec de l'instruction :\n%s\n%w", s.sql, queryErrorText(qerr))
		}
		if s.single {
			var n int64
			if len(sets) > 0 {
				n = sets[0].RowsAffected
			}
			if n != 1 {
				rollback()
				return "", i18n.Errorf("%d lignes concernées au lieu d'une, modifications annulées :\n%s", n, s.sql)
			}
		}
	}
	if _, qerr, err := runSQL(ctx, pc, "COMMIT", 0); err != nil || qerr != nil {
		if err == nil {
			rollback()
			err = queryErrorText(qerr)
		}
		return "", i18n.Errorf("échec de la validation : %w", err)
	}
	return script, nil
}

func queryErrorText(q *QueryError) error {
	return pgErrorText(&pgconn.PgError{Message: q.Message, Detail: q.Detail, Hint: q.Hint})
}

// keyCondition identifies a row by its key columns.
func keyCondition(keys []string, values map[string]interface{}) (string, error) {
	conds := make([]string, len(keys))
	for i, k := range keys {
		v, ok := values[k]
		if !ok {
			return "", i18n.Errorf("valeur de la clé %s manquante", k)
		}
		switch {
		case k == "ctid" && len(keys) == 1:
			if v == nil {
				return "", i18n.Errorf("valeur de la clé %s manquante", k)
			}
			conds[i] = "ctid = " + literal(v) + "::tid"
		case v == nil:
			conds[i] = quoteIdent(k) + " IS NULL"
		default:
			conds[i] = quoteIdent(k) + " = " + literal(v)
		}
	}
	return strings.Join(conds, " AND "), nil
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
