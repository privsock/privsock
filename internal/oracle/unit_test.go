package oracle

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"crypto/tls"
	"privsock/internal/sqldb"
	"slices"

	"github.com/sijms/go-ora/v2/configurations"
)

func TestSplitStatements(t *testing.T) {
	script := `SELECT 'a;b' FROM dual;
-- comment; here
INSERT INTO t VALUES (q'[it's; fine]');
CREATE OR REPLACE PROCEDURE p AS
BEGIN
  NULL; -- inner ;
END;
/
BEGIN
  DBMS_OUTPUT.PUT_LINE('x;y');
END;
/
SELECT "a;b" FROM dual
/
DELETE FROM t`
	got := splitStatements(script)
	want := []struct {
		sql   string
		plsql bool
	}{
		{"SELECT 'a;b' FROM dual", false},
		{"-- comment; here\nINSERT INTO t VALUES (q'[it's; fine]')", false},
		{"CREATE OR REPLACE PROCEDURE p AS\nBEGIN\n  NULL; -- inner ;\nEND;", true},
		{"BEGIN\n  DBMS_OUTPUT.PUT_LINE('x;y');\nEND;", true},
		{`SELECT "a;b" FROM dual`, false},
		{"DELETE FROM t", false},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d statements: %+v", len(got), got)
	}
	for i, st := range got {
		if st.SQL != want[i].sql || st.PLSQL != want[i].plsql {
			t.Errorf("statement %d = %q (plsql %v), want %q (%v)", i, st.SQL, st.PLSQL, want[i].sql, want[i].plsql)
		}
		if !strings.HasPrefix(script[st.Offset:], st.SQL) {
			t.Errorf("offset of statement %d wrong", i)
		}
	}
	// A PL/SQL unit at the end of the script, without "/".
	if got := splitStatements("BEGIN NULL; END;"); len(got) != 1 || got[0].SQL != "BEGIN NULL; END;" || !got[0].PLSQL {
		t.Fatalf("trailing block %+v", got)
	}
	if got := splitStatements("  -- only\n/* comments */\n"); len(got) != 0 {
		t.Fatalf("comments only %+v", got)
	}
}

func TestQuoting(t *testing.T) {
	for in, want := range map[string]string{
		"EMPLOYEES": "EMPLOYEES",
		"EMP_2$":    "EMP_2$",
		"employees": `"employees"`,
		"ORDER":     `"ORDER"`,
		"My Table":  `"My Table"`,
		`a"b`:       `"a""b"`,
		"2X":        `"2X"`,
	} {
		if got := QuoteIdent(in); got != want {
			t.Errorf("QuoteIdent(%q) = %s, want %s", in, got, want)
		}
	}
	if quoteString("it's") != "'it''s'" || literal(nil) != "NULL" {
		t.Fatal("literals")
	}
	if p, err := passwordLiteral(`p@ss'w`); err != nil || p != `"p@ss'w"` {
		t.Fatal(p, err)
	}
	// A '"' cannot be written in a quoted password: refused, not dropped.
	if p, err := passwordLiteral(`p@ss"w`); err == nil {
		t.Fatal(p)
	}
	if _, err := buildSQL(sqldb.Operation{Kind: "create_role", Role: &sqldb.RoleDef{Name: "U", Password: `a"b`}}); err == nil {
		t.Fatal("password with a double quote accepted")
	}
}

func TestTextValue(t *testing.T) {
	ts := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	for _, c := range []struct {
		in   any
		want string
	}{
		{"x", "x"}, {float64(42), "42"}, {1.5, "1.5"}, {int64(-7), "-7"},
		{ts, "2026-03-04 05:06:07"}, {ts.Add(120 * time.Millisecond), "2026-03-04 05:06:07.12"},
		{[]byte{0xCA, 0xFE}, "CAFE"},
	} {
		if got := textValue(c.in); got == nil || *got != c.want {
			t.Errorf("textValue(%v) = %v, want %q", c.in, got, c.want)
		}
	}
	if textValue(nil) != nil {
		t.Fatal("NULL")
	}
}

func TestColumnType(t *testing.T) {
	for _, c := range []struct {
		cols []string
		null []bool
		want string
	}{
		{[]string{"", "VARCHAR2", "120", "", "", "30", "C"}, []bool{false, false, false, true, true, false, false}, "VARCHAR2(30 CHAR)"},
		{[]string{"", "VARCHAR2", "30", "", "", "30", "B"}, []bool{false, false, false, true, true, false, false}, "VARCHAR2(30)"},
		{[]string{"", "NUMBER", "22", "10", "2", "", ""}, []bool{false, false, false, false, false, true, true}, "NUMBER(10,2)"},
		{[]string{"", "NUMBER", "22", "10", "0", "", ""}, []bool{false, false, false, false, false, true, true}, "NUMBER(10)"},
		{[]string{"", "NUMBER", "22", "", "", "", ""}, []bool{false, false, false, true, true, true, true}, "NUMBER"},
		{[]string{"", "DATE", "7", "", "", "", ""}, []bool{false, false, false, true, true, true, true}, "DATE"},
	} {
		if got := columnType(c.cols, c.null); got != c.want {
			t.Errorf("columnType(%v) = %s, want %s", c.cols, got, c.want)
		}
	}
}

func TestCommandTagAndErrors(t *testing.T) {
	for stmt, want := range map[string]string{
		"update t set a = 1":            "UPDATE 3",
		"CREATE OR REPLACE VIEW v AS x": "CREATE VIEW",
		"BEGIN NULL; END;":              "PL/SQL",
		"COMMENT ON TABLE t IS 'x'":     "COMMENT ON",
	} {
		if got := commandTag(stmt, 3); got != want {
			t.Errorf("%q → %q, want %q", stmt, got, want)
		}
	}
	m := rePLSQLName.FindStringSubmatch(`CREATE OR REPLACE PACKAGE BODY shop."Pkg" AS`)
	if m == nil || unquoteName(m[2]) != "SHOP" || unquoteName(m[3]) != "Pkg" || !strings.EqualFold(strings.Join(strings.Fields(m[1]), " "), "PACKAGE BODY") {
		t.Fatalf("unit name %q", m)
	}
}

func TestBuildSQL(t *testing.T) {
	for _, c := range []struct {
		op   sqldb.Operation
		want string
	}{
		{sqldb.Operation{Kind: "create_table", Schema: "SHOP", Name: "ITEMS", Comment: "catalog", Columns: []sqldb.ColumnDef{
			{Name: "ID", Type: "NUMBER GENERATED ALWAYS AS IDENTITY", PrimaryKey: true},
			{Name: "label", Type: "VARCHAR2(80 CHAR)", Nullable: true, Comment: "shown"},
		}}, "CREATE TABLE SHOP.ITEMS (\n    ID NUMBER GENERATED ALWAYS AS IDENTITY PRIMARY KEY,\n    \"label\" VARCHAR2(80 CHAR)\n);\n" +
			"COMMENT ON TABLE SHOP.ITEMS IS 'catalog';\nCOMMENT ON COLUMN SHOP.ITEMS.\"label\" IS 'shown';\n"},
		{sqldb.Operation{Kind: "drop_table", Schema: "SHOP", Name: "ITEMS", Cascade: true}, "DROP TABLE SHOP.ITEMS CASCADE CONSTRAINTS;\n"},
		{sqldb.Operation{Kind: "add_column", Schema: "SHOP", Name: "ITEMS", Columns: []sqldb.ColumnDef{{Name: "PRICE", Type: "NUMBER(8,2)", Default: "0"}}},
			"ALTER TABLE SHOP.ITEMS ADD (PRICE NUMBER(8,2) DEFAULT 0 NOT NULL);\n"},
		{sqldb.Operation{Kind: "create_index", Schema: "SHOP", Name: "ITEMS", IndexColumns: []string{"PRICE", "UPPER(label)"}},
			"CREATE INDEX SHOP.ITEMS_PRICE_UPPER_IDX ON SHOP.ITEMS (PRICE, UPPER(label));\n"},
		{sqldb.Operation{Kind: "refresh_matview", Schema: "SHOP", Name: "MV"}, "BEGIN\n  DBMS_MVIEW.REFRESH('SHOP.MV');\nEND;\n/\n"},
		// Lower-case names are quoted inside the list (parsed as SQL names).
		{sqldb.Operation{Kind: "refresh_matview", Schema: "app", Name: "Sales MV"}, "BEGIN\n  DBMS_MVIEW.REFRESH('\"app\".\"Sales MV\"');\nEND;\n/\n"},
		{sqldb.Operation{Kind: "drop_function", Schema: "SHOP", Name: "PKG()", Target: "package"}, "DROP PACKAGE SHOP.PKG;\n"},
		{sqldb.Operation{Kind: "comment", Target: "column", Schema: "SHOP", Name: "ITEMS", Column: "PRICE", Comment: "net"}, "COMMENT ON COLUMN SHOP.ITEMS.PRICE IS 'net';\n"},
		{sqldb.Operation{Kind: "drop_schema", Name: "OLDAPP"}, "DROP USER OLDAPP CASCADE;\n"},
		{sqldb.Operation{Kind: "create_role", Role: &sqldb.RoleDef{Name: "APP", Password: "s3cret", Login: true, Privileges: []string{"create view"}, MemberOf: []string{"READER"}}},
			"CREATE USER APP IDENTIFIED BY \"s3cret\";\nGRANT CREATE SESSION, CREATE VIEW TO APP;\nGRANT READER TO APP;\n"},
		{sqldb.Operation{Kind: "create_role", Role: &sqldb.RoleDef{Name: "READER", IsRole: true, Privileges: []string{"SELECT ANY TABLE"}}},
			"CREATE ROLE READER;\nGRANT SELECT ANY TABLE TO READER;\n"},
		{sqldb.Operation{Kind: "create_role", Role: &sqldb.RoleDef{Name: "ADMIN", Password: "x", Login: false, Superuser: true}},
			"CREATE USER ADMIN IDENTIFIED BY \"x\" ACCOUNT LOCK;\nGRANT DBA TO ADMIN;\n"},
	} {
		got, err := buildSQL(c.op)
		if err != nil {
			t.Errorf("%s: %v", c.op.Kind, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.op.Kind, got, c.want)
		}
	}
	for _, kind := range []string{"create_database", "rename_database", "create_schema", "rename_role"} {
		if _, err := buildSQL(sqldb.Operation{Kind: kind, Name: "X", NewName: "Y"}); err == nil {
			t.Errorf("%s accepted", kind)
		}
	}
	if _, err := buildSQL(sqldb.Operation{Kind: "create_role", Role: &sqldb.RoleDef{Name: "U"}}); err == nil {
		t.Error("user without password accepted")
	}
}

func TestKeyCondition(t *testing.T) {
	where := func(keys []string, key map[string]interface{}) (string, string, []any, error) {
		stmts, err := sqldb.BuildChanges(changeDialect([]string{"A"}), "T", nil, keys, []sqldb.RowChange{{Kind: "delete", Key: key}})
		if err != nil {
			return "", "", nil, err
		}
		return strings.TrimSuffix(strings.TrimPrefix(stmts[0].Preview, "DELETE FROM T\nWHERE "), ";"),
			strings.TrimPrefix(stmts[0].SQL, "DELETE FROM T WHERE "), stmts[0].Args, nil
	}
	prev, q, args, err := where([]string{"ROWID"}, map[string]interface{}{"ROWID": "AAAR3sAAEAAAACXAAA"})
	if err != nil || prev != "ROWID = CHARTOROWID('AAAR3sAAEAAAACXAAA')" || q != "ROWID = CHARTOROWID(:1)" || len(args) != 1 {
		t.Fatalf("rowid %q %q %v %v", prev, q, args, err)
	}
	prev, q, args, _ = where([]string{"A", "B"}, map[string]interface{}{"A": "1", "B": nil})
	if prev != "A = '1' AND B IS NULL" || q != "A = :1 AND B IS NULL" || len(args) != 1 {
		t.Fatalf("composite %q %q %v", prev, q, args)
	}
}

func TestConnString(t *testing.T) {
	cs := connString(sqldb.ConnParams{Host: "acme.oracle.example.test", Port: 2484, User: "john@corp#acme@db", Password: "p/w", Database: "ORCLPDB1"})
	for _, part := range []string{"oracle://", "acme.oracle.example.test:2484", "/ORCLPDB1", "SSL=true", "SSL VERIFY=true"} {
		if !strings.Contains(cs, part) {
			t.Errorf("%q not in %s", part, cs)
		}
	}
	if strings.Contains(cs, "p/w") {
		t.Error("password not escaped")
	}
}

// The URL is parsed back by the driver: user names of the PAM proxy (with @
// and #) and passwords survive.
func TestConnStringParsed(t *testing.T) {
	cs := connString(sqldb.ConnParams{Host: "h.example", Port: 2484, User: "john@corp#acme@db@10.0.0.1", Password: "a@b/c?d", Database: "SVC"})
	u, err := url.Parse(cs)
	if err != nil {
		t.Fatal(err)
	}
	pw, _ := u.User.Password()
	if u.User.Username() != "john@corp#acme@db@10.0.0.1" || pw != "a@b/c?d" || u.Host != "h.example:2484" || u.Path != "/SVC" {
		t.Fatalf("parsed %q %q %q %q", u.User.Username(), pw, u.Host, u.Path)
	}
}

// Through the PAM proxy: external authentication by the client certificate
// (no user, no password) and the target before the service name.
func TestConnStringWallet(t *testing.T) {
	cert := tls.Certificate{}
	cs := connString(sqldb.ConnParams{Host: "fr-demo.oracle.example.test", Port: 2484, User: "ignored", Password: "ignored", Database: "ORCL",
		Target: "db.abc.eu-west-3.rds.amazonaws.com", ClientCert: &cert})
	cfg, err := configurations.ParseConfig(cs)
	if err != nil {
		t.Fatal(err)
	}
	// TLS is done by proxyDialer: no TLS of the driver over it.
	if cfg.ServiceName != "db.abc.eu-west-3.rds.amazonaws.com@ORCL" || cfg.UserID != "" || cfg.Password != "" || cfg.SSL {
		t.Fatalf("service %q user %q ssl %v", cfg.ServiceName, cfg.UserID, cfg.SSL)
	}
	if !slices.Contains(cfg.AuthService, "TCPS") {
		t.Fatalf("auth services %v", cfg.AuthService)
	}
	if strings.Contains(cs, "ignored") {
		t.Fatal("user or password sent with the certificate")
	}
}

// TIMESTAMP WITH TIME ZONE values keep their offset, in the session format
// the server reads them back with: editing one stores the same instant.
func TestTimeZoneValues(t *testing.T) {
	paris := time.FixedZone("", 3600)
	ts := time.Date(2026, 3, 4, 5, 6, 7, 0, paris)
	if got := *columnText(ts, true); got != "2026-03-04 05:06:07.0 +01:00" {
		t.Errorf("with time zone: %q", got)
	}
	if got := *columnText(ts.Add(120*time.Millisecond).In(time.FixedZone("", -(9*3600+1800))), true); got != "2026-03-03 18:36:07.12 -09:30" {
		t.Errorf("negative offset: %q", got)
	}
	if got := *columnText(ts, false); got != "2026-03-04 05:06:07" {
		t.Errorf("without time zone: %q", got)
	}
	found := false
	for _, q := range sessionSetup {
		if strings.Contains(q, "NLS_TIMESTAMP_TZ_FORMAT = 'YYYY-MM-DD HH24:MI:SS.FF TZH:TZM'") {
			found = true
		}
	}
	if !found {
		t.Error("NLS_TIMESTAMP_TZ_FORMAT does not read the offset back")
	}
	if !timeZoneTypes["TIMESTAMPTZ_DTY"] || timeZoneTypes["TIMESTAMP"] || timeZoneTypes["TIMESTAMPLTZ_DTY"] {
		t.Error("time zone types")
	}
}
