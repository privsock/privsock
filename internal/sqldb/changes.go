package sqldb

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"privsock/internal/i18n"
)

// ChangeStatement is a statement of the data editor: its preview (values as
// literals, shown to the user) and what runs.
type ChangeStatement struct {
	Preview string
	SQL     string // with placeholders (the preview itself without them)
	Args    []any
	Single  bool // must affect exactly one row
}

// ChangeDialect is what BuildChanges needs from an engine.
type ChangeDialect struct {
	Quote   func(name string) string // identifier
	Literal func(v any) string       // cell value written into the preview
	// Placeholder is the n-th parameter of a statement (from 1) and Arg the
	// value sent for it; without Placeholder the statements run as
	// previewed, values written as literals.
	Placeholder func(n int) string
	Arg         func(v any) any
	// EmptyInsert inserts a row with every column at its default into the
	// table (qualified name).
	EmptyInsert func(table string) ChangeStatement
	// RowID is the pseudo-column identifying the rows of a table without
	// primary key ("" = none: such tables are not editable), never written;
	// as the only key, its condition is RowIDCondition(value).
	RowID          string
	RowIDCondition func(value string) string
}

// BuildChanges turns the changes of the data editor on table (qualified
// name; columns: its column names, in order; keys: the columns identifying a
// row) into statements, in order.
func BuildChanges(d ChangeDialect, table string, columns, keys []string, changes []RowChange) ([]ChangeStatement, error) {
	var skip []string
	if d.RowID != "" {
		skip = []string{d.RowID}
	}
	var stmts []ChangeStatement
	for _, ch := range changes {
		var args []any
		n := 0
		// value is a cell value in the statement: a placeholder (its argument
		// recorded) or the literal.
		value := func(v any) string {
			if d.Placeholder == nil {
				return d.Literal(v)
			}
			n++
			args = append(args, d.Arg(v))
			return d.Placeholder(n)
		}
		var st ChangeStatement
		switch ch.Kind {
		case "insert":
			cols := OrderedKeys(ch.Values, columns, skip...)
			if len(cols) == 0 {
				stmts = append(stmts, d.EmptyInsert(table))
				continue
			}
			names := make([]string, len(cols))
			lits := make([]string, len(cols))
			marks := make([]string, len(cols))
			for i, c := range cols {
				names[i], lits[i], marks[i] = d.Quote(c), d.Literal(ch.Values[c]), value(ch.Values[c])
			}
			head := fmt.Sprintf("INSERT INTO %s (%s)\nVALUES ", table, strings.Join(names, ", "))
			st = ChangeStatement{Preview: head + "(" + strings.Join(lits, ", ") + ");", SQL: head + "(" + strings.Join(marks, ", ") + ")"}
		case "update":
			cols := OrderedKeys(ch.Values, columns, skip...)
			if len(cols) == 0 {
				continue
			}
			setPrev := make([]string, len(cols))
			setSQL := make([]string, len(cols))
			for i, c := range cols {
				setPrev[i] = d.Quote(c) + " = " + d.Literal(ch.Values[c])
				setSQL[i] = d.Quote(c) + " = " + value(ch.Values[c])
			}
			wPrev, wSQL, err := d.keyCondition(keys, ch.Key, value)
			if err != nil {
				return nil, err
			}
			st = ChangeStatement{
				Preview: fmt.Sprintf("UPDATE %s\nSET %s\nWHERE %s;", table, strings.Join(setPrev, ", "), wPrev),
				SQL:     fmt.Sprintf("UPDATE %s SET %s WHERE %s", table, strings.Join(setSQL, ", "), wSQL),
				Single:  true}
		case "delete":
			wPrev, wSQL, err := d.keyCondition(keys, ch.Key, value)
			if err != nil {
				return nil, err
			}
			st = ChangeStatement{Preview: fmt.Sprintf("DELETE FROM %s\nWHERE %s;", table, wPrev),
				SQL: fmt.Sprintf("DELETE FROM %s WHERE %s", table, wSQL), Single: true}
		default:
			return nil, i18n.Errorf("db.unknown_change_type", ch.Kind)
		}
		if d.Placeholder == nil {
			st.SQL = st.Preview
		}
		st.Args = args
		stmts = append(stmts, st)
	}
	return stmts, nil
}

// keyCondition identifies a row by its key columns (or the row ID): the
// preview and the statement (value: placeholder or literal).
func (d ChangeDialect) keyCondition(keys []string, values map[string]any, value func(any) string) (string, string, error) {
	prev := make([]string, len(keys))
	conds := make([]string, len(keys))
	for i, k := range keys {
		v, ok := values[k]
		if !ok || (k == d.RowID && v == nil) {
			return "", "", i18n.Errorf("db.missing_value_key", k)
		}
		switch {
		case k == d.RowID && len(keys) == 1:
			prev[i] = d.RowIDCondition(d.Literal(v))
			conds[i] = d.RowIDCondition(value(v))
		case v == nil:
			prev[i] = d.Quote(k) + " IS NULL"
			conds[i] = prev[i]
		default:
			prev[i] = d.Quote(k) + " = " + d.Literal(v)
			conds[i] = d.Quote(k) + " = " + value(v)
		}
	}
	return strings.Join(prev, " AND "), strings.Join(conds, " AND "), nil
}

// ChangesScript is the preview of the statements, one per line.
func ChangesScript(stmts []ChangeStatement) string {
	previews := make([]string, len(stmts))
	for i, s := range stmts {
		previews[i] = s.Preview
	}
	script := strings.Join(previews, "\n")
	if script != "" {
		script += "\n"
	}
	return script
}

// ExecChanges runs the statements in one transaction on pool: a statement
// that fails, or that must change one row and does not, rolls everything
// back. beginError explains a transaction that cannot start (connection).
func ExecChanges(ctx context.Context, pool *sql.DB, stmts []ChangeStatement, beginError func(error) error) error {
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return beginError(err)
	}
	for _, s := range stmts {
		r, err := tx.ExecContext(ctx, s.SQL, s.Args...)
		if err != nil {
			_ = tx.Rollback()
			return i18n.Errorf("db.statement_failed", s.Preview, err)
		}
		if s.Single {
			if n, _ := r.RowsAffected(); n != 1 {
				_ = tx.Rollback()
				return i18n.Errorf("db.rows_affected_instead_one", n, s.Preview)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return i18n.Errorf("db.commit_failed", err)
	}
	return nil
}
