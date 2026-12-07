package mysql

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"privsock/internal/i18n"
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
	prev, stmt, args, err := keyCondition([]string{"id", "k", "n"}, map[string]interface{}{"id": "1", "k": nil, "n": float64(2)})
	if err != nil || prev != "`id` = '1' AND `k` IS NULL AND `n` = '2'" || stmt != "`id` = ? AND `k` IS NULL AND `n` = ?" ||
		len(args) != 2 || args[0] != "1" || args[1] != "2" {
		t.Fatalf("%q %q %v %v", prev, stmt, args, err)
	}
	if _, _, _, err := keyCondition([]string{"id"}, map[string]interface{}{}); err == nil {
		t.Fatal("missing key value accepted")
	}
}

// JSON numbers and booleans of the interface are values, not NULL.
func TestNonStringValues(t *testing.T) {
	if literal(float64(3)) != "'3'" || literal(true) != "'1'" || literal(nil) != "NULL" {
		t.Fatal(literal(float64(3)), literal(true))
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
		if q, err := buildSQL(op); err == nil {
			t.Errorf("accepted: %s", q)
		}
	}
}

// Changing a column keeps what MODIFY COLUMN would drop (character set and
// collation here); no change, no statement.
func TestAlterColumnKeepsAttributes(t *testing.T) {
	m, tab := openTab(t)
	res, err := m.Exec(tab, "shop", "CREATE TABLE attrs (id INT PRIMARY KEY, "+
		"name VARCHAR(20) CHARACTER SET latin1 COLLATE latin1_swedish_ci, "+
		"ts TIMESTAMP NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP)")
	if err != nil || res.Error != nil {
		t.Fatalf("%v %+v", err, res.Error)
	}
	defer m.Exec(tab, "shop", "DROP TABLE attrs")
	q, err := m.BuildSQL(tab, sqldb.Operation{Kind: "alter_column", Schema: "shop", Name: "attrs", Column: "name",
		Columns: []sqldb.ColumnDef{{Name: "name", Type: "VARCHAR(40)", Nullable: true}}})
	if err != nil || q != "ALTER TABLE `shop`.`attrs` MODIFY COLUMN `name` VARCHAR(40) CHARACTER SET latin1 COLLATE latin1_swedish_ci NULL;\n" {
		t.Fatalf("charset: %q %v", q, err)
	}
	q, err = m.BuildSQL(tab, sqldb.Operation{Kind: "comment", Target: "column", Schema: "shop", Name: "attrs", Column: "ts", Comment: "touched"})
	// go-mysql-server does not report "on update" in EXTRA (MySQL does:
	// keptAttributes is checked by TestKeptAttributes).
	if err != nil || !strings.Contains(q, "DEFAULT CURRENT_TIMESTAMP") || !strings.Contains(q, "COMMENT 'touched'") {
		t.Fatalf("on update: %q %v", q, err)
	}
	if res, err := m.Exec(tab, "shop", q); err != nil || res.Error != nil {
		t.Fatalf("%s: %v %+v", q, err, res.Error)
	}
	d, _ := m.TableDetails(tab, "shop", "shop", "attrs")
	q, err = m.BuildSQL(tab, sqldb.Operation{Kind: "alter_column", Schema: "shop", Name: "attrs", Column: "ts", Columns: []sqldb.ColumnDef{{
		Name: "ts", Type: d.Columns[2].Type, Nullable: d.Columns[2].Nullable, Default: d.Columns[2].Default, Comment: d.Columns[2].Comment}}})
	if err != nil || q != sqldb.NoChanges() {
		t.Fatalf("no change: %q %v", q, err)
	}
}

// Back from a canceled statement in manual mode: the driver closed the
// connection, the console says the transaction is gone and reconnects.
func TestCancelInManualMode(t *testing.T) {
	m, tab := openTab(t)
	if err := m.SetAutoCommit(tab, "tx", false); err != nil {
		t.Fatal(err)
	}
	res, err := m.Query(context.Background(), tab, "tx", "shop", "INSERT INTO logbook VALUES ('10:00', 'canceled')", 10)
	if err != nil || res.Error != nil || res.TxStatus != "transaction" {
		t.Fatalf("%+v %v", res, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	res, err = m.Query(ctx, tab, "tx", "shop", "SELECT SLEEP(5)", 10)
	if err != nil {
		t.Fatalf("connection error instead of a statement error: %v", err)
	}
	if res.Error == nil || res.Error.Message != i18n.T("mysql.canceled_transaction_rolled_back") || res.TxStatus != "idle" {
		t.Fatalf("after cancel: %+v", res)
	}
	// The next statement reconnects, still in manual mode; the row is gone.
	res, err = m.Query(context.Background(), tab, "tx", "shop", "SELECT COUNT(*) FROM logbook WHERE line = 'canceled'", 10)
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
	m, tab := openTab(t)
	ctx := context.Background()
	if err := m.SetAutoCommit(tab, "tx", false); err != nil {
		t.Fatal(err)
	}
	if res, err := m.Query(ctx, tab, "tx", "shop", "INSERT INTO logbook VALUES ('11:00', 'kept tx')", 10); err != nil || res.Error != nil {
		t.Fatalf("%+v %v", res, err)
	}
	refused := errors.New("sql: refused by the driver")
	statementRunner = func(ctx context.Context, conn *sql.Conn, stmt string, maxRows int) ([]ResultSet, []string, *QueryError, error) {
		if strings.Contains(stmt, "refuse me") {
			return nil, nil, nil, refused
		}
		return runStatement(ctx, conn, stmt, maxRows)
	}
	defer func() { statementRunner = runStatement }()
	res, err := m.Query(ctx, tab, "tx", "shop", "SELECT 'refuse me'", 10)
	if err != nil || res.Error == nil || res.Error.Message != i18n.Tf("mysql.request_failed", refused) {
		t.Fatalf("%+v %v", res, err)
	}
	res, err = m.Query(ctx, tab, "tx", "shop", "SELECT COUNT(*) FROM logbook WHERE line = 'kept tx'", 10)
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
	a := &tab{pools: map[string]*sql.DB{}, consoles: map[string]*console{}}
	b := &tab{pools: map[string]*sql.DB{}, consoles: map[string]*console{}}
	m.store("t", a)
	m.store("t", b)
	if !a.closed || b.closed {
		t.Fatalf("closed: first %v, second %v", a.closed, b.closed)
	}
}

// "" is the default database of the tab: the pool Open created.
func TestDefaultPool(t *testing.T) {
	m, tab := openTab(t)
	tb, _ := m.tab(tab)
	p1, _ := tb.pool("")
	p2, _ := tb.pool("shop")
	if p1 != p2 || len(tb.pools) != 1 {
		t.Fatalf("pools %v", tb.pools)
	}
}

// Cancel in manual mode: KILL QUERY keeps the session and its transaction;
// when the fallback closes the connection, the console says the transaction
// is gone. Either way, no "connection lost" and a consistent status.
func TestCancelCommandInManualMode(t *testing.T) {
	m, tab := openTab(t)
	ctx := context.Background()
	if err := m.SetAutoCommit(tab, "tx", false); err != nil {
		t.Fatal(err)
	}
	if res, err := m.Query(ctx, tab, "tx", "shop", "INSERT INTO logbook VALUES ('12:00', 'cancel cmd')", 10); err != nil || res.Error != nil {
		t.Fatalf("%+v %v", res, err)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		m.Cancel(tab, "tx")
	}()
	res, err := m.Query(ctx, tab, "tx", "shop", "SELECT SLEEP(8)", 10)
	if err != nil || res.Error == nil {
		t.Fatalf("%+v %v", res, err)
	}
	want := "0"
	switch res.TxStatus {
	case "transaction": // killed on the server
		want = "1"
	case "idle":
		if res.Error.Message != i18n.T("mysql.canceled_transaction_rolled_back") {
			t.Fatalf("idle without saying so: %+v", res.Error)
		}
	default:
		t.Fatalf("status %q", res.TxStatus)
	}
	res, err = m.Query(ctx, tab, "tx", "shop", "SELECT COUNT(*) FROM logbook WHERE line = 'cancel cmd'", 10)
	if err != nil || res.Error != nil || cell(res.Sets[0].Rows[0][0]) != want {
		t.Fatalf("after cancel: %+v %v (want %s)", res, err, want)
	}
	_, _ = m.Rollback(tab, "tx")
}
