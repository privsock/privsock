package oracle

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sijms/go-ora/v2/network"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// Engine scenarios without an Oracle server: the fake driver of
// review_test.go answers the dictionary queries and records the SQL and the
// bind arguments the engine sends.

// fakeTable answers the dictionary queries of tableDetails for APP.ITEMS
// (columns ID, NAME, "note", "A (B)"), with the primary key pk (none when empty).
func fakeTable(pk ...string) func(string, []any) ([]string, [][]driver.Value, error) {
	return func(q string, args []any) ([]string, [][]driver.Value, error) {
		switch {
		case strings.Contains(q, "FROM all_objects"):
			return []string{"OBJECT_TYPE"}, [][]driver.Value{{"TABLE"}}, nil
		case strings.Contains(q, "FROM all_tab_cols"):
			col := func(name, typ string, pos int64) []driver.Value {
				return []driver.Value{name, typ, int64(22), nil, nil, int64(0), nil, "Y", nil, pos, "NO"}
			}
			return []string{"COLUMN_NAME", "DATA_TYPE", "DATA_LENGTH", "DATA_PRECISION", "DATA_SCALE", "CHAR_LENGTH", "CHAR_USED",
					"NULLABLE", "DATA_DEFAULT", "COLUMN_ID", "VIRTUAL_COLUMN"},
				[][]driver.Value{col("ID", "NUMBER", 1), col("NAME", "VARCHAR2", 2), col("note", "VARCHAR2", 3), col("A (B)", "VARCHAR2", 4)}, nil
		case strings.Contains(q, "FROM all_constraints c LEFT JOIN"):
			var rows [][]driver.Value
			for _, c := range pk {
				rows = append(rows, []driver.Value{"PK_ITEMS", "P", nil, nil, nil, c})
			}
			return []string{"CONSTRAINT_NAME", "CONSTRAINT_TYPE", "COND", "R_OWNER", "R_CONSTRAINT_NAME", "COLUMN_NAME"}, rows, nil
		case strings.HasPrefix(q, "SELECT COUNT(*)"):
			return []string{"COUNT(*)"}, [][]driver.Value{{int64(42)}}, nil
		}
		return nil, nil, nil
	}
}

// fakeTab is tab "t" of a manager whose pool goes through d.
func fakeTab(t *testing.T, d *fakeDriver) *Manager {
	t.Helper()
	m := NewManager()
	m.tabs.Put("t", &tab{pool: sql.OpenDB(d)})
	t.Cleanup(func() { m.CloseAll() })
	return m
}

// statements are the calls that changed data (the dictionary queries and
// DBMS_OUTPUT reads left out).
func (d *fakeDriver) statements() []fakeCall {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []fakeCall
	for _, c := range d.calls {
		if strings.HasPrefix(c.query, "SELECT") || strings.Contains(c.query, "DBMS_OUTPUT") {
			continue
		}
		out = append(out, c)
	}
	return out
}

func (d *fakeDriver) counts() (begins, commits, rollbacks int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.begins, d.commits, d.rollback
}

func wantCalls(t *testing.T, got, want []fakeCall) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("calls:\n%q\nwant\n%q", got, want)
	}
	for i := range got {
		if got[i].query != want[i].query || !reflect.DeepEqual(got[i].args, want[i].args) {
			t.Fatalf("call %d:\n%q %#v\nwant\n%q %#v", i, got[i].query, got[i].args, want[i].query, want[i].args)
		}
	}
}

// Without a primary key the rows are identified by ROWID (CHARTOROWID of
// the text read by the editor); the binds follow the placeholders, values
// first, in the order of the table columns; one transaction.
func TestApplyChangesROWID(t *testing.T) {
	d := &fakeDriver{query: fakeTable()}
	m := fakeTab(t, d)
	changes := []sqldb.RowChange{
		{Kind: "update", Key: map[string]any{"ROWID": "AAAR3sAAEAAAACXAAA"}, Values: map[string]any{"note": "it's ?", "NAME": nil, "ROWID": "ignored"}},
		{Kind: "delete", Key: map[string]any{"ROWID": "AAAR3sAAEAAAACXAAB"}},
		{Kind: "insert", Values: map[string]any{"note": float64(2), "NAME": "n", "ROWID": "ignored"}},
		{Kind: "insert", Values: map[string]any{}},
	}
	preview, err := m.ApplyChanges("t", "", "APP", "ITEMS", changes, true)
	if err != nil {
		t.Fatal(err)
	}
	wantPreview := `UPDATE APP.ITEMS
SET NAME = NULL, "note" = 'it''s ?'
WHERE ROWID = CHARTOROWID('AAAR3sAAEAAAACXAAA');
DELETE FROM APP.ITEMS
WHERE ROWID = CHARTOROWID('AAAR3sAAEAAAACXAAB');
INSERT INTO APP.ITEMS (NAME, "note")
VALUES ('n', '2');
INSERT INTO APP.ITEMS (ID) VALUES (DEFAULT);
`
	if preview != wantPreview {
		t.Fatalf("preview:\n%s\nwant\n%s", preview, wantPreview)
	}
	if len(d.statements()) != 0 {
		t.Fatalf("dry run sent %q", d.statements())
	}
	if _, err := m.ApplyChanges("t", "", "APP", "ITEMS", changes, false); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, d.statements(), []fakeCall{
		{`UPDATE APP.ITEMS SET NAME = :1, "note" = :2 WHERE ROWID = CHARTOROWID(:3)`, []any{nil, "it's ?", "AAAR3sAAEAAAACXAAA"}},
		{`DELETE FROM APP.ITEMS WHERE ROWID = CHARTOROWID(:1)`, []any{"AAAR3sAAEAAAACXAAB"}},
		{"INSERT INTO APP.ITEMS (NAME, \"note\")\nVALUES (:1, :2)", []any{"n", "2"}},
		{"INSERT INTO APP.ITEMS (ID) VALUES (DEFAULT)", []any{}},
	})
	if b, c, r := d.counts(); b != 1 || c != 1 || r != 0 {
		t.Fatalf("transactions: %d begins, %d commits, %d rollbacks", b, c, r)
	}

	// A ROWID is required.
	_, err = m.ApplyChanges("t", "", "APP", "ITEMS", []sqldb.RowChange{{Kind: "delete", Key: map[string]any{"ROWID": nil}}}, true)
	if err == nil || err.Error() != i18n.Tf("db.missing_value_key", "ROWID") {
		t.Fatalf("missing ROWID: %v", err)
	}
}

// With a composite primary key, a NULL part is compared with IS NULL (no
// placeholder: the numbering goes on); a change that does not hit exactly
// one row rolls everything back.
func TestApplyChangesPrimaryKey(t *testing.T) {
	d := &fakeDriver{query: fakeTable("ID", "NAME")}
	d.affected = func(q string) int64 {
		if strings.Contains(q, "DELETE") {
			return 0 // the row is gone
		}
		return 1
	}
	m := fakeTab(t, d)
	changes := []sqldb.RowChange{
		{Kind: "update", Key: map[string]any{"ID": "1", "NAME": nil}, Values: map[string]any{"note": "x", "ID": float64(7)}},
		{Kind: "delete", Key: map[string]any{"ID": "2", "NAME": "b"}},
	}
	_, err := m.ApplyChanges("t", "", "APP", "ITEMS", changes, false)
	if err == nil || !strings.Contains(err.Error(), "DELETE FROM APP.ITEMS\nWHERE ID = '2' AND NAME = 'b';") {
		t.Fatalf("err = %v", err)
	}
	wantCalls(t, d.statements(), []fakeCall{
		{`UPDATE APP.ITEMS SET ID = :1, "note" = :2 WHERE ID = :3 AND NAME IS NULL`, []any{"7", "x", "1"}},
		{`DELETE FROM APP.ITEMS WHERE ID = :1 AND NAME = :2`, []any{"2", "b"}},
	})
	if b, c, r := d.counts(); b != 1 || c != 0 || r != 1 {
		t.Fatalf("transactions: %d begins, %d commits, %d rollbacks", b, c, r)
	}
	// A key column missing from the change.
	_, err = m.ApplyChanges("t", "", "APP", "ITEMS", []sqldb.RowChange{{Kind: "delete", Key: map[string]any{"ID": "2"}}}, true)
	if err == nil || err.Error() != i18n.Tf("db.missing_value_key", "NAME") {
		t.Fatalf("missing key part: %v", err)
	}
}

// The page of the data editor: ROWID read first (hidden) without a primary
// key, ordered by the key otherwise, OFFSET / FETCH NEXT paging, the count
// with the same filter; a filter cannot chain a statement.
func TestTableDataPaging(t *testing.T) {
	d := &fakeDriver{query: fakeTable("ID")}
	m := fakeTab(t, d)
	page, err := m.TableData("t", "", "APP", "ITEMS", sqldb.DataRequest{Where: "NAME = 'a;b'", Limit: 5, Offset: 10})
	if err != nil {
		t.Fatal(err)
	}
	if page.SQL != "SELECT t.* FROM APP.ITEMS t\nWHERE NAME = 'a;b'\nORDER BY ID\nOFFSET 10 ROWS\nFETCH NEXT 5 ROWS ONLY" ||
		!page.Editable || page.HiddenCtid || !slices.Equal(page.KeyColumns, []string{"ID"}) || page.Total != 42 {
		t.Fatalf("page %+v", page)
	}
	d.mu.Lock()
	counted := slices.ContainsFunc(d.calls, func(c fakeCall) bool { return c.query == "SELECT COUNT(*) FROM APP.ITEMS t\nWHERE NAME = 'a;b'" })
	d.mu.Unlock()
	if !counted {
		t.Fatal("count query not sent with the filter")
	}

	d = &fakeDriver{query: fakeTable()}
	m = fakeTab(t, d)
	page, err = m.TableData("t", "", "APP", "ITEMS", sqldb.DataRequest{OrderBy: `"note" DESC`})
	if err != nil {
		t.Fatal(err)
	}
	if page.SQL != "SELECT ROWIDTOCHAR(t.ROWID) AS \"ROWID\", t.* FROM APP.ITEMS t\nORDER BY \"note\" DESC\nFETCH NEXT 500 ROWS ONLY" ||
		!page.Editable || !page.HiddenCtid || !slices.Equal(page.KeyColumns, []string{"ROWID"}) {
		t.Fatalf("page without key %+v", page)
	}
	if _, err := m.TableData("t", "", "APP", "ITEMS", sqldb.DataRequest{Where: "1=1; DROP TABLE x"}); err == nil || err.Error() != i18n.T("oracle.one_statement_only") {
		t.Fatalf("chained statement: %v", err)
	}
}

// DBMS_OUTPUT lines become the notices of the statement; compilation errors
// of a PL/SQL unit (ORA-24344) are read from the dictionary as notices, the
// statement itself succeeds.
func TestConsoleOutputAndCompileErrors(t *testing.T) {
	d := &fakeDriver{exec: func(q string) error {
		if strings.HasPrefix(q, "CREATE OR REPLACE PROCEDURE") {
			return &network.OracleError{ErrCode: 24344, ErrMsg: "ORA-24344: success with compilation error"}
		}
		return nil
	}}
	d.query = func(q string, args []any) ([]string, [][]driver.Value, error) {
		if strings.Contains(q, "_errors") {
			return []string{"LINE", "POSITION", "TEXT"}, [][]driver.Value{{int64(1), int64(26), "PLS-00201: identifier 'X' must be declared\n"}}, nil
		}
		return nil, nil, nil
	}
	m, _ := fakeConsole(t, d)
	d.output = []string{"hello", "", "wörld 🎉"}
	res, err := m.Query(context.Background(), "t", "c", "", "BEGIN DBMS_OUTPUT.PUT_LINE('hello'); END;\n/\n", 10)
	if err != nil || res.Error != nil || len(res.Sets) != 1 || res.Sets[0].Command != "PL/SQL" {
		t.Fatalf("%+v %v", res, err)
	}
	if !slices.Equal(res.Notices, []string{"hello", "", "wörld 🎉"}) {
		t.Fatalf("notices %q", res.Notices)
	}

	for _, c := range []struct{ script, query string }{
		{"CREATE OR REPLACE PROCEDURE app.p AS BEGIN x; END;\n/", "all_errors"},
		{"CREATE OR REPLACE PROCEDURE \"MyProc\" AS BEGIN x; END;\n/", "user_errors"},
	} {
		d.mu.Lock()
		d.calls = nil
		d.mu.Unlock()
		res, err = m.Query(context.Background(), "t", "c", "", c.script, 10)
		if err != nil || res.Error != nil || res.Sets[0].Command != "CREATE PROCEDURE" {
			t.Fatalf("%s: %+v %v", c.script, res, err)
		}
		name := map[string]string{"all_errors": "P", "user_errors": "MyProc"}[c.query]
		if want := "PROCEDURE " + name + ", 1:26: PLS-00201: identifier 'X' must be declared"; !slices.Equal(res.Notices, []string{want}) {
			t.Fatalf("notices %q, want %q", res.Notices, want)
		}
		d.mu.Lock()
		var asked []any
		for _, call := range d.calls {
			if strings.Contains(call.query, c.query) {
				asked = call.args
			}
		}
		d.mu.Unlock()
		want := []any{"PROCEDURE", name}
		if c.query == "all_errors" {
			want = append(want, "APP")
		}
		if !reflect.DeepEqual(asked, want) {
			t.Fatalf("%s asked with %#v, want %#v", c.query, asked, want)
		}
	}
}

// Manual transactions: a COMMIT typed in the console ends the transaction and
// a new one starts; Commit / Rollback of the interface do the same; back to
// auto-commit the open transaction is committed.
func TestManualTransactionLifecycle(t *testing.T) {
	d := &fakeDriver{exec: func(string) error { return nil }}
	m, c := fakeConsole(t, d)
	ctx := context.Background()
	if err := m.SetAutoCommit("t", "c", false); err != nil {
		t.Fatal(err)
	}
	step := func(what string, res sqldb.QueryResult, err error, status string, begins, commits, rollbacks int) {
		t.Helper()
		if err != nil || res.Error != nil || res.TxStatus != status {
			t.Fatalf("%s: %+v %v", what, res, err)
		}
		if b, cm, r := d.counts(); b != begins || cm != commits || r != rollbacks {
			t.Fatalf("%s: %d begins, %d commits, %d rollbacks; want %d, %d, %d", what, b, cm, r, begins, commits, rollbacks)
		}
		if c.tx == nil {
			t.Fatalf("%s: no transaction open for the next statement", what)
		}
	}
	res, err := m.Query(ctx, "t", "c", "", "INSERT INTO t VALUES (1)", 10)
	step("insert", res, err, "transaction", 1, 0, 0)
	// COMMIT typed: sent to the server in the transaction, which is then
	// released (rollback of the driver's state) and replaced.
	res, err = m.Query(ctx, "t", "c", "", "INSERT INTO t VALUES (2);\nCOMMIT", 10)
	step("typed commit", res, err, "idle", 2, 0, 1)
	if s := d.statements(); s[len(s)-1].query != "COMMIT" {
		t.Fatalf("COMMIT not sent: %q", s)
	}
	res, err = m.Query(ctx, "t", "c", "", "UPDATE t SET a = 3", 10)
	step("update", res, err, "transaction", 2, 0, 1)
	res, err = m.Commit("t", "c")
	step("commit", res, err, "idle", 3, 1, 1)
	if res.Sets[0].Command != "COMMIT" {
		t.Fatalf("commit result %+v", res)
	}
	res, err = m.Query(ctx, "t", "c", "", "DELETE FROM t", 10)
	step("delete", res, err, "transaction", 3, 1, 1)
	res, err = m.Rollback("t", "c")
	step("rollback", res, err, "idle", 4, 1, 2)
	res, err = m.Query(ctx, "t", "c", "", "ROLLBACK TO SAVEPOINT s", 10)
	step("rollback to savepoint", res, err, "transaction", 4, 1, 2)
	if err := m.SetAutoCommit("t", "c", true); err != nil {
		t.Fatal(err)
	}
	if b, cm, _ := d.counts(); b != 4 || cm != 2 || c.tx != nil || !c.auto {
		t.Fatalf("back to auto-commit: %d begins, %d commits, tx %v", b, cm, c.tx != nil)
	}
	// Nothing to end in auto-commit.
	if res, err := m.Commit("t", "c"); err != nil || len(res.Sets) != 0 {
		t.Fatalf("commit in auto-commit %+v %v", res, err)
	}
}

// create_index quotes the chosen columns that exist in the table, whatever
// their characters; expressions stay as written.
func TestCreateIndexQuotesColumns(t *testing.T) {
	d := &fakeDriver{query: fakeTable()}
	m := fakeTab(t, d)
	q, err := m.BuildSQL("t", sqldb.Operation{Kind: "create_index", Schema: "APP", Name: "ITEMS", NewName: "IX", IndexColumns: []string{"A (B)", "note", "NAME", "UPPER(NAME)"}})
	if err != nil || q != `CREATE INDEX APP.IX ON APP.ITEMS ("A (B)", "note", NAME, UPPER(NAME));`+"\n" {
		t.Fatalf("%q %v", q, err)
	}
}

// Operations Oracle has no equivalent for are refused.
func TestUnsupportedOperations(t *testing.T) {
	m := fakeTab(t, &fakeDriver{})
	for _, kind := range []string{"create_database", "drop_database", "rename_database", "alter_database_owner", "create_schema", "rename_schema", "rename_role"} {
		_, err := m.BuildSQL("t", sqldb.Operation{Kind: kind, Name: "x", NewName: "y"})
		if err == nil || err.Error() != i18n.Tf("oracle.operation_not_supported", kind) {
			t.Errorf("%s: %v", kind, err)
		}
	}
}
