package app

import (
	"encoding/base64"
	"fmt"
	"os/exec"
	"privsock/internal/sqldb"
	"strings"
	"testing"
	"time"
)

// The database bindings run end to end against an embedded PostgreSQL,
// through the development connection (PRIVSOCK_DB_DEV, no PAM proxy nor login),
// in the order the database tab calls them.

const shopFixture = `
CREATE SCHEMA shop;
COMMENT ON SCHEMA shop IS 'Boutique';
CREATE TYPE shop.status AS ENUM ('new', 'paid');
CREATE TABLE shop.customer (
    id serial PRIMARY KEY,
    email text NOT NULL UNIQUE,
    name varchar(64)
);
COMMENT ON TABLE shop.customer IS 'Clients';
CREATE INDEX customer_name_idx ON shop.customer (name);
CREATE VIEW shop.v_customer AS SELECT id, email FROM shop.customer;
CREATE SEQUENCE shop.seq;
CREATE FUNCTION shop.add(a integer, b integer) RETURNS integer LANGUAGE sql IMMUTABLE AS $$ SELECT a + b $$;
CREATE TABLE shop.nokey (a int, b text);
INSERT INTO shop.customer (email, name) VALUES ('a@x', 'A'), ('b@x', 'B'), ('c@x', NULL);
INSERT INTO shop.nokey VALUES (1, 'x'), (2, 'y');
`

// mustQuery runs SQL in a console and fails on any error.
func mustQuery(t *testing.T, a *App, console, db, sql string) sqldb.QueryResult {
	t.Helper()
	res, err := a.DBQuery("db", console, db, sql)
	if err != nil {
		t.Fatal(err)
	}
	if res.Error != nil {
		t.Fatalf("%s: %s", sql, res.Error.Message)
	}
	return res
}

func mustExecSQL(t *testing.T, a *App, db, sql string) {
	t.Helper()
	res, err := a.DBExec("db", db, sql)
	if err != nil {
		t.Fatal(err)
	}
	if res.Error != nil {
		t.Fatalf("%s: %s", sql, res.Error.Message)
	}
}

// scalar returns the single value of a query.
func scalar(t *testing.T, a *App, sql string) string {
	t.Helper()
	res := mustQuery(t, a, "scalar", "shop", sql)
	if len(res.Sets) != 1 || len(res.Sets[0].Rows) != 1 {
		t.Fatalf("%s: %+v", sql, res.Sets)
	}
	if v := res.Sets[0].Rows[0][0]; v != nil {
		return *v
	}
	return "NULL"
}

func cell(v *string) string {
	if v == nil {
		return "NULL"
	}
	return *v
}

func TestDatabaseBindings(t *testing.T) {
	a := newTestApp(t)
	devDB(t, "postgres")

	// Not connected yet.
	_, err := a.DBDatabases("db")
	wantErr(t, err, "onglet de base de données non connecté")

	info, err := a.DBOpen("db", DevDBConnection)
	if err != nil {
		t.Fatal(err)
	}
	if info.Version == "" || info.CurrentUser != "postgres" || !info.Superuser || info.DefaultDatabase != "postgres" {
		t.Fatalf("server info %+v", info)
	}
	mustExecSQL(t, a, "", "DROP DATABASE IF EXISTS shop")
	mustExecSQL(t, a, "", "CREATE DATABASE shop")
	mustExecSQL(t, a, "shop", shopFixture)

	t.Run("explorer", func(t *testing.T) {
		dbs, err := a.DBDatabases("db")
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, d := range dbs {
			if strings.HasPrefix(d.Name, "template") {
				t.Fatalf("template listed: %s", d.Name)
			}
			found = found || (d.Name == "shop" && d.Owner == "postgres" && d.AllowConn)
		}
		if !found {
			t.Fatalf("shop not listed: %+v", dbs)
		}

		schemas, err := a.DBSchemas("db", "shop")
		if err != nil {
			t.Fatal(err)
		}
		bySchema := map[string]sqldb.Schema{}
		for _, s := range schemas {
			bySchema[s.Name] = s
		}
		if s := bySchema["shop"]; s.Comment != "Boutique" || s.System {
			t.Fatalf("shop schema %+v", s)
		}
		if _, ok := bySchema["public"]; !ok {
			t.Fatal("public schema missing")
		}

		objs, err := a.DBObjects("db", "shop", "shop")
		if err != nil {
			t.Fatal(err)
		}
		kinds := map[string]string{}
		for _, r := range objs.Relations {
			kinds[r.Name] = r.Kind
		}
		for name, kind := range map[string]string{"customer": "table", "nokey": "table", "v_customer": "view", "seq": "sequence"} {
			if kinds[name] != kind {
				t.Errorf("%s: kind %q, want %q (%v)", name, kinds[name], kind, kinds)
			}
		}
		if len(objs.Routines) != 1 || objs.Routines[0].Name != "add" || objs.Routines[0].Arguments != "a integer, b integer" {
			t.Fatalf("routines %+v", objs.Routines)
		}
		if strings.Join(objs.Types, ",") != "status" {
			t.Fatalf("types %v", objs.Types)
		}

		d, err := a.DBTableDetails("db", "shop", "shop", "customer")
		if err != nil {
			t.Fatal(err)
		}
		if d.Kind != "table" || d.Comment != "Clients" || strings.Join(d.PrimaryKey, ",") != "id" || len(d.Columns) != 3 {
			t.Fatalf("details %+v", d)
		}
		if c := d.Columns[1]; c.Name != "email" || c.Type != "text" || c.Nullable {
			t.Fatalf("email column %+v", c)
		}
		idx := map[string]bool{}
		for _, i := range d.Indexes {
			idx[i.Name] = true
		}
		if !idx["customer_name_idx"] || !idx["customer_pkey"] {
			t.Fatalf("indexes %+v", d.Indexes)
		}
		_, err = a.DBTableDetails("db", "shop", "shop", "missing")
		if err == nil {
			t.Fatal("details of a missing table")
		}

		comp, err := a.DBCompletion("db", "shop")
		if err != nil {
			t.Fatal(err)
		}
		if cols := comp.Tables["shop.customer"]; strings.Join(cols, ",") != "id,email,name" {
			t.Fatalf("completion %v", comp.Tables)
		}
	})

	t.Run("console", func(t *testing.T) {
		res := mustQuery(t, a, "c1", "shop", "SELECT 1 AS n; SELECT name FROM shop.customer ORDER BY id")
		if len(res.Sets) != 2 || res.TxStatus != "idle" {
			t.Fatalf("result %+v", res)
		}
		if s := res.Sets[0]; s.Command != "SELECT 1" || s.Columns[0].Name != "n" || !s.Columns[0].Numeric || cell(s.Rows[0][0]) != "1" {
			t.Fatalf("first set %+v", s)
		}
		if s := res.Sets[1]; len(s.Rows) != 3 || cell(s.Rows[1][0]) != "B" || s.Rows[2][0] != nil {
			t.Fatalf("second set %+v", s)
		}

		// An error keeps the previous results and points at its position.
		script := "SELECT 'é';\nSELECT * FROM nope"
		res, err := a.DBQuery("db", "c1", "shop", script)
		if err != nil {
			t.Fatal(err)
		}
		if res.Error == nil || res.Error.Code != "42P01" || !strings.Contains(res.Error.Message, "nope") {
			t.Fatalf("error %+v", res.Error)
		}
		if want := len([]rune(script[:strings.Index(script, "nope")])) + 1; res.Error.Position != want {
			t.Fatalf("error position %d, want %d", res.Error.Position, want)
		}
		if len(res.Sets) != 1 || cell(res.Sets[0].Rows[0][0]) != "é" {
			t.Fatalf("sets before the error %+v", res.Sets)
		}

		// Notices.
		res = mustQuery(t, a, "c1", "shop", "DO $$ BEGIN RAISE NOTICE 'hello %', 42; END $$")
		if len(res.Notices) != 1 || !strings.Contains(res.Notices[0], "hello 42") {
			t.Fatalf("notices %v", res.Notices)
		}

		// The row limit of the settings applies.
		s := a.GetSettings()
		s.DBMaxRows = 2
		if err := a.SaveSettings(s); err != nil {
			t.Fatal(err)
		}
		res = mustQuery(t, a, "c1", "shop", "SELECT generate_series(1, 5)")
		if len(res.Sets[0].Rows) != 2 || !res.Sets[0].Truncated {
			t.Fatalf("row limit not applied: %+v", res.Sets[0])
		}
		s.DBMaxRows = 0 // invalid: the default (500) applies
		if err := a.SaveSettings(s); err != nil {
			t.Fatal(err)
		}
		res = mustQuery(t, a, "c1", "shop", "SELECT generate_series(1, 600)")
		if len(res.Sets[0].Rows) != 500 || !res.Sets[0].Truncated {
			t.Fatalf("default row limit: %d rows", len(res.Sets[0].Rows))
		}

		// The console keeps its session state.
		mustQuery(t, a, "c1", "shop", "SET search_path = shop")
		if res := mustQuery(t, a, "c1", "shop", "SELECT count(*) FROM customer"); cell(res.Sets[0].Rows[0][0]) != "3" {
			t.Fatal("session state lost between statements")
		}
		a.DBCloseConsole("db", "c1")
		res, _ = a.DBQuery("db", "c1", "shop", "SELECT count(*) FROM customer")
		if res.Error == nil {
			t.Fatal("a closed console must start a new session")
		}
	})

	t.Run("cancel", func(t *testing.T) {
		done := make(chan sqldb.QueryResult, 1)
		go func() {
			res, _ := a.DBQuery("db", "slow", "shop", "SELECT pg_sleep(30)")
			done <- res
		}()
		// Wait until the statement runs on the server, then cancel it.
		deadline := time.Now().Add(20 * time.Second)
		for scalar(t, a, "SELECT count(*) FROM pg_stat_activity WHERE query = 'SELECT pg_sleep(30)' AND state = 'active'") != "1" {
			if time.Now().After(deadline) {
				t.Fatal("the statement never started")
			}
			time.Sleep(20 * time.Millisecond)
		}
		a.DBCancel("db", "slow")
		select {
		case res := <-done:
			if res.Error == nil || res.Error.Code != "57014" {
				t.Fatalf("canceled statement: %+v", res.Error)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("DBCancel did not interrupt the statement")
		}
		a.DBCancel("db", "unknown") // no-op
		a.DBCancel("nope", "slow")  // no-op
	})

	t.Run("transactions", func(t *testing.T) {
		count := func() string { return scalar(t, a, "SELECT count(*) FROM shop.nokey") }
		if err := a.DBSetAutoCommit("db", "tx", false); err != nil {
			t.Fatal(err)
		}
		res := mustQuery(t, a, "tx", "shop", "INSERT INTO shop.nokey VALUES (3, 'z')")
		if res.TxStatus != "transaction" {
			t.Fatalf("tx status %q", res.TxStatus)
		}
		if count() != "2" {
			t.Fatal("uncommitted row visible from another session")
		}
		res, err := a.DBRollback("db", "tx")
		if err != nil || res.TxStatus != "idle" || res.Sets[0].Command != "ROLLBACK" {
			t.Fatalf("rollback %+v %v", res, err)
		}
		if count() != "2" {
			t.Fatal("rolled back row kept")
		}

		// A failed statement leaves the transaction failed until rollback.
		res, _ = a.DBQuery("db", "tx", "shop", "SELECT 1/0")
		if res.Error == nil || res.TxStatus != "failed" {
			t.Fatalf("failed transaction %+v", res)
		}
		if _, err := a.DBRollback("db", "tx"); err != nil {
			t.Fatal(err)
		}

		mustQuery(t, a, "tx", "shop", "INSERT INTO shop.nokey VALUES (3, 'z')")
		res, err = a.DBCommit("db", "tx")
		if err != nil || res.TxStatus != "idle" || res.Error != nil {
			t.Fatalf("commit %+v %v", res, err)
		}
		if count() != "3" {
			t.Fatal("committed row missing")
		}
		// Nothing to commit: no-op.
		if res, err := a.DBCommit("db", "tx"); err != nil || len(res.Sets) != 0 {
			t.Fatalf("empty commit %+v %v", res, err)
		}

		// Back to auto-commit, an open transaction is committed.
		mustQuery(t, a, "tx", "shop", "DELETE FROM shop.nokey WHERE a = 3")
		if err := a.DBSetAutoCommit("db", "tx", true); err != nil {
			t.Fatal(err)
		}
		if count() != "2" {
			t.Fatal("switching to auto-commit did not commit")
		}
		a.DBCloseConsole("db", "tx")
	})

	t.Run("data editor", func(t *testing.T) {
		data, err := a.DBTableData("db", "shop", "shop", "customer", sqldb.DataRequest{Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		if !data.Editable || data.HiddenCtid || strings.Join(data.KeyColumns, ",") != "id" || data.Total != 3 || len(data.Result.Rows) != 2 || data.SQL == "" {
			t.Fatalf("page %+v", data)
		}
		data, err = a.DBTableData("db", "shop", "shop", "customer", sqldb.DataRequest{Where: "name = 'B'", OrderBy: "id DESC", Limit: 10})
		if err != nil || data.Total != 1 || cell(data.Result.Rows[0][1]) != "b@x" {
			t.Fatalf("filtered page %+v %v", data, err)
		}
		_, err = a.DBTableData("db", "shop", "shop", "customer", sqldb.DataRequest{Where: "nope = 1", Limit: 10})
		if err == nil {
			t.Fatal("invalid filter accepted")
		}
		view, err := a.DBTableData("db", "shop", "shop", "v_customer", sqldb.DataRequest{Limit: 10})
		if err != nil || view.Editable {
			t.Fatalf("view page %+v %v", view, err)
		}
		nokey, err := a.DBTableData("db", "shop", "shop", "nokey", sqldb.DataRequest{Limit: 10})
		if err != nil || !nokey.HiddenCtid || strings.Join(nokey.KeyColumns, ",") != "ctid" {
			t.Fatalf("table without key %+v %v", nokey, err)
		}

		changes := []sqldb.RowChange{
			{Kind: "update", Key: map[string]interface{}{"id": "2"}, Values: map[string]interface{}{"name": "Bee"}},
			{Kind: "update", Key: map[string]interface{}{"id": "3"}, Values: map[string]interface{}{"name": "it's"}},
			{Kind: "insert", Values: map[string]interface{}{"email": "d@x", "name": nil}},
			{Kind: "delete", Key: map[string]interface{}{"id": "1"}},
		}
		preview, err := a.DBApplyChanges("db", "shop", "shop", "customer", changes, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"UPDATE shop.customer", "INSERT INTO shop.customer", "DELETE FROM shop.customer", "'it''s'", "NULL"} {
			if !strings.Contains(preview, want) {
				t.Errorf("preview lacks %q:\n%s", want, preview)
			}
		}
		if scalar(t, a, "SELECT string_agg(coalesce(name, '-'), ',' ORDER BY id) FROM shop.customer") != "A,B,-" {
			t.Fatal("dry run modified the data")
		}

		if _, err := a.DBApplyChanges("db", "shop", "shop", "customer", changes, false); err != nil {
			t.Fatal(err)
		}
		if got := scalar(t, a, "SELECT string_agg(email || '=' || coalesce(name, '-'), ',' ORDER BY id) FROM shop.customer"); got != "b@x=Bee,c@x=it's,d@x=-" {
			t.Fatalf("after apply: %s", got)
		}

		// A change that does not hit exactly one row rolls everything back.
		_, err = a.DBApplyChanges("db", "shop", "shop", "customer", []sqldb.RowChange{
			{Kind: "update", Key: map[string]interface{}{"id": "2"}, Values: map[string]interface{}{"name": "changed"}},
			{Kind: "delete", Key: map[string]interface{}{"id": "999"}},
		}, false)
		if err == nil {
			t.Fatal("a change on a missing row must fail")
		}
		if scalar(t, a, "SELECT name FROM shop.customer WHERE id = 2") != "Bee" {
			t.Fatal("failed changes not rolled back")
		}
		if _, err := a.DBApplyChanges("db", "shop", "shop", "v_customer", changes[:1], true); err == nil {
			t.Fatal("a view must not be editable")
		}
	})

	t.Run("administration", func(t *testing.T) {
		sql, err := a.DBBuildSQL("db", sqldb.Operation{Kind: "create_table", Database: "shop", Schema: "shop", Name: "product", Comment: "Produits", Columns: []sqldb.ColumnDef{
			{Name: "id", Type: "int", PrimaryKey: true},
			{Name: "label", Type: "text", Nullable: true, Default: "'?'"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(sql, "CREATE TABLE shop.product") {
			t.Fatalf("generated SQL:\n%s", sql)
		}
		mustExecSQL(t, a, "shop", sql)
		d, err := a.DBTableDetails("db", "shop", "shop", "product")
		if err != nil || d.Comment != "Produits" || strings.Join(d.PrimaryKey, ",") != "id" {
			t.Fatalf("created table %+v %v", d, err)
		}

		sql, err = a.DBBuildSQL("db", sqldb.Operation{Kind: "rename_table", Database: "shop", Schema: "shop", Name: "product", NewName: "item"})
		if err != nil {
			t.Fatal(err)
		}
		mustExecSQL(t, a, "shop", sql)
		if _, err := a.DBTableDetails("db", "shop", "shop", "item"); err != nil {
			t.Fatalf("rename: %v", err)
		}
		if _, err := a.DBBuildSQL("db", sqldb.Operation{Kind: "unknown"}); err == nil {
			t.Fatal("unknown operation accepted")
		}

		// DBExec reports SQL errors in the result.
		res, err := a.DBExec("db", "shop", "CREATE TABLE shop.item (x int)")
		if err != nil || res.Error == nil || res.Error.Code != "42P07" {
			t.Fatalf("duplicate table: %+v %v", res.Error, err)
		}

		// Roles.
		role := sqldb.RoleDef{Name: "privsock_app", Login: true, Inherit: true, ConnLimit: 5, Password: "role-secret", Comment: "app"}
		sql, err = a.DBBuildSQL("db", sqldb.Operation{Kind: "create_role", Role: &role})
		if err != nil {
			t.Fatal(err)
		}
		mustExecSQL(t, a, "", "DROP ROLE IF EXISTS privsock_app")
		mustExecSQL(t, a, "", sql)
		t.Cleanup(func() { _, _ = a.DBExec("db", "", "DROP ROLE IF EXISTS privsock_app") })
		roles, err := a.DBRoles("db")
		if err != nil {
			t.Fatal(err)
		}
		var got *sqldb.Role
		for i := range roles {
			if roles[i].Name == "privsock_app" {
				got = &roles[i]
			}
		}
		if got == nil || !got.Login || got.Superuser || got.ConnLimit != 5 || got.Comment != "app" {
			t.Fatalf("role %+v", got)
		}

		// DDL.
		for _, c := range []struct{ kind, schema, name, want string }{
			{"table", "shop", "customer", "CREATE TABLE shop.customer"},
			{"view", "shop", "v_customer", "CREATE OR REPLACE VIEW shop.v_customer"},
			{"function", "shop", "add(a integer, b integer)", "CREATE OR REPLACE FUNCTION shop.add"},
			{"schema", "", "shop", "CREATE SCHEMA shop"},
			{"role", "", "privsock_app", "CREATE ROLE privsock_app"},
		} {
			ddl, err := a.DBDDL("db", "shop", c.kind, c.schema, c.name)
			if err != nil {
				t.Errorf("%s %s: %v", c.kind, c.name, err)
				continue
			}
			if !strings.Contains(ddl, c.want) {
				t.Errorf("%s %s DDL lacks %q:\n%s", c.kind, c.name, c.want, ddl)
			}
			if strings.Contains(ddl, "role-secret") {
				t.Errorf("password in the DDL of %s", c.name)
			}
		}
	})

	t.Run("close", func(t *testing.T) {
		a.DBClose("db")
		_, err := a.DBDatabases("db")
		wantErr(t, err, "onglet de base de données non connecté")
		_, err = a.DBQuery("db", "c", "", "SELECT 1")
		wantErr(t, err, "onglet de base de données non connecté")
		a.DBClose("db") // twice: no-op

		// Reopening works, and DROP DATABASE closes the other pools first.
		if _, err := a.DBOpen("db", DevDBConnection); err != nil {
			t.Fatal(err)
		}
		if _, err := a.DBSchemas("db", "shop"); err != nil {
			t.Fatal(err)
		}
		mustExecSQL(t, a, "", "DROP DATABASE shop")
		a.DBClose("db")
	})
}

func TestDatabaseOpenErrors(t *testing.T) {
	a := newTestApp(t)
	startPG(t)
	t.Setenv("PRIVSOCK_DB_DEV", fmt.Sprintf("host=127.0.0.1 port=%d user=postgres password=wrong dbname=postgres", pgPort))
	_, err := a.DBOpen("db", DevDBConnection)
	if err == nil || !strings.Contains(err.Error(), "password") {
		t.Fatalf("wrong password: %v", err)
	}
	t.Setenv("PRIVSOCK_DB_DEV", fmt.Sprintf("host=127.0.0.1 port=%d user=postgres password=%s dbname=nosuchdb", pgPort, pgPassword))
	_, err = a.DBOpen("db", DevDBConnection)
	wantErr(t, err, "nosuchdb")
	if _, err := a.DBDatabases("db"); err == nil {
		t.Fatal("a failed open must leave the tab disconnected")
	}
	t.Setenv("PRIVSOCK_DB_DEV", fmt.Sprintf("host=127.0.0.1 port=%d user=postgres", freePort(t)))
	if _, err := a.DBOpen("db", DevDBConnection); err == nil {
		t.Fatal("connected to a closed port")
	}
}

// TestPsqlConsole is a smoke test of the CLI tab, when psql is installed.
func TestPsqlConsole(t *testing.T) {
	psql, err := exec.LookPath("psql")
	if err != nil {
		t.Skip("psql not installed")
	}
	a := newTestApp(t)
	devDB(t, "postgres")
	s := a.GetSettings()
	s.PsqlPath = psql
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	data := make(chan string, 1024)
	closed := make(chan struct{}, 1)
	a.onEmit = func(name string, args ...interface{}) {
		switch name {
		case "ssh:data":
			data <- decodeB64(args[1].(string))
		case "ssh:closed":
			closed <- struct{}{}
		}
	}
	if err := a.DBPsqlStart("psql", DevDBConnection, "", 100, 30); err != nil {
		t.Fatal(err)
	}
	if err := a.SSHWrite("psql", "SELECT 40 + 2 AS answer;\n"); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	timeout := time.After(20 * time.Second)
	for !strings.Contains(out.String(), "42") {
		select {
		case d := <-data:
			out.WriteString(d)
		case <-closed:
			t.Fatalf("psql exited:\n%s", out.String())
		case <-timeout:
			t.Fatalf("no answer from psql:\n%s", out.String())
		}
	}
	if strings.Contains(out.String(), pgPassword) {
		t.Fatal("password shown in the terminal")
	}
	_ = a.SSHWrite("psql", "\\q\n")
	select {
	case <-closed:
	case <-time.After(20 * time.Second):
		a.SSHClose("psql")
	}
}

func decodeB64(s string) string {
	b, _ := base64.StdEncoding.DecodeString(s)
	return string(b)
}
