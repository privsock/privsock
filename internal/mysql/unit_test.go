package mysql

import (
	"errors"
	"io"
	"strings"
	"testing"

	"privsock/internal/i18n"

	"privsock/internal/sqldb"
)

func TestSplitStatements(t *testing.T) {
	script := "SELECT 1; -- c;\nSELECT 'a;b', \"c;d\", `e;f`;# x;\n/* y; */ SELECT 2;\n" +
		"DELIMITER $$\nCREATE PROCEDURE p() BEGIN SELECT 1; SELECT 2; END$$\nDELIMITER ;\nSELECT 3;;  -- end"
	got := splitStatements(script)
	want := []string{
		"SELECT 1",
		"-- c;\nSELECT 'a;b', \"c;d\", `e;f`",
		"# x;\n/* y; */ SELECT 2",
		"CREATE PROCEDURE p() BEGIN SELECT 1; SELECT 2; END",
		"SELECT 3",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d statements: %+v", len(got), got)
	}
	for i, st := range got {
		if st.SQL != want[i] {
			t.Errorf("statement %d = %q, want %q", i, st.SQL, want[i])
		}
		if !strings.HasPrefix(script[st.Offset:], st.SQL) {
			t.Errorf("offset of %q wrong", st.SQL)
		}
	}
	// Backslash escapes, "--" without space (not a comment), only comments.
	got = splitStatements(`SELECT 'a\';b'; SELECT 1--2; -- only`)
	if len(got) != 2 || got[0].SQL != `SELECT 'a\';b'` || got[1].SQL != "SELECT 1--2" {
		t.Fatalf("got %+v", got)
	}
	if got := splitStatements("  -- nothing\n/* here */ "); len(got) != 0 {
		t.Fatalf("comments only: %+v", got)
	}
	// DELIMITER only at the start of a statement, as the mysql client.
	got = splitStatements("SELECT 1\nDELIMITER //\nSELECT 2; SELECT 3")
	if len(got) != 2 || got[0].SQL != "SELECT 1\nDELIMITER //\nSELECT 2" {
		t.Fatalf("DELIMITER inside a statement: %+v", got)
	}
}

// "--" followed by any blank or control character, a newline included,
// starts a comment: such a statement still returns rows (not sent through
// Exec, which would lose them).
func TestDashCommentBeforeStatement(t *testing.T) {
	for _, s := range []string{"--\nSELECT 1", "--\tnote\nSELECT 1", "-- x\nSELECT 1", "#x\nSELECT 1", "/* x */ SELECT 1"} {
		if !returnsRows(s) || commandTag(s, 0) != "SELECT" {
			t.Errorf("%q: returnsRows %v, tag %q", s, returnsRows(s), commandTag(s, 0))
		}
	}
	if returnsRows("--1\nSELECT 1") {
		t.Error(`"--1" taken for a comment`)
	}
}

func TestQuoting(t *testing.T) {
	if QuoteIdent("my`table") != "`my``table`" {
		t.Fatal(QuoteIdent("my`table"))
	}
	if got := quoteString(`it's \ ok`, false); got != `'it''s \\ ok'` {
		t.Fatal(got)
	}
	if literal(nil, false) != "NULL" || literal("x", false) != "'x'" {
		t.Fatal("literal")
	}
	if account("app", "", false) != "'app'@'%'" || accountOf("alice@corp#acme@db@10.0.0.%", false) != "'alice@corp#acme@db'@'10.0.0.%'" {
		t.Fatal(accountOf("alice@corp#acme@db@10.0.0.%", false))
	}
}

func TestErrorPosition(t *testing.T) {
	script := "SELECT 1;\nSELECT *\nFROM t WHER x = 1;"
	st := splitStatements(script)[1]
	q := &sqldb.QueryError{Message: "You have an error in your SQL syntax; check the manual near 'WHER x = 1' at line 2"}
	if got := errorPosition(script, st, q); got != strings.Index(script, "WHER")+1 {
		t.Fatalf("position %d", got)
	}
	if errorPosition(script, st, &sqldb.QueryError{Message: "Unknown column"}) != 0 {
		t.Fatal("position without location")
	}
}

func TestCommandTag(t *testing.T) {
	for stmt, want := range map[string]string{
		"update t set a=1":                 "UPDATE 3",
		"/* x */ INSERT INTO t VALUES (1)": "INSERT 3",
		"CREATE TABLE t (a int)":           "CREATE TABLE",
		"create or replace view v as x":    "CREATE VIEW",
		"SET autocommit = 0":               "SET",
	} {
		if got := commandTag(stmt, 3); got != want {
			t.Errorf("%q → %q, want %q", stmt, got, want)
		}
	}
}

func TestDefaultExpr(t *testing.T) {
	for _, c := range []struct{ v, typ, extra, want string }{
		{"Paris", "varchar(32)", "", "'Paris'"},
		{"'Paris'", "varchar(32)", "", "'Paris'"}, // MariaDB
		{"0", "int", "", "0"},
		{"CURRENT_TIMESTAMP", "timestamp", "DEFAULT_GENERATED", "CURRENT_TIMESTAMP"},
		{"", "varchar(4)", "", "''"},
	} {
		if got := defaultExpr(c.v, c.typ, strings.ToLower(c.extra), false); got != c.want {
			t.Errorf("defaultExpr(%q, %q) = %q, want %q", c.v, c.typ, got, c.want)
		}
	}
}

func TestBuildSQL(t *testing.T) {
	for _, c := range []struct {
		op   sqldb.Operation
		want string
	}{
		{sqldb.Operation{Kind: "create_database", Name: "app", Encoding: "utf8mb4", Collation: "utf8mb4_unicode_ci"},
			"CREATE DATABASE `app`\n    CHARACTER SET utf8mb4\n    COLLATE utf8mb4_unicode_ci;\n"},
		{sqldb.Operation{Kind: "drop_database", Name: "app"}, "DROP DATABASE `app`;\n"},
		{sqldb.Operation{Kind: "create_table", Schema: "db", Name: "t", Columns: []sqldb.ColumnDef{
			{Name: "a", Type: "INT", PrimaryKey: true, Nullable: true}, {Name: "b", Type: "INT", PrimaryKey: true}, {Name: "c", Type: "TEXT", Nullable: true, Unique: true},
		}}, "CREATE TABLE `db`.`t` (\n    `a` INT NOT NULL,\n    `b` INT NOT NULL,\n    `c` TEXT NULL UNIQUE,\n    PRIMARY KEY (`a`, `b`)\n);\n"},
		{sqldb.Operation{Kind: "drop_function", Schema: "db", Name: "p(IN x INT)", Target: "procedure"}, "DROP PROCEDURE `db`.`p`;\n"},
		{sqldb.Operation{Kind: "drop_index", Schema: "db", Table: "t", Name: "PRIMARY"}, "ALTER TABLE `db`.`t` DROP PRIMARY KEY;\n"},
		{sqldb.Operation{Kind: "create_index", Schema: "db", Name: "t", Unique: true, Method: "hash", IndexColumns: []string{"a", "b(10)"}},
			"CREATE UNIQUE INDEX `idx_t_a_b` ON `db`.`t` (`a`, b(10)) USING HASH;\n"},
		{sqldb.Operation{Kind: "rename_role", Name: "app@%", NewName: "svc"}, "RENAME USER 'app'@'%' TO 'svc'@'%';\n"},
		{sqldb.Operation{Kind: "grant_role", Name: "app@%", Target: "reader@%"}, "GRANT 'reader'@'%' TO 'app'@'%';\n"},
		{sqldb.Operation{Kind: "comment", Target: "procedure", Schema: "db", Name: "p", Comment: "x"}, "ALTER PROCEDURE `db`.`p` COMMENT 'x';\n"},
		{sqldb.Operation{Kind: "create_role", Role: &sqldb.RoleDef{Name: "app", Host: "10.%", Password: "p'w", Login: false, CreateDB: true,
			Privileges: []string{"select", "INSERT"}, MemberOf: []string{"reader@%"}}},
			"CREATE USER 'app'@'10.%' IDENTIFIED BY 'p''w' ACCOUNT LOCK;\nGRANT CREATE, INSERT, SELECT ON *.* TO 'app'@'10.%';\nGRANT 'reader'@'%' TO 'app'@'10.%';\n"},
	} {
		got, err := buildSQL(c.op, false)
		if err != nil {
			t.Errorf("%s: %v", c.op.Kind, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.op.Kind, got, c.want)
		}
	}
	for _, kind := range []string{"rename_database", "create_schema", "drop_sequence", "refresh_matview"} {
		if _, err := buildSQL(sqldb.Operation{Kind: kind, Name: "x", NewName: "y"}, false); err == nil {
			t.Errorf("%s accepted", kind)
		}
	}
	if _, err := buildSQL(sqldb.Operation{Kind: "drop_table", Schema: "db"}, false); err == nil {
		t.Error("missing name accepted")
	}
}

// The PAM proxy does not relay server-side prepared statements (it reports
// no parameter: "sql: expected 0 arguments, got 1" on every query with
// arguments): the driver must escape the arguments into the statement.
func TestConfigInterpolatesParams(t *testing.T) {
	for _, mode := range []string{"verify-full", "require", "disable"} {
		cfg, err := config(sqldb.ConnParams{Host: "acme.mysql.example.test", Port: 3306, User: "u", Password: "p", SSLMode: mode}, "shop")
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.InterpolateParams || cfg.MultiStatements {
			t.Fatalf("%s: InterpolateParams %v, MultiStatements %v", mode, cfg.InterpolateParams, cfg.MultiStatements)
		}
	}
}

func TestMetaErrorKinds(t *testing.T) {
	if got, want := metaError(io.ErrUnexpectedEOF).Error(), i18n.Errorf("mysql.connection_lost", io.ErrUnexpectedEOF).Error(); got != want {
		t.Errorf("network error: %s", got)
	}
	drv := errors.New("sql: expected 0 arguments, got 1")
	if got, want := metaError(drv).Error(), i18n.Errorf("mysql.request_failed", drv).Error(); got != want {
		t.Errorf("driver error: %s", got)
	}
}
