package pg

import (
	"privsock/internal/sqldb"
	"reflect"
	"testing"
)

func TestSplitStatements(t *testing.T) {
	cases := []struct {
		name   string
		script string
		want   []string
	}{
		{"simple", "SELECT 1; SELECT 2", []string{"SELECT 1", "SELECT 2"}},
		{"trailing semicolons and blanks", "  SELECT 1;;\n\n ;  ", []string{"SELECT 1"}},
		{"single quotes", "SELECT 'a;b', 'it''s;'; SELECT 3", []string{"SELECT 'a;b', 'it''s;'", "SELECT 3"}},
		{"escape string", `SELECT E'a\';b'; SELECT 4`, []string{`SELECT E'a\';b'`, "SELECT 4"}},
		{"backslash in standard string", `SELECT 'a\'; SELECT 5`, []string{`SELECT 'a\'`, "SELECT 5"}},
		{"identifier ending in e", `SELECT name'x;y'`, []string{`SELECT name'x;y'`}},
		{"double quotes", `SELECT 1 AS "a;""b"; SELECT 6`, []string{`SELECT 1 AS "a;""b"`, "SELECT 6"}},
		{"dollar quotes", "DO $$ BEGIN PERFORM 1; END $$; SELECT 7", []string{"DO $$ BEGIN PERFORM 1; END $$", "SELECT 7"}},
		{"tagged dollar quotes", "SELECT $f$ a; $$ b; $f$; SELECT 8", []string{"SELECT $f$ a; $$ b; $f$", "SELECT 8"}},
		{"parameter is not a quote", "SELECT $1; SELECT 9", []string{"SELECT $1", "SELECT 9"}},
		{"line comment", "SELECT 1 -- a; b\n; SELECT 10", []string{"SELECT 1 -- a; b", "SELECT 10"}},
		{"nested block comment", "SELECT /* a; /* b; */ c; */ 1; SELECT 11", []string{"SELECT /* a; /* b; */ c; */ 1", "SELECT 11"}},
		{"comment only statements dropped", "-- only a comment\n; /* x */ ; SELECT 12", []string{"SELECT 12"}},
		{"leading comment kept", "-- head\nSELECT 13", []string{"-- head\nSELECT 13"}},
		{"begin atomic", "CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; SELECT CASE WHEN true THEN 2 END; END; SELECT 14",
			[]string{"CREATE FUNCTION f() RETURNS int LANGUAGE sql BEGIN ATOMIC SELECT 1; SELECT CASE WHEN true THEN 2 END; END", "SELECT 14"}},
		{"transaction begin is a statement", "BEGIN; SELECT 15; COMMIT", []string{"BEGIN", "SELECT 15", "COMMIT"}},
		{"unterminated quote", "SELECT 'abc; SELECT 16", []string{"SELECT 'abc; SELECT 16"}},
		{"unicode", "SELECT 'é;è'; SELECT 'ü'", []string{"SELECT 'é;è'", "SELECT 'ü'"}},
		{"rule actions in parentheses", "CREATE RULE r AS ON INSERT TO t DO ALSO (INSERT INTO a VALUES (1); INSERT INTO b VALUES (2)); SELECT 1",
			[]string{"CREATE RULE r AS ON INSERT TO t DO ALSO (INSERT INTO a VALUES (1); INSERT INTO b VALUES (2))", "SELECT 1"}},
		{"unbalanced closing parenthesis", "SELECT 1);SELECT 2", []string{"SELECT 1)", "SELECT 2"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, s := range splitStatements(c.script) {
				got = append(got, s.SQL)
				if c.script[s.Offset:s.Offset+len(s.SQL)] != s.SQL {
					t.Errorf("offset %d does not point to %q", s.Offset, s.SQL)
				}
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestQuoting(t *testing.T) {
	for in, want := range map[string]string{
		"abc": "abc", "Abc": `"Abc"`, "a b": `"a b"`, "user": `"user"`, `a"b`: `"a""b"`, "_x1$": "_x1$", "1a": `"1a"`, "": `""`,
	} {
		if got := quoteIdent(in); got != want {
			t.Errorf("quoteIdent(%q) = %s, want %s", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"abc": "'abc'", "it's": "'it''s'", `a\b`: `E'a\\b'`, `it's \n`: `E'it''s \\n'`,
	} {
		if got := quoteLiteral(in); got != want {
			t.Errorf("quoteLiteral(%q) = %s, want %s", in, got, want)
		}
	}
	if literal(nil) != "NULL" || literal(1.5) != "'1.5'" || literal(true) != "'true'" {
		t.Error("literal")
	}
	if connString, _ := connString(sqldb.ConnParams{Host: "h", Port: 5432, User: `me#sub@user@10.0.0.1#net`, Password: `p'w\d`}, "db"); connString !=
		`host='h' port=5432 user='me#sub@user@10.0.0.1#net' password='p\'w\\d' dbname='db' sslmode=verify-full connect_timeout=60 application_name=privsock` {
		t.Error(connString)
	}
	if _, err := connString(sqldb.ConnParams{Host: "h", SSLMode: "prefer"}, "db"); err == nil {
		t.Error("prefer accepted")
	}
}

func TestNormType(t *testing.T) {
	for _, p := range [][2]string{
		{"int", "integer"}, {"VARCHAR(64)", "character varying(64)"}, {"timestamptz", "timestamp with time zone"},
		{"timestamp(3) with time zone", "timestamp(3) with time zone"}, {"timestamptz(3)", "timestamp(3) with time zone"},
		{"int[]", "integer[]"}, {"numeric(10, 2)", "numeric(10,2)"},
	} {
		if normType(p[0]) != normType(p[1]) {
			t.Errorf("normType(%q) = %q, normType(%q) = %q", p[0], normType(p[0]), p[1], normType(p[1]))
		}
	}
	if normType("text") == normType("varchar") {
		t.Error("text = varchar")
	}
}
