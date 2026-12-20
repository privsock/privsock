package mysql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	mysqldrv "github.com/go-sql-driver/mysql"

	"privsock/internal/i18n"
	"privsock/internal/mysql/mysqltest"
	"privsock/internal/sqldb"
)

func TestParseGrantee(t *testing.T) {
	for _, c := range []struct{ in, user, host string }{
		{"'app'@'%'", "app", "%"},
		{"'alice@corp#acme@db'@'10.0.0.%'", "alice@corp#acme@db", "10.0.0.%"},
		{"`o''k`@`localhost`", "o''k", "localhost"},
		{"'o''k'@'localhost'", "o'k", "localhost"},
		{"bare", "bare", ""},
	} {
		if u, h := parseGrantee(c.in); u != c.user || h != c.host {
			t.Errorf("parseGrantee(%q) = %q, %q; want %q, %q", c.in, u, h, c.user, c.host)
		}
	}
}

func TestKeyCondition(t *testing.T) {
	stmts, err := sqldb.BuildChanges(changeDialect(false), "t", nil, []string{"id", "k", "n"},
		[]sqldb.RowChange{{Kind: "delete", Key: map[string]interface{}{"id": "1", "k": nil, "n": float64(2)}}})
	if err != nil || len(stmts) != 1 {
		t.Fatal(stmts, err)
	}
	prev, stmt, args := stmts[0].Preview, stmts[0].SQL, stmts[0].Args
	if prev != "DELETE FROM t\nWHERE `id` = '1' AND `k` IS NULL AND `n` = '2';" || stmt != "DELETE FROM t WHERE `id` = ? AND `k` IS NULL AND `n` = ?" ||
		len(args) != 2 || args[0] != "1" || args[1] != "2" {
		t.Fatalf("%q %q %v", prev, stmt, args)
	}
	if _, err := sqldb.BuildChanges(changeDialect(false), "t", nil, []string{"id"}, []sqldb.RowChange{{Kind: "delete", Key: map[string]interface{}{}}}); err == nil {
		t.Fatal("missing key value accepted")
	}
}

// JSON numbers and booleans of the interface are values, not NULL.
func TestNonStringValues(t *testing.T) {
	if literal(float64(3), false) != "'3'" || literal(true, false) != "'1'" || literal(nil, false) != "NULL" {
		t.Fatal(literal(float64(3), false), literal(true, false))
	}
	if arg(1.25) != "1.25" || arg(false) != "0" || arg(nil) != nil {
		t.Fatal(arg(1.25), arg(false))
	}
}

// A filter or a sort cannot chain statements: the ";" outside the quoted
// parts is refused (TableData returns mysql.one_statement_only).
func TestStripStringsOneStatement(t *testing.T) {
	for in, chained := range map[string]bool{
		"name = 'a;b'":                   false,
		"`we;ird` = 1":                   false,
		`note = "x;y" AND id > 1`:        false,
		"1=1; DROP TABLE orders":         true,
		"name = 'it''s'; SELECT 1":       true,
		`name = 'back\'slash;' OR 1=1`:   false,
		"id DESC; DELETE FROM customers": true,
	} {
		if got := strings.Contains(stripStrings(in), ";"); got != chained {
			t.Errorf("%q: chained %v, want %v", in, got, chained)
		}
	}
}

func TestSuperuserGrants(t *testing.T) {
	for _, c := range []struct {
		lines []string
		want  bool
	}{
		{[]string{"GRANT ALL PRIVILEGES ON *.* TO `root`@`%` WITH GRANT OPTION"}, true},
		{[]string{"GRANT SELECT, SUPER ON *.* TO `ops`@`%`"}, true},
		{[]string{"GRANT CREATE, DROP, CREATE USER ON *.* TO `adm`@`%` WITH GRANT OPTION"}, true},
		{[]string{"GRANT CREATE, DROP, CREATE USER ON *.* TO `adm`@`%`"}, false},
		// SUPER in the name, the host or another object does not count.
		{[]string{"GRANT USAGE ON *.* TO `SUPERVISOR`@`%`", "GRANT ALL PRIVILEGES ON `app`.* TO `SUPERVISOR`@`%`"}, false},
		{[]string{"GRANT SELECT ON *.* TO `u`@`super.example`"}, false},
		{[]string{"GRANT `admin`@`%` TO `u`@`%`"}, false},
	} {
		if got := superuserGrants(c.lines); got != c.want {
			t.Errorf("%q: %v, want %v", c.lines, got, c.want)
		}
	}
}

func TestKeptAttributes(t *testing.T) {
	for in, want := range map[string]string{
		"":                  "",
		"auto_increment":    "AUTO_INCREMENT",
		"DEFAULT_GENERATED": "",
		"DEFAULT_GENERATED on update CURRENT_TIMESTAMP": "ON UPDATE CURRENT_TIMESTAMP",
		"on update current_timestamp(3)":                "ON UPDATE current_timestamp(3)",
		"INVISIBLE":                                     "INVISIBLE",
		"auto_increment INVISIBLE":                      "AUTO_INCREMENT INVISIBLE",
	} {
		if got, err := keptAttributes(in); err != nil || got != want {
			t.Errorf("keptAttributes(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := keptAttributes("SRID 4326"); err == nil {
		t.Error("unknown attribute dropped silently")
	}
}

func TestCharsetClause(t *testing.T) {
	latin := columnAttrs{charset: "latin1", collation: "latin1_swedish_ci"}
	for _, c := range []struct {
		typ  string
		a    columnAttrs
		want string
	}{
		{"VARCHAR(20)", latin, "CHARACTER SET latin1 COLLATE latin1_swedish_ci"},
		{"text", latin, "CHARACTER SET latin1 COLLATE latin1_swedish_ci"},
		{"enum('a','b')", latin, "CHARACTER SET latin1 COLLATE latin1_swedish_ci"},
		{"INT", latin, ""},
		{"varchar(20) CHARACTER SET utf8mb4", latin, ""},
		{"varbinary(20)", columnAttrs{}, ""},
		{"varchar(20)", columnAttrs{charset: "x; DROP"}, ""},
	} {
		if got := charsetClause(c.typ, c.a); got != c.want {
			t.Errorf("charsetClause(%q) = %q, want %q", c.typ, got, c.want)
		}
	}
}

func TestCountSQL(t *testing.T) {
	if got := countSQL(false, " FROM `t`"); got != "SELECT /*+ MAX_EXECUTION_TIME(3000) */ COUNT(*) FROM `t`" {
		t.Error(got)
	}
	if got := countSQL(true, " FROM `t`"); got != "SET STATEMENT max_statement_time = 3 FOR SELECT COUNT(*) FROM `t`" {
		t.Error(got)
	}
}

func TestCreateDatabaseCharsetChecked(t *testing.T) {
	for _, op := range []sqldb.Operation{
		{Kind: "create_database", Name: "x", Encoding: "utf8mb4; DROP DATABASE shop"},
		{Kind: "create_database", Name: "x", Collation: "utf8mb4_bin COLLATE x"},
	} {
		if q, err := buildSQL(op, false); err == nil {
			t.Errorf("accepted: %s", q)
		}
	}
}

// Changing a column keeps what MODIFY COLUMN would drop (character set and
// collation here); no change, no statement.
func TestAlterColumnKeepsAttributes(t *testing.T) {
	m, tab, db := openFresh(t)
	res, err := m.Exec(tab, db, "CREATE TABLE attrs (id INT PRIMARY KEY, "+
		"name VARCHAR(20) CHARACTER SET latin1 COLLATE latin1_swedish_ci, "+
		"ts TIMESTAMP NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP)")
	if err != nil || res.Error != nil {
		t.Fatalf("%v %+v", err, res.Error)
	}
	defer m.Exec(tab, db, "DROP TABLE attrs")
	q, err := m.BuildSQL(tab, sqldb.Operation{Kind: "alter_column", Schema: db, Name: "attrs", Column: "name",
		Columns: []sqldb.ColumnDef{{Name: "name", Type: "VARCHAR(40)", Nullable: true}}})
	if err != nil || q != "ALTER TABLE `"+db+"`.`attrs` MODIFY COLUMN `name` VARCHAR(40) CHARACTER SET latin1 COLLATE latin1_swedish_ci NULL;\n" {
		t.Fatalf("charset: %q %v", q, err)
	}
	q, err = m.BuildSQL(tab, sqldb.Operation{Kind: "comment", Target: "column", Schema: db, Name: "attrs", Column: "ts", Comment: "touched"})
	// go-mysql-server does not report "on update" in EXTRA (MySQL does:
	// keptAttributes is checked by TestKeptAttributes).
	if err != nil || !strings.Contains(q, "DEFAULT CURRENT_TIMESTAMP") || !strings.Contains(q, "COMMENT 'touched'") {
		t.Fatalf("on update: %q %v", q, err)
	}
	if res, err := m.Exec(tab, db, q); err != nil || res.Error != nil {
		t.Fatalf("%s: %v %+v", q, err, res.Error)
	}
	d, _ := m.TableDetails(tab, db, db, "attrs")
	q, err = m.BuildSQL(tab, sqldb.Operation{Kind: "alter_column", Schema: db, Name: "attrs", Column: "ts", Columns: []sqldb.ColumnDef{{
		Name: "ts", Type: d.Columns[2].Type, Nullable: d.Columns[2].Nullable, Default: d.Columns[2].Default, Comment: d.Columns[2].Comment}}})
	if err != nil || q != sqldb.NoChanges() {
		t.Fatalf("no change: %q %v", q, err)
	}
}

// Back from a canceled statement in manual mode: the driver closed the
// connection, the console says the transaction is gone and reconnects.
func TestCancelInManualMode(t *testing.T) {
	m, tab, db := openFresh(t)
	if err := m.SetAutoCommit(tab, "tx", false); err != nil {
		t.Fatal(err)
	}
	res, err := m.Query(context.Background(), tab, "tx", db, "INSERT INTO logbook VALUES ('10:00', 'canceled')", 10)
	if err != nil || res.Error != nil || res.TxStatus != "transaction" {
		t.Fatalf("%+v %v", res, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	res, err = m.Query(ctx, tab, "tx", db, "SELECT SLEEP(5)", 10)
	if err != nil {
		t.Fatalf("connection error instead of a statement error: %v", err)
	}
	if res.Error == nil || res.Error.Message != i18n.T("mysql.canceled_transaction_rolled_back") || res.TxStatus != "idle" {
		t.Fatalf("after cancel: %+v", res)
	}
	// The next statement reconnects, still in manual mode; the row is gone.
	res, err = m.Query(context.Background(), tab, "tx", db, "SELECT COUNT(*) FROM logbook WHERE line = 'canceled'", 10)
	if err != nil || res.Error != nil || cell(res.Sets[0].Rows[0][0]) != "0" || res.TxStatus != "transaction" {
		t.Fatalf("after reconnection: %+v %v", res, err)
	}
	if _, err := m.Rollback(tab, "tx"); err != nil {
		t.Fatal(err)
	}
}

// An error that is neither the server's nor the network's keeps the session
// and its transaction.
func TestNonServerErrorKeepsTransaction(t *testing.T) {
	m, tab, db := openFresh(t)
	ctx := context.Background()
	if err := m.SetAutoCommit(tab, "tx", false); err != nil {
		t.Fatal(err)
	}
	if res, err := m.Query(ctx, tab, "tx", db, "INSERT INTO logbook VALUES ('11:00', 'kept tx')", 10); err != nil || res.Error != nil {
		t.Fatalf("%+v %v", res, err)
	}
	refused := errors.New("sql: refused by the driver")
	statementRunner = func(ctx context.Context, conn *sql.Conn, stmt string, maxRows int) ([]sqldb.ResultSet, []string, *sqldb.QueryError, error) {
		if strings.Contains(stmt, "refuse me") {
			return nil, nil, nil, refused
		}
		return runStatement(ctx, conn, stmt, maxRows)
	}
	defer func() { statementRunner = runStatement }()
	res, err := m.Query(ctx, tab, "tx", db, "SELECT 'refuse me'", 10)
	if err != nil || res.Error == nil || res.Error.Message != i18n.Tf("mysql.request_failed", refused) {
		t.Fatalf("%+v %v", res, err)
	}
	res, err = m.Query(ctx, tab, "tx", db, "SELECT COUNT(*) FROM logbook WHERE line = 'kept tx'", 10)
	if err != nil || res.Error != nil || cell(res.Sets[0].Rows[0][0]) != "1" || res.TxStatus != "transaction" {
		t.Fatalf("transaction lost: %+v %v", res, err)
	}
	if _, err := m.Rollback(tab, "tx"); err != nil {
		t.Fatal(err)
	}
}

// A canceled call does not start a connection that cannot be canceled.
func TestQueryCanceledBeforeConnecting(t *testing.T) {
	m, tab := openTab(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.Query(ctx, tab, "new", "shop", "SELECT 1", 10); err == nil {
		t.Fatal("connected with a canceled context")
	}
	if res, err := m.Query(context.Background(), tab, "new", "shop", "SELECT 1", 10); err != nil || res.Error != nil {
		t.Fatalf("next call: %+v %v", res, err)
	}
}

// Two concurrent Open of the same tab: the tab stored first is closed.
func TestStoreClosesReplacedTab(t *testing.T) {
	m := NewManager()
	a := &tab{pools: map[string]*sql.DB{}}
	b := &tab{pools: map[string]*sql.DB{}}
	m.tabs.Put("t", a)
	m.tabs.Put("t", b)
	if !a.closed || b.closed {
		t.Fatalf("closed: first %v, second %v", a.closed, b.closed)
	}
}

// "" is the default database of the tab: the pool Open created.
func TestDefaultPool(t *testing.T) {
	m, tab := openTab(t)
	tb, _ := m.tabs.Get(tab)
	p1, _ := tb.pool("")
	p2, _ := tb.pool("shop")
	if p1 != p2 || len(tb.pools) != 1 {
		t.Fatalf("pools %v", tb.pools)
	}
}

// waitOnServer waits until the statement of a console is running on the
// server (SHOW PROCESSLIST from another connection).
func waitOnServer(t *testing.T, m *Manager, tab, consoleID, text string) {
	t.Helper()
	if err := onServer(m, tab, consoleID, text); err != nil {
		t.Fatal(err)
	}
}

func onServer(m *Manager, tab, consoleID, text string) error {
	tb, _ := m.tabs.Get(tab)
	pool, _ := tb.pool("")
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		c, _ := tb.consoles.Get(consoleID)
		var id int64
		if c != nil {
			c.cancelMu.Lock()
			id = c.connID
			c.cancelMu.Unlock()
		}
		if id > 0 {
			rows, err := pool.Query("SHOW PROCESSLIST")
			if err != nil {
				return err
			}
			found := false
			for rows.Next() {
				cols, _ := rows.Columns()
				vals := make([]sql.NullString, len(cols))
				ptrs := make([]any, len(cols))
				for i := range vals {
					ptrs[i] = &vals[i]
				}
				if rows.Scan(ptrs...) == nil && vals[0].String == strconv.FormatInt(id, 10) && strings.Contains(vals[len(vals)-1].String, text) {
					found = true
				}
			}
			rows.Close()
			if found {
				return nil
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	return fmt.Errorf("%q not seen on the server", text)
}

// Cancel in manual mode: KILL QUERY stops the statement on the server and
// keeps the session and its transaction (no "connection lost", the
// connection is not dropped).
func TestCancelCommandInManualMode(t *testing.T) {
	m, tab, db := openFresh(t)
	ctx := context.Background()
	if err := m.SetAutoCommit(tab, "tx", false); err != nil {
		t.Fatal(err)
	}
	if res, err := m.Query(ctx, tab, "tx", db, "INSERT INTO logbook VALUES ('12:00', 'cancel cmd')", 10); err != nil || res.Error != nil {
		t.Fatalf("%+v %v", res, err)
	}
	go func() {
		if err := onServer(m, tab, "tx", "SLEEP(8)"); err != nil {
			t.Error(err)
		}
		m.Cancel(tab, "tx")
	}()
	start := time.Now()
	res, err := m.Query(ctx, tab, "tx", db, "SELECT SLEEP(8); SELECT 'not run'", 10)
	if err != nil || res.Error == nil || res.TxStatus != "transaction" || len(res.Sets) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if time.Since(start) > 4*time.Second {
		t.Fatalf("not killed: %s", time.Since(start))
	}
	res, err = m.Query(ctx, tab, "tx", db, "SELECT COUNT(*) FROM logbook WHERE line = 'cancel cmd'", 10)
	if err != nil || res.Error != nil || cell(res.Sets[0].Rows[0][0]) != "1" {
		t.Fatalf("after cancel: %+v %v", res, err)
	}
	_, _ = m.Rollback(tab, "tx")
}

// A Cancel whose statement ended before KILL QUERY could be sent does not
// kill the next statement of the console.
func TestCancelDoesNotKillNextStatement(t *testing.T) {
	m, tab := openTab(t)
	ctx := context.Background()
	proceed := make(chan struct{})
	beforeKill = func() { <-proceed }
	defer func() { beforeKill = nil }()
	first := make(chan sqldb.QueryResult, 1)
	go func() {
		res, _ := m.Query(ctx, tab, "c", "shop", "SELECT SLEEP(0.5)", 10)
		first <- res
	}()
	waitOnServer(t, m, tab, "c", "SLEEP(0.5)")
	m.Cancel(tab, "c") // KILL QUERY held back until the next statement runs
	<-first
	second := make(chan sqldb.QueryResult, 1)
	go func() {
		res, _ := m.Query(ctx, tab, "c", "shop", "SELECT SLEEP(1), 'second'", 10)
		second <- res
	}()
	waitOnServer(t, m, tab, "c", "SLEEP(1)")
	close(proceed)
	res := <-second
	if res.Error != nil || len(res.Sets) != 1 || cell(res.Sets[0].Rows[0][1]) != "second" {
		t.Fatalf("next statement killed: %+v", res)
	}
}

// A statement after a "--" comment without space returns its rows.
func TestQueryAfterDashComment(t *testing.T) {
	m, tab := openTab(t)
	for _, script := range []string{"--\nSELECT 42", "--\tnote\nSELECT 42"} {
		res, err := m.Query(context.Background(), tab, "c", "shop", script, 10)
		if err != nil || res.Error != nil || len(res.Sets) != 1 || len(res.Sets[0].Rows) != 1 || cell(res.Sets[0].Rows[0][0]) != "42" {
			t.Fatalf("%q: %+v %v", script, res, err)
		}
	}
}

// fakeRows is a driver result whose second row cannot be read into the
// console's buffers (a value database/sql cannot convert).
type fakeRows struct{ n int }

func (r *fakeRows) Columns() []string { return []string{"v"} }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	r.n++
	switch r.n {
	case 1:
		dest[0] = []byte("first")
	case 2:
		dest[0] = struct{ x int }{2}
	case 3:
		dest[0] = []byte("third")
	default:
		return io.EOF
	}
	return nil
}

type fakeConn struct{}

func (fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("no prepare") }
func (fakeConn) Close() error                        { return nil }
func (fakeConn) Begin() (driver.Tx, error)           { return nil, errors.New("no tx") }
func (fakeConn) QueryContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Rows, error) {
	if q == "SHOW WARNINGS" {
		return nil, errors.New("no warnings")
	}
	return &fakeRows{}, nil
}

type fakeConnector struct{}

func (fakeConnector) Connect(context.Context) (driver.Conn, error) { return fakeConn{}, nil }
func (fakeConnector) Driver() driver.Driver                        { return nil }

// A row that cannot be read is an error, not a shorter result shown as
// complete.
func TestScanErrorReported(t *testing.T) {
	db := sql.OpenDB(fakeConnector{})
	defer db.Close()
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, _, qerr, err := runStatement(context.Background(), conn, "SELECT v FROM t", 10)
	if err == nil && qerr == nil {
		t.Fatal("partial result reported as a success")
	}
}

// Administration SQL does not leave its session state (current database,
// variables) on the pooled connections of the explorer and data editors.
func TestExecLeavesNoSessionState(t *testing.T) {
	m, tab := openTab(t)
	tb, _ := m.tabs.Get(tab)
	pool, _ := tb.pool("")
	pool.SetMaxOpenConns(1) // Exec takes the connection the explorer uses next
	defer pool.SetMaxOpenConns(poolMaxConns)
	if res, err := m.Exec(tab, "", "SET @leak = 42; USE information_schema"); err != nil || res.Error != nil {
		t.Fatalf("%+v %v", res, err)
	}
	var leak sql.NullString
	var db string
	if err := pool.QueryRow("SELECT @leak, DATABASE()").Scan(&leak, &db); err != nil {
		t.Fatal(err)
	}
	if leak.Valid || db != "shop" {
		t.Fatalf("session state kept: @leak = %v, database %q", leak, db)
	}
}

// With NO_BACKSLASH_ESCAPES a backslash is an ordinary character: doubling
// it would store another password (or comment).
func TestQuoteStringSQLMode(t *testing.T) {
	if got := quoteString(`p\a'ss`, false); got != `'p\\a''ss'` {
		t.Errorf("default mode: %s", got)
	}
	if got := quoteString(`p\a'ss`, true); got != `'p\a''ss'` {
		t.Errorf("NO_BACKSLASH_ESCAPES: %s", got)
	}
	for mode, want := range map[string]bool{
		"":                          false,
		"STRICT_TRANS_TABLES":       false,
		"ANSI,NO_BACKSLASH_ESCAPES": true,
		"no_backslash_escapes":      true,
	} {
		if noBackslashEscapes(mode) != want {
			t.Errorf("%q: %v", mode, !want)
		}
	}
}

// Open reads the sql_mode of the server; the generated SQL follows it.
func TestOpenReadsSQLMode(t *testing.T) {
	s, err := mysqltest.StartServer("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	host, port, _ := net.SplitHostPort(s.Addr)
	p, _ := strconv.Atoi(port)
	params := sqldb.ConnParams{Host: host, Port: p, User: "root", Database: "shop", SSLMode: "disable"}
	op := sqldb.Operation{Kind: "create_role", Role: &sqldb.RoleDef{Name: "app", Password: `a\b`, Login: true}}
	for _, nbe := range []bool{false, true} {
		if nbe {
			db, _ := mysqltest.Open(s.Addr, "")
			if _, err := db.Exec("SET GLOBAL sql_mode = CONCAT(@@GLOBAL.sql_mode, ',NO_BACKSLASH_ESCAPES')"); err != nil {
				t.Fatal(err)
			}
			db.Close()
		}
		m := NewManager()
		if _, err := m.Open("t", params); err != nil {
			t.Fatal(err)
		}
		q, err := m.BuildSQL("t", op)
		m.CloseAll()
		want := map[bool]string{false: `IDENTIFIED BY 'a\\b'`, true: `IDENTIFIED BY 'a\b'`}[nbe]
		if err != nil || !strings.Contains(q, want) {
			t.Errorf("NO_BACKSLASH_ESCAPES %v: %q %v (want %s)", nbe, q, err, want)
		}
	}
}

// A privilege name goes into the GRANT as is: anything but a privilege name
// is refused.
func TestPrivilegeNamesChecked(t *testing.T) {
	op := sqldb.Operation{Kind: "create_role", Role: &sqldb.RoleDef{Name: "app", Privileges: []string{"select", "process"}}}
	if q, err := buildSQL(op, false); err != nil || !strings.Contains(q, "GRANT PROCESS, SELECT ON *.* TO 'app'@'%';") {
		t.Fatalf("%q %v", q, err)
	}
	for _, p := range []string{"SELECT ON *.* TO 'x'@'%'; DROP USER root; --", "ALL PRIVILEGES, GRANT", "SELECT`"} {
		op.Role.Privileges = []string{p}
		if q, err := buildSQL(op, false); err == nil {
			t.Errorf("%q accepted: %s", p, q)
		}
	}
	m, tab := openTab(t)
	if q, err := m.BuildSQL(tab, sqldb.Operation{Kind: "alter_role", Name: "root@localhost",
		Role: &sqldb.RoleDef{Name: "root", Privileges: []string{"SELECT; DROP TABLE x"}}}); err == nil {
		t.Errorf("alter_role accepted: %s", q)
	}
}

// xRows is one row of 15 "x" columns (enough for every metadata query).
type xRows struct{ done bool }

func (r *xRows) Columns() []string {
	c := make([]string, 15)
	for i := range c {
		c[i] = fmt.Sprintf("c%d", i)
	}
	return c
}
func (r *xRows) Close() error { return nil }
func (r *xRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	for i := range dest {
		dest[i] = []byte("x")
	}
	return nil
}

type failingConnector struct{ fail string }

func (c failingConnector) Connect(context.Context) (driver.Conn, error) {
	return failingQueryConn{fail: c.fail}, nil
}
func (failingConnector) Driver() driver.Driver { return nil }

type failingQueryConn struct {
	fakeConn
	fail string
}

func (c failingQueryConn) QueryContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Rows, error) {
	if strings.Contains(q, c.fail) {
		return nil, &mysqldrv.MySQLError{Number: 1142, Message: "command denied"}
	}
	return &xRows{}, nil
}

// failingTab is a tab whose metadata queries containing fail are refused.
func failingTab(t *testing.T, fail string) (*Manager, string) {
	db := sql.OpenDB(failingConnector{fail: fail})
	t.Cleanup(func() { db.Close() })
	m := NewManager()
	m.tabs.Put("f", &tab{pools: map[string]*sql.DB{"": db}})
	return m, "f"
}

// A metadata query that fails makes the explorer call fail: no silently
// incomplete tree. Views readable by administrators only (mysql.user,
// mysql.role_edges) are tolerated.
func TestIntrospectionErrorsReported(t *testing.T) {
	for _, fail := range []string{"information_schema.PARAMETERS", "information_schema.ROUTINES"} {
		m, tab := failingTab(t, fail)
		if objs, err := m.Objects(tab, "db", "db"); err == nil {
			t.Errorf("%s refused, Objects = %+v", fail, objs)
		}
	}
	for _, fail := range []string{"SHOW INDEX", "KEY_COLUMN_USAGE", "information_schema.TRIGGERS"} {
		m, tab := failingTab(t, fail)
		if d, err := m.TableDetails(tab, "db", "db", "t"); err == nil {
			t.Errorf("%s refused, TableDetails = %+v", fail, d)
		}
	}
	m, tab := failingTab(t, "USER_PRIVILEGES")
	if roles, err := m.Roles(tab); err == nil {
		t.Errorf("USER_PRIVILEGES refused, Roles = %+v", roles)
	}
	m, tab = failingTab(t, "information_schema.SCHEMATA")
	if c, err := m.Completion(tab, ""); err == nil {
		t.Errorf("SCHEMATA refused, Completion = %+v", c)
	}
	for _, fail := range []string{"mysql.user", "mysql.role_edges", "CHECK_CONSTRAINTS"} {
		m, tab := failingTab(t, fail)
		if _, err := m.Roles(tab); err != nil {
			t.Errorf("%s refused: %v", fail, err)
		}
		if _, err := m.TableDetails(tab, "db", "db", "t"); err != nil {
			t.Errorf("%s refused: %v", fail, err)
		}
	}
}

// The console's connection killed on the server: the next statement says the
// connection is lost, the one after reconnects, in manual mode without an
// open transaction (it was rolled back with the session).
func TestConsoleConnectionLost(t *testing.T) {
	m, tab, db := openFresh(t)
	ctx := context.Background()
	if err := m.SetAutoCommit(tab, "c", false); err != nil {
		t.Fatal(err)
	}
	res, err := m.Query(ctx, tab, "c", db, "INSERT INTO logbook VALUES ('13:00', 'lost')", 10)
	if err != nil || res.Error != nil || res.TxStatus != "transaction" {
		t.Fatalf("%+v %v", res, err)
	}
	tb, _ := m.tabs.Get(tab)
	c, _ := tb.console("c")
	c.cancelMu.Lock()
	id := c.connID
	c.cancelMu.Unlock()
	pool, _ := tb.pool("")
	if _, err := pool.Exec("KILL " + strconv.FormatInt(id, 10)); err != nil {
		t.Fatal(err)
	}
	if res, err := m.Query(ctx, tab, "c", db, "SELECT 1", 10); err == nil || !strings.Contains(err.Error(), i18n.Tf("mysql.connection_lost", "")) {
		t.Fatalf("killed connection not reported: %+v %v", res, err)
	}
	c.mu.Lock()
	status := c.txStatus()
	c.mu.Unlock()
	if status != "idle" {
		t.Fatalf("transaction still reported open: %s", status)
	}
	res, err = m.Query(ctx, tab, "c", db, "SELECT COUNT(*) FROM logbook WHERE line = 'lost'", 10)
	if err != nil || res.Error != nil || cell(res.Sets[0].Rows[0][0]) != "0" {
		t.Fatalf("after reconnection: %+v %v", res, err)
	}
	if res, err := m.Rollback(tab, "c"); err != nil || res.TxStatus != "idle" {
		t.Fatalf("%+v %v", res, err)
	}
}
