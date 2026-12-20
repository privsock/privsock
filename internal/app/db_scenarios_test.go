package app

import (
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/mysql/mysqltest"
	"privsock/internal/sqldb"
)

// Cross-engine scenarios of the database tab, through the bindings the
// interface calls (DBOpen, explorer, consoles, data editor, administration,
// DBClose), run on each engine that has a server in the test process:
// PostgreSQL (embedded server) and MySQL (go-mysql-server).

// dbCase is an engine of the scenarios.
type dbCase struct {
	name    string
	dialect string
	db      string // database of the calls
	schema  string // schema of the tables (MySQL: the database)
	// start points PRIVSOCK_DB_DEV at the server (skips without one).
	start func(t *testing.T)
	// prepare creates db (empty) through the tab.
	prepare func(t *testing.T, a *App, tab string)
	fixture string // tables of the conformance suite, run on db
	// Values sent by the data editor, as the grid shows them.
	bin, ts string
	// sleep is a statement that runs 30 s; running tells, from another
	// console, whether it is running on the server.
	sleep   string
	running string
	// Console scripts and their expected command tags.
	script     string
	scriptTags []string
	notice     string // expected in the notices of the script
	explain    string // what the console's EXPLAIN sends
	quote      func(string) string
	// Administration: hostile names, a short text type, the operations
	// the engine refuses.
	names       []string
	textType    string
	unsupported []string
}

// dbCases are the engines of the scenarios.
func dbCases() []dbCase {
	return []dbCase{
		{
			name: "postgres", dialect: sqldb.DialectPostgres, db: "privsock_conf", schema: "public",
			start: func(t *testing.T) { devDB(t, "postgres") },
			prepare: func(t *testing.T, a *App, tab string) {
				dbExec(t, a, tab, "", "DROP DATABASE IF EXISTS privsock_conf WITH (FORCE)")
				dbExec(t, a, tab, "", "CREATE DATABASE privsock_conf")
				// The grid shows timestamptz in the session time zone.
				dbExec(t, a, tab, "", "ALTER DATABASE privsock_conf SET timezone TO 'Europe/Paris'")
				t.Cleanup(func() {
					if a.dbOpen(tab) {
						_, _ = a.DBExec(tab, "", "DROP DATABASE IF EXISTS privsock_conf WITH (FORCE)")
					}
				})
			},
			fixture: `
CREATE TABLE conf (
    k1 int NOT NULL,
    k2 text NOT NULL,
    bin bytea,
    ts timestamptz,
    "o""d` + "`" + `d" text,
    n numeric(10,2),
    PRIMARY KEY (k1, k2)
);
INSERT INTO conf VALUES
    (1, 'a', '\x00ff', '2024-01-02 03:04:05+01', 'plain', 1.50),
    (1, 'it''s 🎉 "q"', NULL, NULL, NULL, NULL),
    (2, E'back\\slash', '\x', '2024-07-01 12:00:00+02', 'x', 2);
CREATE TABLE dup (a int, b text);
INSERT INTO dup VALUES (1, 'x'), (1, 'x');
CREATE TABLE half (k1 int NOT NULL, k2 int, v text, UNIQUE (k1, k2));
INSERT INTO half VALUES (1, NULL, 'a'), (1, NULL, 'b');
`,
			bin:        `\x00ff5c27e29c93`,
			ts:         "2024-02-29 23:59:59.123456+01",
			sleep:      "SELECT pg_sleep(30)",
			running:    "SELECT count(*) FROM pg_stat_activity WHERE query = 'SELECT pg_sleep(30)' AND state = 'active'",
			script:     "SELECT 1 AS a;\nUPDATE conf SET n = n WHERE k1 = 1;\nDO $$ BEGIN RAISE NOTICE 'hello %', 42; END $$",
			scriptTags: []string{"SELECT 1", "UPDATE 2", "DO"},
			notice:     "NOTICE:  hello 42",
			explain:    "EXPLAIN SELECT * FROM conf WHERE k1 = 1",
			quote:      func(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` },
			names:      []string{`a"b`, "a`b", "x; DROP", "ünï 🎉", "trail ", "Upper"},
			textType:   "text",
		},
		{
			name: "mysql", dialect: sqldb.DialectMySQL, db: "conf", schema: "conf",
			start: func(t *testing.T) {
				s, err := mysqltest.StartWithAccounts("127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = s.Stop() })
				host, port, _ := net.SplitHostPort(s.Addr)
				t.Setenv("PRIVSOCK_DB_DEV", "dialect=mysql host="+host+" port="+port+" user=root")
			},
			prepare: func(t *testing.T, a *App, tab string) {
				dbExec(t, a, tab, "", "CREATE DATABASE conf")
			},
			fixture: "CREATE TABLE conf (k1 INT NOT NULL, k2 VARCHAR(64) NOT NULL, bin BLOB, ts DATETIME(6), `o\"d``d` TEXT, n DECIMAL(10,2), PRIMARY KEY (k1, k2));\n" +
				"INSERT INTO conf VALUES (1, 'a', 'AB', '2024-01-02 03:04:05', 'plain', 1.50), (1, 'it''s 🎉 \"q\"', NULL, NULL, NULL, NULL), (2, 'back\\\\slash', '', '2024-07-01 12:00:00', 'x', 2);\n" +
				"CREATE TABLE dup (a INT, b TEXT);\n" +
				"INSERT INTO dup VALUES (1, 'x'), (1, 'x');\n" +
				"CREATE TABLE half (k1 INT NOT NULL, k2 INT, v TEXT, UNIQUE KEY (k1, k2));\n" +
				"INSERT INTO half VALUES (1, NULL, 'a'), (1, NULL, 'b');\n",
			bin:        "0x0001275C22F09F8E89FF", // hex literal: bytes that are not UTF-8 (FF) survive
			ts:         "2024-02-29 23:59:59.123456",
			sleep:      "SELECT SLEEP(30)",
			running:    "SELECT COUNT(*) FROM information_schema.PROCESSLIST WHERE INFO = 'SELECT SLEEP(30)'",
			script:     "SELECT 1 AS a;\nUPDATE conf SET n = n WHERE k1 = 1;\nSELECT 1/0",
			scriptTags: []string{"SELECT 1", "UPDATE 2", "SELECT 1"},
			notice:     "1365",
			// The console's EXPLAIN ANALYZE: go-mysql-server answers a plain
			// EXPLAIN with the text "NULL" in a numeric column, which the
			// driver refuses (real servers send NULL).
			explain: "EXPLAIN ANALYZE SELECT * FROM conf WHERE k1 = 1",
			quote:   func(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" },
			// MySQL identifiers: BMP characters only, no trailing space.
			names:       []string{`a"b`, "a`b", "x; DROP", "ünïcödé", "a'b", "Upper"},
			textType:    "VARCHAR(20)",
			unsupported: []string{"create_schema", "drop_schema", "rename_schema", "rename_database", "alter_database_owner", "drop_sequence", "drop_matview", "refresh_matview"},
		},
	}
}

// openCase starts the engine's server and opens tab on it with the fixture.
func openCase(t *testing.T, c dbCase, tab string) *App {
	t.Helper()
	a := newTestApp(t)
	c.start(t)
	info, err := a.DBOpen(tab, DevDBConnection)
	if err != nil {
		t.Fatal(err)
	}
	if info.Dialect != c.dialect || info.Version == "" {
		t.Fatalf("server info %+v", info)
	}
	t.Cleanup(func() { a.DBClose(tab) })
	c.prepare(t, a, tab)
	dbExec(t, a, tab, c.db, c.fixture)
	return a
}

// dbExec runs administration SQL through the binding and fails on any error.
func dbExec(t *testing.T, a *App, tab, db, sql string) sqldb.QueryResult {
	t.Helper()
	res, err := a.DBExec(tab, db, sql)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	if res.Error != nil {
		t.Fatalf("%s: %s", sql, res.Error.Message)
	}
	return res
}

// dbQuery runs a script in a console and fails on any error.
func dbQuery(t *testing.T, a *App, tab, console, db, sql string) sqldb.QueryResult {
	t.Helper()
	res, err := a.DBQuery(tab, console, db, sql)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	if res.Error != nil {
		t.Fatalf("%s: %s", sql, res.Error.Message)
	}
	return res
}

// dbScalar is the single value of a query, "NULL" for NULL.
func dbScalar(t *testing.T, a *App, tab, db, sql string) string {
	t.Helper()
	res := dbQuery(t, a, tab, "scalar", db, sql)
	if len(res.Sets) != 1 || len(res.Sets[0].Rows) != 1 {
		t.Fatalf("%s: %+v", sql, res.Sets)
	}
	return cell(res.Sets[0].Rows[0][0])
}

// gridRow is a row of the data editor by column name.
type gridRow map[string]*string

// tableRows reads a whole table through the data editor, the rows by key
// (the values of keys joined), and the page itself.
func tableRows(t *testing.T, a *App, tab string, c dbCase, table string, keys ...string) (map[string]gridRow, sqldb.TableData) {
	t.Helper()
	page, err := a.DBTableData(tab, c.db, c.schema, table, sqldb.DataRequest{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]gridRow{}
	for _, r := range page.Result.Rows {
		row := gridRow{}
		for i, col := range page.Result.Columns {
			row[col.Name] = r[i]
		}
		var k []string
		for _, key := range keys {
			k = append(k, cell(row[key]))
		}
		out[strings.Join(k, "|")] = row
	}
	return out, page
}

func rowKey(k map[string]any) string { return fmt.Sprint(k["k1"]) + "|" + fmt.Sprint(k["k2"]) }

// sameIndexColumns compares the columns of an index with names; the
// explorer may show them as SQL (PostgreSQL quotes the names that need it).
func sameIndexColumns(got, want []string, quote func(string) string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] && got[i] != quote(want[i]) {
			return false
		}
	}
	return true
}

func sameCells(a, b gridRow) bool {
	return maps.EqualFunc(a, b, func(x, y *string) bool { return cell(x) == cell(y) && (x == nil) == (y == nil) })
}

// The data editor on a table with a composite key, binary and time values,
// quotes, backslashes and emoji in keys and values: each update changes
// exactly one row and reading it back gives what was sent.
func TestDBConformanceDataEditor(t *testing.T) {
	for _, c := range dbCases() {
		t.Run(c.name, func(t *testing.T) {
			a := openCase(t, c, "conf")
			odd := "o\"d`d"

			// The explorer sees the tables, the composite key and the columns.
			objs, err := a.DBObjects("conf", c.db, c.schema)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, r := range objs.Relations {
				names = append(names, r.Name)
			}
			for _, want := range []string{"conf", "dup", "half"} {
				if !slices.Contains(names, want) {
					t.Fatalf("%s not listed: %v", want, names)
				}
			}
			d, err := a.DBTableDetails("conf", c.db, c.schema, "conf")
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(d.PrimaryKey, []string{"k1", "k2"}) || len(d.Columns) != 6 || d.Columns[4].Name != odd {
				t.Fatalf("details %+v", d)
			}

			rows, page := tableRows(t, a, "conf", c, "conf", "k1", "k2")
			if !page.Editable || page.HiddenCtid || !slices.Equal(page.KeyColumns, []string{"k1", "k2"}) || page.Total != 3 || len(rows) != 3 {
				t.Fatalf("page %+v", page)
			}
			keys := []map[string]any{
				{"k1": "1", "k2": "a"},
				{"k1": "1", "k2": `it's 🎉 "q"`},
				{"k1": "2", "k2": `back\slash`},
			}
			for _, k := range keys {
				if rows[rowKey(k)] == nil {
					t.Fatalf("row %v not read back: %v", k, slices.Collect(maps.Keys(rows)))
				}
			}

			text := `it's "q" \ \\ 🎉 é ; -- /* x */`
			updates := []struct {
				key    map[string]any
				column string
				value  any
			}{
				{keys[0], odd, text},
				{keys[1], odd, text},
				{keys[2], "bin", c.bin},
				{keys[1], "bin", c.bin},
				{keys[0], "ts", c.ts},
				{keys[1], "ts", c.ts},
				{keys[0], "n", "12.34"},
				{keys[0], odd, nil},
				{keys[2], "ts", nil},
			}
			for _, u := range updates {
				before, _ := tableRows(t, a, "conf", c, "conf", "k1", "k2")
				ch := []sqldb.RowChange{{Kind: "update", Key: u.key, Values: map[string]any{u.column: u.value}}}
				if _, err := a.DBApplyChanges("conf", c.db, c.schema, "conf", ch, false); err != nil {
					t.Fatalf("update %s of %v: %v", u.column, u.key, err)
				}
				after, _ := tableRows(t, a, "conf", c, "conf", "k1", "k2")
				for k, row := range before {
					got := after[k]
					if k != rowKey(u.key) {
						if !sameCells(row, got) {
							t.Fatalf("update %s of %v changed row %s: %v → %v", u.column, u.key, k, row, got)
						}
						continue
					}
					for col := range row {
						switch {
						case col != u.column && cell(row[col]) != cell(got[col]):
							t.Fatalf("update %s changed %s too", u.column, col)
						case col == u.column && u.value == nil && got[col] != nil:
							t.Fatalf("%s not NULL: %q", col, cell(got[col]))
						case col == u.column && u.value != nil && (got[col] == nil || *got[col] != u.value):
							t.Fatalf("%s read back %q, sent %q", col, cell(got[col]), u.value)
						}
					}
				}
				// The same value again: one row matched, nothing changed (MySQL:
				// ClientFoundRows).
				if _, err := a.DBApplyChanges("conf", c.db, c.schema, "conf", ch, false); err != nil {
					t.Fatalf("update %s of %v to the same value: %v", u.column, u.key, err)
				}
			}

			// A key column changes: the row moves to its new key.
			moved := map[string]any{"k1": "1", "k2": "nouveau 🎉 'k' \\"}
			ch := []sqldb.RowChange{{Kind: "update", Key: keys[1], Values: map[string]any{"k2": moved["k2"]}}}
			if _, err := a.DBApplyChanges("conf", c.db, c.schema, "conf", ch, false); err != nil {
				t.Fatal(err)
			}
			after, _ := tableRows(t, a, "conf", c, "conf", "k1", "k2")
			if after[rowKey(keys[1])] != nil || after[rowKey(moved)] == nil || cell(after[rowKey(moved)][odd]) != text || len(after) != 3 {
				t.Fatalf("key change: %v", after)
			}

			// Insert and delete with hostile values, in one transaction.
			ch = []sqldb.RowChange{
				{Kind: "insert", Values: map[string]any{"k1": float64(3), "k2": `x'); DROP TABLE conf; --`, odd: text, "bin": c.bin, "ts": c.ts}},
				{Kind: "delete", Key: keys[0]},
			}
			preview, err := a.DBApplyChanges("conf", c.db, c.schema, "conf", ch, true)
			if err != nil || !strings.Contains(preview, "INSERT INTO") || !strings.Contains(preview, "DELETE FROM") {
				t.Fatalf("preview %q %v", preview, err)
			}
			if _, err := a.DBApplyChanges("conf", c.db, c.schema, "conf", ch, false); err != nil {
				t.Fatal(err)
			}
			after, _ = tableRows(t, a, "conf", c, "conf", "k1", "k2")
			ins := after["3|x'); DROP TABLE conf; --"]
			if after[rowKey(keys[0])] != nil || ins == nil || cell(ins[odd]) != text || cell(ins["bin"]) != c.bin || cell(ins["ts"]) != c.ts || len(after) != 3 {
				t.Fatalf("after insert / delete: %v", after)
			}

			// A change on a row that is gone rolls everything back.
			ch = []sqldb.RowChange{
				{Kind: "update", Key: keys[2], Values: map[string]any{"n": "99"}},
				{Kind: "delete", Key: keys[0]},
			}
			if _, err := a.DBApplyChanges("conf", c.db, c.schema, "conf", ch, false); err == nil {
				t.Fatal("change of a deleted row accepted")
			}
			if got := dbScalar(t, a, "conf", c.db, "SELECT n FROM conf WHERE k1 = 2"); got != "2.00" {
				t.Fatalf("not rolled back: n = %s", got)
			}
		})
	}
}

// Rows without a key: PostgreSQL identifies them by ctid (one of two equal
// rows changes), MySQL leaves the table read-only. A unique key with a
// nullable column is not a key (two rows may hold the same values).
func TestDBConformanceNoKey(t *testing.T) {
	for _, c := range dbCases() {
		t.Run(c.name, func(t *testing.T) {
			a := openCase(t, c, "nokey")
			for _, table := range []string{"dup", "half"} {
				value := map[string]string{"dup": "b", "half": "v"}[table]
				_, page := tableRows(t, a, "nokey", c, table)
				if len(page.Result.Rows) != 2 {
					t.Fatalf("%s: rows %v", table, page.Result.Rows)
				}
				if c.dialect == sqldb.DialectMySQL {
					if page.Editable || len(page.KeyColumns) != 0 {
						t.Fatalf("%s editable without a key: %+v", table, page)
					}
					ch := []sqldb.RowChange{{Kind: "update", Key: map[string]any{"a": "1"}, Values: map[string]any{value: "y"}}}
					_, err := a.DBApplyChanges("nokey", c.db, c.schema, table, ch, false)
					wantErr(t, err, i18n.Tf("db.not_editable_no_primary", c.schema, table))
					continue
				}
				if !page.Editable || !page.HiddenCtid || !slices.Equal(page.KeyColumns, []string{"ctid"}) || page.Result.Columns[0].Name != "ctid" {
					t.Fatalf("%s: page %+v", table, page)
				}
				ctid := cell(page.Result.Rows[0][0])
				ch := []sqldb.RowChange{{Kind: "update", Key: map[string]any{"ctid": ctid}, Values: map[string]any{value: "y"}}}
				if _, err := a.DBApplyChanges("nokey", c.db, c.schema, table, ch, false); err != nil {
					t.Fatalf("%s: %v", table, err)
				}
				got := dbScalar(t, a, "nokey", c.db, "SELECT string_agg("+value+", ',' ORDER BY "+value+") FROM "+table)
				if want := map[string]string{"dup": "x,y", "half": "b,y"}[table]; table == "half" && got != "a,y" && got != "b,y" || table == "dup" && got != want {
					t.Fatalf("%s after the update of one row: %s", table, got)
				}
				// The old ctid is gone (the row moved): the same change fails.
				if _, err := a.DBApplyChanges("nokey", c.db, c.schema, table, ch, false); err == nil {
					t.Fatalf("%s: a stale ctid matched a row", table)
				}
			}
		})
	}
}

// Consoles: a script gives one result per statement with the notices or
// warnings, manual transactions commit and roll back, a long statement is
// canceled once it runs on the server, errors point into the editor text,
// EXPLAIN gives a plan.
func TestDBConformanceConsoles(t *testing.T) {
	for _, c := range dbCases() {
		t.Run(c.name, func(t *testing.T) {
			a := openCase(t, c, "cons")

			res := dbQuery(t, a, "cons", "c1", c.db, c.script)
			var tags []string
			for _, s := range res.Sets {
				tags = append(tags, s.Command)
			}
			if !slices.Equal(tags, c.scriptTags) || res.TxStatus != "idle" {
				t.Fatalf("script results %q (%+v)", tags, res)
			}
			if !slices.ContainsFunc(res.Notices, func(n string) bool { return strings.Contains(n, c.notice) }) {
				t.Fatalf("notices %q, want %q", res.Notices, c.notice)
			}

			// Manual transactions, seen from another console.
			count := func() string { return dbScalar(t, a, "cons", c.db, "SELECT COUNT(*) FROM dup") }
			if err := a.DBSetAutoCommit("cons", "tx", false); err != nil {
				t.Fatal(err)
			}
			res = dbQuery(t, a, "cons", "tx", c.db, "INSERT INTO dup VALUES (5, 'tx')")
			if res.TxStatus != "transaction" || count() != "2" {
				t.Fatalf("uncommitted row: status %q, count %s", res.TxStatus, count())
			}
			if res, err := a.DBRollback("cons", "tx"); err != nil || res.TxStatus != "idle" || res.Error != nil {
				t.Fatalf("rollback %+v %v", res, err)
			}
			if count() != "2" {
				t.Fatal("rolled back row kept")
			}
			dbQuery(t, a, "cons", "tx", c.db, "INSERT INTO dup VALUES (5, 'tx')")
			if res, err := a.DBCommit("cons", "tx"); err != nil || res.TxStatus != "idle" || res.Error != nil {
				t.Fatalf("commit %+v %v", res, err)
			}
			if count() != "3" {
				t.Fatal("committed row missing")
			}
			if err := a.DBSetAutoCommit("cons", "tx", true); err != nil {
				t.Fatal(err)
			}

			// Cancel, once the statement runs on the server.
			done := make(chan sqldb.QueryResult, 1)
			go func() {
				res, _ := a.DBQuery("cons", "slow", c.db, c.sleep)
				done <- res
			}()
			deadline := time.Now().Add(20 * time.Second)
			for dbScalar(t, a, "cons", c.db, c.running) != "1" {
				if time.Now().After(deadline) {
					t.Fatal("the statement never ran on the server")
				}
				time.Sleep(20 * time.Millisecond)
			}
			start := time.Now()
			a.DBCancel("cons", "slow")
			select {
			case res := <-done:
				if res.Error == nil {
					t.Fatalf("canceled statement without error: %+v", res)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("DBCancel did not stop the statement")
			}
			if time.Since(start) > 15*time.Second {
				t.Fatalf("cancel took %s", time.Since(start))
			}
			// The console works afterwards.
			if got := dbQuery(t, a, "cons", "slow", c.db, "SELECT 7"); cell(got.Sets[0].Rows[0][0]) != "7" {
				t.Fatalf("console after cancel: %+v", got)
			}

			// An error keeps the results before it and points at the
			// statement in the editor text (characters, not bytes).
			script := "SELECT 'é🎉';\nSELECT * FROM nope_table"
			res, err := a.DBQuery("cons", "c1", c.db, script)
			if err != nil {
				t.Fatal(err)
			}
			if res.Error == nil || len(res.Sets) != 1 || cell(res.Sets[0].Rows[0][0]) != "é🎉" {
				t.Fatalf("error result %+v", res)
			}
			if p := res.Error.Position; p != 0 {
				if want := len([]rune(script[:strings.Index(script, "nope_table")])) + 1; p != want {
					t.Fatalf("error position %d, want %d", p, want)
				}
			} else if c.dialect == sqldb.DialectPostgres {
				t.Fatal("no error position")
			}

			// EXPLAIN.
			res = dbQuery(t, a, "cons", "c1", c.db, c.explain)
			if len(res.Sets) != 1 || len(res.Sets[0].Rows) == 0 || len(res.Sets[0].Columns) == 0 {
				t.Fatalf("explain %+v", res)
			}
			a.DBCloseConsole("cons", "c1")
		})
	}
}

// Administration SQL generated for hostile names (quotes, backticks, a
// semicolon, unicode, a trailing space) runs on the server and creates what
// the explorer then reads back; operations the engine has no equivalent for
// are refused.
func TestDBConformanceAdministration(t *testing.T) {
	for _, c := range dbCases() {
		t.Run(c.name, func(t *testing.T) {
			a := openCase(t, c, "adm")
			run := func(op sqldb.Operation) {
				t.Helper()
				op.Database = c.db
				q, err := a.DBBuildSQL("adm", op)
				if err != nil {
					t.Fatalf("%s %q: %v", op.Kind, op.Name, err)
				}
				res, err := a.DBExec("adm", c.db, q)
				if err != nil || res.Error != nil {
					t.Fatalf("%s %q:\n%s\n%+v %v", op.Kind, op.Name, q, res.Error, err)
				}
			}
			details := func(table string) sqldb.TableDetails {
				t.Helper()
				d, err := a.DBTableDetails("adm", c.db, c.schema, table)
				if err != nil {
					t.Fatalf("details of %q: %v", table, err)
				}
				return d
			}
			comment := `it's "quoted" \ 🎉`
			for _, n := range c.names {
				col, col2, renamed := n, n+"_2", n+"_r"
				run(sqldb.Operation{Kind: "create_table", Schema: c.schema, Name: n, Comment: comment, Columns: []sqldb.ColumnDef{
					{Name: "id", Type: "int", PrimaryKey: true},
					{Name: col, Type: c.textType, Nullable: true, Comment: comment},
				}})
				d := details(n)
				if d.Name != n || !slices.Equal(d.PrimaryKey, []string{"id"}) || len(d.Columns) != 2 || d.Columns[1].Name != col || d.Comment != comment {
					t.Fatalf("table %q: %+v", n, d)
				}
				if d.Columns[1].Comment != comment {
					t.Fatalf("column comment of %q: %q", n, d.Columns[1].Comment)
				}
				run(sqldb.Operation{Kind: "add_column", Schema: c.schema, Name: n, Columns: []sqldb.ColumnDef{{Name: col2, Type: c.textType, Nullable: true}}})
				run(sqldb.Operation{Kind: "create_index", Schema: c.schema, Name: n, NewName: "ix " + n, IndexColumns: []string{col, col2}})
				run(sqldb.Operation{Kind: "comment", Target: "column", Schema: c.schema, Name: n, Column: col2, Comment: comment})
				d = details(n)
				var ix *sqldb.Index
				for i := range d.Indexes {
					if d.Indexes[i].Name == "ix "+n {
						ix = &d.Indexes[i]
					}
				}
				if len(d.Columns) != 3 || d.Columns[2].Name != col2 || d.Columns[2].Comment != comment || ix == nil || !sameIndexColumns(ix.Columns, []string{col, col2}, c.quote) {
					t.Fatalf("after add_column / create_index on %q: %+v", n, d)
				}
				// The data editor reads and writes the hostile column.
				ch := []sqldb.RowChange{{Kind: "insert", Values: map[string]any{"id": "1", col: comment}}}
				if _, err := a.DBApplyChanges("adm", c.db, c.schema, n, ch, false); err != nil {
					t.Fatalf("insert into %q: %v", n, err)
				}
				ch = []sqldb.RowChange{{Kind: "update", Key: map[string]any{"id": "1"}, Values: map[string]any{col2: "v"}}}
				if _, err := a.DBApplyChanges("adm", c.db, c.schema, n, ch, false); err != nil {
					t.Fatalf("update of %q: %v", n, err)
				}
				rows, _ := tableRows(t, a, "adm", c, n, "id")
				if r := rows["1"]; r == nil || cell(r[col]) != comment || cell(r[col2]) != "v" {
					t.Fatalf("rows of %q: %v", n, rows)
				}
				if ddl, err := a.DBDDL("adm", c.db, "table", c.schema, n); err != nil || ddl == "" {
					t.Fatalf("DDL of %q: %q %v", n, ddl, err)
				}
				run(sqldb.Operation{Kind: "rename_column", Schema: c.schema, Name: n, Column: col2, NewName: col2 + "x"})
				run(sqldb.Operation{Kind: "rename_table", Schema: c.schema, Name: n, NewName: renamed})
				if d := details(renamed); d.Columns[2].Name != col2+"x" {
					t.Fatalf("renamed %q: %+v", renamed, d)
				}
				if _, err := a.DBTableDetails("adm", c.db, c.schema, n); err == nil {
					t.Fatalf("%q still there after its rename", n)
				}
				run(sqldb.Operation{Kind: "drop_table", Schema: c.schema, Name: renamed})
				if _, err := a.DBTableDetails("adm", c.db, c.schema, renamed); err == nil {
					t.Fatalf("%q still there after drop_table", renamed)
				}
				objs, err := a.DBObjects("adm", c.db, c.schema)
				if err != nil {
					t.Fatal(err)
				}
				for _, r := range objs.Relations {
					if r.Name == n || r.Name == renamed {
						t.Fatalf("%q listed after drop_table", r.Name)
					}
				}
			}

			// Roles / accounts.
			for _, n := range c.names {
				role := "r " + n
				run(sqldb.Operation{Kind: "create_role", Role: &sqldb.RoleDef{Name: role, Login: true, Inherit: true, ConnLimit: -1, Password: "pw'\\\"x"}})
				roles, err := a.DBRoles("adm")
				if err != nil {
					t.Fatal(err)
				}
				if !slices.ContainsFunc(roles, func(r sqldb.Role) bool { return r.Name == role }) {
					t.Fatalf("role %q not listed", role)
				}
				name := role
				if c.dialect == sqldb.DialectMySQL {
					name = role + "@%"
				}
				run(sqldb.Operation{Kind: "drop_role", Name: name})
				roles, _ = a.DBRoles("adm")
				if slices.ContainsFunc(roles, func(r sqldb.Role) bool { return r.Name == role }) {
					t.Fatalf("role %q listed after drop_role", role)
				}
			}

			for _, kind := range c.unsupported {
				_, err := a.DBBuildSQL("adm", sqldb.Operation{Kind: kind, Database: c.db, Schema: c.schema, Name: "x", NewName: "y"})
				wantErr(t, err, i18n.Tf("mysql.operation_not_supported", kind))
			}
			_, err := a.DBBuildSQL("adm", sqldb.Operation{Kind: "no_such_operation"})
			wantErr(t, err, i18n.Tf("db.unknown_operation", "no_such_operation"))
		})
	}
}
