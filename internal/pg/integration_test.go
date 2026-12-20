package pg

import (
	"context"
	"privsock/internal/sqldb"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func mustExec(t *testing.T, m *Manager, tab, db, sql string) sqldb.QueryResult {
	t.Helper()
	res, err := m.Exec(tab, db, sql)
	if err != nil {
		t.Fatal(err)
	}
	if res.Error != nil {
		t.Fatalf("%s: %s", sql, res.Error.Message)
	}
	return res
}

func cell(s *string) string {
	if s == nil {
		return "<NULL>"
	}
	return *s
}

func TestOpen(t *testing.T) {
	requirePG(t)
	m := NewManager()
	defer m.CloseAll()
	info, err := m.Open("t", testParams)
	if err != nil {
		t.Fatal(err)
	}
	if info.Version == "" || info.CurrentUser != "postgres" || !info.Superuser || info.DefaultDatabase != "postgres" {
		t.Errorf("info = %+v", info)
	}
	bad := testParams
	bad.Password = "wrong"
	if _, err := m.Open("bad", bad); err == nil {
		t.Error("wrong password accepted")
	}
	if _, err := m.Databases("bad"); err == nil {
		t.Error("failed tab kept")
	}
	m.Close("t")
	if _, err := m.Databases("t"); err == nil {
		t.Error("closed tab still usable")
	}
}

func TestExplorer(t *testing.T) {
	m, tab := openTab(t)

	dbs, err := m.Databases(tab)
	if err != nil {
		t.Fatal(err)
	}
	if len(dbs) == 0 || dbs[0].Name != "postgres" || dbs[0].SizeBytes <= 0 || dbs[0].Encoding != "UTF8" || !dbs[0].AllowConn {
		t.Errorf("databases = %+v", dbs)
	}
	for _, d := range dbs {
		if strings.HasPrefix(d.Name, "template") {
			t.Errorf("template listed: %s", d.Name)
		}
	}

	schemas, err := m.Schemas(tab, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]sqldb.Schema{}
	for _, s := range schemas {
		found[s.Name] = s
		if strings.HasPrefix(s.Name, "pg_toast") || strings.HasPrefix(s.Name, "pg_temp") {
			t.Errorf("schema listed: %s", s.Name)
		}
	}
	if !found["pg_catalog"].System || !found["information_schema"].System || found["shop"].System ||
		found["shop"].Comment != "Boutique" || found["public"].Name == "" {
		t.Errorf("schemas = %+v", schemas)
	}

	obj, err := m.Objects(tab, "postgres", "shop")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]sqldb.Relation{}
	for _, r := range obj.Relations {
		kinds[r.Name] = r
	}
	for name, kind := range map[string]string{"customer": "table", "orders": "table", "nokey": "table", "v_orders": "view",
		"mv_count": "matview", "seq": "sequence", "customer_id_seq": "sequence"} {
		if kinds[name].Kind != kind {
			t.Errorf("%s: kind %q, want %q", name, kinds[name].Kind, kind)
		}
	}
	if c := kinds["customer"]; c.Comment != "Clients" || c.RowEstimate != 3 || c.SizeBytes <= 0 || c.Owner != "postgres" {
		t.Errorf("customer = %+v", c)
	}
	if v := kinds["v_orders"]; v.SizeBytes != -1 || v.RowEstimate != -1 {
		t.Errorf("view = %+v", v)
	}
	routines := map[string]sqldb.Routine{}
	for _, r := range obj.Routines {
		routines[r.Name] = r
	}
	if r := routines["add"]; r.Kind != "function" || r.Arguments != "a integer, b integer" || r.Returns != "integer" ||
		r.Language != "sql" || r.Comment != "Somme" {
		t.Errorf("add = %+v", r)
	}
	if r := routines["noop"]; r.Kind != "procedure" || r.Returns != "" {
		t.Errorf("noop = %+v", r)
	}
	if r := routines["touch"]; r.Returns != "trigger" || r.Language != "plpgsql" {
		t.Errorf("touch = %+v", r)
	}
	if !slices.Equal(obj.Types, []string{"addr", "pos", "status"}) {
		t.Errorf("types = %v", obj.Types)
	}

	d, err := m.TableDetails(tab, "postgres", "shop", "orders")
	if err != nil {
		t.Fatal(err)
	}
	if d.Kind != "table" || !slices.Equal(d.PrimaryKey, []string{"id"}) || len(d.Columns) != 5 {
		t.Fatalf("orders = %+v", d)
	}
	if c := d.Columns[0]; c.Name != "id" || c.Type != "bigint" || c.Nullable || c.Identity != "always" || c.Position != 1 {
		t.Errorf("id = %+v", c)
	}
	if c := d.Columns[2]; c.Type != "numeric(10,2)" || !c.Nullable {
		t.Errorf("amount = %+v", c)
	}
	if c := d.Columns[3]; c.Type != "shop.status" || c.Default != "'new'::shop.status" {
		t.Errorf("status = %+v", c)
	}
	if c := d.Columns[4]; !c.Generated || c.Default != "(amount * (2)::numeric)" {
		t.Errorf("total = %+v", c)
	}
	cons := map[string]sqldb.Constraint{}
	for _, c := range d.Constraints {
		cons[c.Kind] = c
	}
	if c := cons["foreign"]; c.RefSchema != "shop" || c.RefTable != "customer" || !slices.Equal(c.RefColumns, []string{"id"}) ||
		!slices.Equal(c.Columns, []string{"customer_id"}) || !strings.HasPrefix(c.Definition, "FOREIGN KEY (customer_id) REFERENCES shop.customer(id)") {
		t.Errorf("fk = %+v", c)
	}
	if c := cons["check"]; !strings.Contains(c.Definition, "amount >= ") {
		t.Errorf("check = %+v", c)
	}
	if c := cons["primary"]; c.Name != "orders_pkey" {
		t.Errorf("pk = %+v", c)
	}
	if len(d.Indexes) != 2 || !d.Indexes[0].Primary || d.Indexes[1].Name != "orders_customer_idx" || d.Indexes[1].Method != "btree" ||
		!slices.Equal(d.Indexes[1].Columns, []string{"customer_id"}) {
		t.Errorf("indexes = %+v", d.Indexes)
	}
	if len(d.Triggers) != 1 || d.Triggers[0].Name != "orders_touch" || !d.Triggers[0].Enabled ||
		!strings.Contains(d.Triggers[0].Definition, "EXECUTE FUNCTION shop.touch()") {
		t.Errorf("triggers = %+v", d.Triggers)
	}

	d, err = m.TableDetails(tab, "postgres", "shop", "customer")
	if err != nil {
		t.Fatal(err)
	}
	if d.Comment != "Clients" || d.Columns[1].Comment != "Adresse" || d.Columns[0].Default != "nextval('shop.customer_id_seq'::regclass)" {
		t.Errorf("customer = %+v", d)
	}
	var lower *sqldb.Index
	for i := range d.Indexes {
		if d.Indexes[i].Name == "customer_lower_idx" {
			lower = &d.Indexes[i]
		}
	}
	if lower == nil || !slices.Equal(lower.Columns, []string{"lower(name::text)"}) {
		t.Errorf("indexes = %+v", d.Indexes)
	}
	if cons := d.Constraints; len(cons) != 2 || cons[1].Kind != "unique" || !slices.Equal(cons[1].Columns, []string{"email"}) {
		t.Errorf("constraints = %+v", cons)
	}

	if _, err := m.TableDetails(tab, "postgres", "shop", "missing"); err == nil {
		t.Error("missing relation")
	}

	comp, err := m.Completion(tab, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(comp.Schemas, "shop") || slices.Contains(comp.Schemas, "pg_catalog") {
		t.Errorf("completion schemas = %v", comp.Schemas)
	}
	if !slices.Equal(comp.Tables["shop.customer"], []string{"id", "email", "name", "created"}) || comp.Tables["shop.v_orders"] == nil {
		t.Errorf("completion tables = %v", comp.Tables)
	}
	if _, ok := comp.Tables["customer"]; ok {
		t.Error("table outside the search_path completed bare")
	}
}

func TestRoles(t *testing.T) {
	m, tab := openTab(t)
	mustExec(t, m, tab, "", `CREATE ROLE r_readers; CREATE ROLE r_app LOGIN CONNECTION LIMIT 5 VALID UNTIL '2031-02-03 04:05:06+00' IN ROLE r_readers;
COMMENT ON ROLE r_app IS 'appli'`)
	roles, err := m.Roles(tab)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]sqldb.Role{}
	for _, r := range roles {
		byName[r.Name] = r
	}
	app := byName["r_app"]
	if !app.Login || app.ConnLimit != 5 || app.ValidUntil != "2031-02-03T04:05:06Z" || !slices.Equal(app.MemberOf, []string{"r_readers"}) ||
		app.Comment != "appli" || app.System || app.Superuser {
		t.Errorf("r_app = %+v", app)
	}
	if !slices.Equal(byName["r_readers"].Members, []string{"r_app"}) || byName["r_readers"].Login {
		t.Errorf("r_readers = %+v", byName["r_readers"])
	}
	if !byName["postgres"].Superuser || byName["postgres"].ConnLimit != -1 || !byName["pg_monitor"].System {
		t.Error("postgres / pg_monitor")
	}
}

func TestQuery(t *testing.T) {
	m, tab := openTab(t)
	ctx := context.Background()

	res, err := m.Query(ctx, tab, "c1", "postgres", `CREATE TEMP TABLE tq (a int, b text, c numeric, d shop.status);
INSERT INTO tq VALUES (1, 'x', 1.50, 'new'), (2, NULL, NULL, 'paid');
DO $$ BEGIN RAISE NOTICE 'hello %', 42; END $$;
SELECT * FROM tq ORDER BY a;
UPDATE tq SET b = 'y'`, 100)
	if err != nil {
		t.Fatal(err)
	}
	if res.Error != nil || len(res.Sets) != 5 {
		t.Fatalf("res = %+v", res)
	}
	if res.Sets[0].Command != "CREATE TABLE" || res.Sets[1].Command != "INSERT 0 2" || res.Sets[1].RowsAffected != 2 || res.Sets[4].RowsAffected != 2 {
		t.Errorf("tags = %q %q", res.Sets[0].Command, res.Sets[1].Command)
	}
	sel := res.Sets[3]
	if sel.Command != "SELECT 2" || len(sel.Rows) != 2 || len(sel.Columns) != 4 {
		t.Fatalf("select = %+v", sel)
	}
	wantCols := []sqldb.ResultColumn{{Name: "a", Type: "int4", Numeric: true}, {Name: "b", Type: "text"}, {Name: "c", Type: "numeric", Numeric: true}, {Name: "d", Type: "status"}}
	if !slices.Equal(sel.Columns, wantCols) {
		t.Errorf("columns = %+v", sel.Columns)
	}
	if cell(sel.Rows[0][2]) != "1.50" || sel.Rows[1][1] != nil || cell(sel.Rows[1][3]) != "paid" {
		t.Errorf("rows = %v %v", sel.Rows[0], sel.Rows[1])
	}
	if len(res.Notices) != 1 || res.Notices[0] != "NOTICE:  hello 42" {
		t.Errorf("notices = %q", res.Notices)
	}
	if res.TxStatus != "idle" {
		t.Errorf("tx = %s", res.TxStatus)
	}

	// Session state is kept (temporary table), errors keep the previous sets.
	script := "SELECT 1 AS one;\n-- é\nSELECT * FROM tq WHERE nope = 1; SELECT 2"
	res, err = m.Query(ctx, tab, "c1", "postgres", script, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sets) != 1 || res.Error == nil || res.Error.Code != "42703" || !strings.Contains(res.Error.Message, "nope") {
		t.Fatalf("res = %+v %+v", res, res.Error)
	}
	if want := len([]rune(script[:strings.Index(script, "nope")])) + 1; res.Error.Position != want {
		t.Errorf("position %d, want %d", res.Error.Position, want)
	}

	// Truncation.
	res, err = m.Query(ctx, tab, "c1", "postgres", "SELECT g FROM generate_series(1, 1000) g; SELECT 'after'", 10)
	if err != nil || res.Error != nil {
		t.Fatal(err, res.Error)
	}
	if len(res.Sets[0].Rows) != 10 || !res.Sets[0].Truncated || res.Sets[0].RowsAffected != 1000 || cell(res.Sets[1].Rows[0][0]) != "after" {
		t.Errorf("truncation = %+v", res.Sets[0].Command)
	}

	// Empty script, comments only.
	res, err = m.Query(ctx, tab, "c1", "postgres", "-- nothing\n", 10)
	if err != nil || res.Error != nil || len(res.Sets) != 0 {
		t.Errorf("empty = %+v %v", res, err)
	}

	// Another database reconnects the console (the temporary table is gone).
	mustExec(t, m, tab, "", "CREATE DATABASE other_db")
	res, err = m.Query(ctx, tab, "c1", "other_db", "SELECT current_database(); SELECT * FROM tq", 10)
	if err != nil || cell(res.Sets[0].Rows[0][0]) != "other_db" || res.Error == nil || res.Error.Code != "42P01" {
		t.Errorf("other db = %+v %v", res, err)
	}
	m.CloseConsole(tab, "c1")
	m.CloseConsole(tab, "c1")
	m.CloseConsole(tab, "unknown")
	mustExec(t, m, tab, "", "DROP DATABASE other_db WITH (FORCE)")
}

func TestQueryCancel(t *testing.T) {
	m, tab := openTab(t)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(300 * time.Millisecond)
		m.Cancel(tab, "c")
	}()
	start := time.Now()
	res, err := m.Query(context.Background(), tab, "c", "", "SELECT 1; SELECT pg_sleep(30); SELECT 3", 10)
	wg.Wait()
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 10*time.Second {
		t.Error("not canceled")
	}
	if res.Error == nil || res.Error.Code != "57014" || len(res.Sets) != 1 {
		t.Fatalf("res = %+v", res)
	}
	// The connection is still usable.
	res, err = m.Query(context.Background(), tab, "c", "", "SELECT 42", 10)
	if err != nil || res.Error != nil || cell(res.Sets[0].Rows[0][0]) != "42" {
		t.Errorf("after cancel: %+v %v", res, err)
	}
}

func TestManualTransactions(t *testing.T) {
	m, tab := openTab(t)
	ctx := context.Background()
	mustExec(t, m, tab, "", "CREATE TABLE public.tx_test (a int)")
	defer mustExec(t, m, tab, "", "DROP TABLE public.tx_test")
	count := func() string {
		res, err := m.Exec(tab, "", "SELECT count(*) FROM public.tx_test")
		if err != nil || res.Error != nil {
			t.Fatal(err, res.Error)
		}
		return cell(res.Sets[0].Rows[0][0])
	}
	if err := m.SetAutoCommit(tab, "c", false); err != nil {
		t.Fatal(err)
	}
	res, err := m.Query(ctx, tab, "c", "", "INSERT INTO public.tx_test VALUES (1); INSERT INTO public.tx_test VALUES (2)", 10)
	if err != nil || res.Error != nil || res.TxStatus != "transaction" {
		t.Fatalf("%+v %v", res, err)
	}
	if count() != "0" {
		t.Error("uncommitted rows visible")
	}
	res, err = m.Rollback(tab, "c")
	if err != nil || res.TxStatus != "idle" || len(res.Sets) != 1 || res.Sets[0].Command != "ROLLBACK" {
		t.Fatalf("rollback = %+v %v", res, err)
	}
	res, _ = m.Query(ctx, tab, "c", "", "INSERT INTO public.tx_test VALUES (3); SELECT 1/0", 10)
	if res.Error == nil || res.TxStatus != "failed" {
		t.Fatalf("failed tx = %+v", res)
	}
	res, _ = m.Query(ctx, tab, "c", "", "SELECT 1", 10)
	if res.Error == nil || res.Error.Code != "25P02" {
		t.Errorf("aborted tx = %+v", res.Error)
	}
	m.Rollback(tab, "c")
	m.Query(ctx, tab, "c", "", "INSERT INTO public.tx_test VALUES (4)", 10)
	res, err = m.Commit(tab, "c")
	if err != nil || res.Error != nil || res.TxStatus != "idle" || count() != "1" {
		t.Fatalf("commit = %+v %v (count %s)", res, err, count())
	}
	// Back in auto-commit, a pending transaction is committed.
	m.Query(ctx, tab, "c", "", "INSERT INTO public.tx_test VALUES (5)", 10)
	if err := m.SetAutoCommit(tab, "c", true); err != nil {
		t.Fatal(err)
	}
	if count() != "2" {
		t.Error("not committed when switching to auto-commit")
	}
	res, _ = m.Query(ctx, tab, "c", "", "INSERT INTO public.tx_test VALUES (6)", 10)
	if res.TxStatus != "idle" || count() != "3" {
		t.Error("auto-commit")
	}
	// Commit without transaction.
	if res, err := m.Commit(tab, "c"); err != nil || res.Error != nil || res.TxStatus != "idle" {
		t.Error("commit idle")
	}
}

func TestTableData(t *testing.T) {
	m, tab := openTab(t)
	td, err := m.TableData(tab, "postgres", "shop", "customer", sqldb.DataRequest{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if td.HiddenCtid || !td.Editable || !slices.Equal(td.KeyColumns, []string{"id"}) || td.Total != 3 || len(td.Result.Rows) != 2 ||
		cell(td.Result.Rows[0][1]) != "a@x" || td.SQL != "SELECT * FROM shop.customer\nORDER BY id\nLIMIT 2" {
		t.Errorf("customer = %+v", td)
	}
	td, err = m.TableData(tab, "postgres", "shop", "customer", sqldb.DataRequest{Where: "name IS NULL OR id = 2", OrderBy: "id DESC", Limit: 10, Offset: 1})
	if err != nil {
		t.Fatal(err)
	}
	if td.Total != 2 || len(td.Result.Rows) != 1 || cell(td.Result.Rows[0][0]) != "2" {
		t.Errorf("filtered = %+v", td)
	}
	td, err = m.TableData(tab, "postgres", "shop", "nokey", sqldb.DataRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if !td.HiddenCtid || !td.Editable || !slices.Equal(td.KeyColumns, []string{"ctid"}) || td.Result.Columns[0].Name != "ctid" ||
		len(td.Result.Rows) != 3 || cell(td.Result.Rows[0][0]) != "(0,1)" {
		t.Errorf("nokey = %+v", td)
	}
	td, err = m.TableData(tab, "postgres", "shop", "v_orders", sqldb.DataRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if td.Editable || td.HiddenCtid || len(td.Result.Rows) != 3 {
		t.Errorf("view = %+v", td)
	}
	if _, err := m.TableData(tab, "postgres", "shop", "customer", sqldb.DataRequest{Where: "nope"}); err == nil {
		t.Error("bad filter accepted")
	}
	if _, err := m.TableData(tab, "postgres", "shop", "customer", sqldb.DataRequest{Where: "true; DROP TABLE shop.customer"}); err == nil {
		t.Error("chained statement accepted")
	}
}

func TestApplyChanges(t *testing.T) {
	m, tab := openTab(t)
	mustExec(t, m, tab, "", `CREATE TABLE public.edit (id int PRIMARY KEY, name text, n int DEFAULT 7);
INSERT INTO public.edit VALUES (1, 'one', 1), (2, 'two', 2), (3, 'three', 3);
CREATE TABLE public.edit_nokey (a int, b text); INSERT INTO public.edit_nokey VALUES (1, 'x'), (1, 'x');`)
	defer mustExec(t, m, tab, "", "DROP TABLE public.edit, public.edit_nokey")

	changes := []sqldb.RowChange{
		{Kind: "delete", Key: map[string]interface{}{"id": "3"}},
		{Kind: "update", Key: map[string]interface{}{"id": "1"}, Values: map[string]interface{}{"name": "it's \\ one", "n": nil}},
		{Kind: "insert", Values: map[string]interface{}{"name": "four", "id": "4"}},
	}
	want := "DELETE FROM public.edit\nWHERE id = '3';\nUPDATE public.edit\nSET name = E'it''s \\\\ one', n = NULL\nWHERE id = '1';\n" +
		"INSERT INTO public.edit (id, name)\nVALUES ('4', 'four');\n"
	sql, err := m.ApplyChanges(tab, "", "public", "edit", changes, true)
	if err != nil || sql != want {
		t.Fatalf("dry run:\n%s\n%v", sql, err)
	}
	if res := mustExec(t, m, tab, "", "SELECT count(*) FROM public.edit"); cell(res.Sets[0].Rows[0][0]) != "3" {
		t.Error("dry run executed")
	}
	if sql, err = m.ApplyChanges(tab, "", "public", "edit", changes, false); err != nil || sql != want {
		t.Fatalf("apply: %v", err)
	}
	res := mustExec(t, m, tab, "", "SELECT id, name, n FROM public.edit ORDER BY id")
	got := ""
	for _, r := range res.Sets[0].Rows {
		got += cell(r[0]) + "|" + cell(r[1]) + "|" + cell(r[2]) + ";"
	}
	if got != `1|it's \ one|<NULL>;2|two|2;4|four|7;` {
		t.Errorf("table = %s", got)
	}

	// An error rolls everything back and names the statement.
	_, err = m.ApplyChanges(tab, "", "public", "edit", []sqldb.RowChange{
		{Kind: "update", Key: map[string]interface{}{"id": "2"}, Values: map[string]interface{}{"name": "changed"}},
		{Kind: "insert", Values: map[string]interface{}{"id": "1"}},
	}, false)
	if err == nil || !strings.Contains(err.Error(), "INSERT INTO public.edit (id)") || !strings.Contains(err.Error(), "edit_pkey") {
		t.Errorf("err = %v", err)
	}
	if res := mustExec(t, m, tab, "", "SELECT name FROM public.edit WHERE id = 2"); cell(res.Sets[0].Rows[0][0]) != "two" {
		t.Error("not rolled back")
	}
	// A row that does not exist (anymore): rolled back.
	_, err = m.ApplyChanges(tab, "", "public", "edit", []sqldb.RowChange{
		{Kind: "delete", Key: map[string]interface{}{"id": "2"}},
		{Kind: "delete", Key: map[string]interface{}{"id": "99"}},
	}, false)
	if err == nil || !strings.Contains(err.Error(), "0") {
		t.Errorf("err = %v", err)
	}
	if res := mustExec(t, m, tab, "", "SELECT count(*) FROM public.edit"); cell(res.Sets[0].Rows[0][0]) != "3" {
		t.Error("not rolled back")
	}
	// Insert with defaults only.
	if _, err := m.ApplyChanges(tab, "", "public", "edit_nokey", []sqldb.RowChange{{Kind: "insert"}}, false); err != nil {
		t.Error(err)
	}

	// Table without primary key: rows identified by ctid.
	td, err := m.TableData(tab, "", "public", "edit_nokey", sqldb.DataRequest{})
	if err != nil {
		t.Fatal(err)
	}
	ctid := cell(td.Result.Rows[1][0])
	sql, err = m.ApplyChanges(tab, "", "public", "edit_nokey", []sqldb.RowChange{
		{Kind: "update", Key: map[string]interface{}{"ctid": ctid}, Values: map[string]interface{}{"b": "y"}},
	}, false)
	if err != nil || sql != "UPDATE public.edit_nokey\nSET b = 'y'\nWHERE ctid = '"+ctid+"'::tid;\n" {
		t.Fatalf("%s %v", sql, err)
	}
	res = mustExec(t, m, tab, "", "SELECT count(*) FILTER (WHERE b = 'y'), count(*) FROM public.edit_nokey")
	if cell(res.Sets[0].Rows[0][0]) != "1" || cell(res.Sets[0].Rows[0][1]) != "3" {
		t.Errorf("ctid update: %v", res.Sets[0].Rows[0])
	}
	if _, err := m.ApplyChanges(tab, "", "shop", "v_orders", []sqldb.RowChange{{Kind: "delete", Key: map[string]interface{}{"id": "1"}}}, true); err == nil {
		t.Error("view editable")
	}
}

func TestBuildSQLServer(t *testing.T) {
	m, tab := openTab(t)

	// Databases: create, comment, rename, drop through Exec.
	sql, err := m.BuildSQL(tab, sqldb.Operation{Kind: "create_database", Name: "Gen DB", Owner: "postgres", Template: "template0", Encoding: "UTF8", Comment: "généré"})
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, m, tab, "", sql)
	if ddl, err := m.DDL(tab, "", "database", "", "Gen DB"); err != nil || !strings.HasPrefix(ddl, "CREATE DATABASE \"Gen DB\"\n    WITH OWNER = postgres") ||
		!strings.Contains(ddl, "COMMENT ON DATABASE \"Gen DB\" IS 'généré';") {
		t.Errorf("ddl = %s %v", ddl, err)
	}
	// A pool open on the database does not prevent renaming/dropping it.
	if _, err := m.Schemas(tab, "Gen DB"); err != nil {
		t.Fatal(err)
	}
	sql, _ = m.BuildSQL(tab, sqldb.Operation{Kind: "rename_database", Name: "Gen DB", NewName: "gen_db2"})
	mustExec(t, m, tab, "", sql)
	sql, _ = m.BuildSQL(tab, sqldb.Operation{Kind: "drop_database", Name: "gen_db2", Force: true})
	mustExec(t, m, tab, "", sql)

	// Tables and columns.
	sql, err = m.BuildSQL(tab, sqldb.Operation{Kind: "create_table", Schema: "public", Name: "gen", Comment: "t", Columns: []sqldb.ColumnDef{
		{Name: "id", Type: "int", PrimaryKey: true}, {Name: "code", Type: "varchar(10)", Unique: true, Comment: "c"},
		{Name: "qty", Type: "int", Nullable: true, Default: "1"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, m, tab, "", sql)
	defer m.Exec(tab, "", "DROP TABLE IF EXISTS public.gen")
	alter := func(col sqldb.ColumnDef) string {
		t.Helper()
		sql, err := m.BuildSQL(tab, sqldb.Operation{Kind: "alter_column", Schema: "public", Name: "gen", Column: col.Name, Columns: []sqldb.ColumnDef{col}})
		if err != nil {
			t.Fatal(err)
		}
		return sql
	}
	// Unchanged (aliases of the current types).
	if sql := alter(sqldb.ColumnDef{Name: "code", Type: "VARCHAR(10)", Comment: "c"}); !strings.HasPrefix(sql, "--") {
		t.Errorf("no change: %s", sql)
	}
	sql = alter(sqldb.ColumnDef{Name: "qty", Type: "bigint", Nullable: false, Default: "", Comment: "quantité"})
	want := "ALTER TABLE public.gen ALTER COLUMN qty TYPE bigint USING qty::bigint;\nALTER TABLE public.gen ALTER COLUMN qty SET NOT NULL;\n" +
		"ALTER TABLE public.gen ALTER COLUMN qty DROP DEFAULT;\nCOMMENT ON COLUMN public.gen.qty IS 'quantité';\n"
	if sql != want {
		t.Errorf("alter column:\n%s", sql)
	}
	mustExec(t, m, tab, "", sql)
	d, _ := m.TableDetails(tab, "", "public", "gen")
	if c := d.Columns[2]; c.Type != "bigint" || c.Nullable || c.Default != "" || c.Comment != "quantité" {
		t.Errorf("altered = %+v", c)
	}
	for _, op := range []sqldb.Operation{
		{Kind: "add_column", Schema: "public", Name: "gen", Columns: []sqldb.ColumnDef{{Name: "tags", Type: "text[]", Nullable: true}}},
		{Kind: "create_index", Schema: "public", Name: "gen", NewName: "gen_tags_idx", Method: "gin", IndexColumns: []string{"tags"}},
		{Kind: "comment", Target: "table", Schema: "public", Name: "gen", Comment: ""},
		{Kind: "rename_column", Schema: "public", Name: "gen", Column: "tags", NewName: "labels"},
		{Kind: "drop_index", Schema: "public", Name: "gen_tags_idx"},
		{Kind: "truncate_table", Schema: "public", Name: "gen"},
		{Kind: "drop_table", Schema: "public", Name: "gen"},
	} {
		sql, err := m.BuildSQL(tab, op)
		if err != nil {
			t.Fatal(op.Kind, err)
		}
		mustExec(t, m, tab, "", sql)
	}

	// drop_function picks PROCEDURE from pg_proc.
	mustExec(t, m, tab, "", "CREATE PROCEDURE public.gen_proc(a int) LANGUAGE sql AS $$ SELECT 1 $$")
	sql, _ = m.BuildSQL(tab, sqldb.Operation{Kind: "drop_function", Schema: "public", Name: "gen_proc(IN a integer)"})
	if sql != "DROP PROCEDURE public.gen_proc(IN a integer);\n" {
		t.Errorf("drop procedure: %s", sql)
	}
	mustExec(t, m, tab, "", sql)

	// Roles.
	mustExec(t, m, tab, "", "CREATE ROLE gen_readers; CREATE ROLE gen_writers")
	defer m.Exec(tab, "", "DROP ROLE IF EXISTS gen_app; DROP ROLE IF EXISTS gen_readers; DROP ROLE IF EXISTS gen_writers")
	def := sqldb.RoleDef{Name: "gen_app", Login: true, Inherit: true, ConnLimit: -1, Password: "pw", MemberOf: []string{"gen_readers"}, Comment: "app"}
	sql, err = m.BuildSQL(tab, sqldb.Operation{Kind: "create_role", Role: &def})
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, m, tab, "", sql)
	same := def
	same.Password = ""
	if sql, err := m.BuildSQL(tab, sqldb.Operation{Kind: "alter_role", Name: "gen_app", Role: &same}); err != nil || !strings.HasPrefix(sql, "--") {
		t.Errorf("alter role without change: %q %v", sql, err)
	}
	changed := same
	changed.CreateDB = true
	changed.Login = false
	changed.ConnLimit = 3
	changed.ValidUntil = "2030-01-01T00:00:00Z"
	changed.MemberOf = []string{"gen_writers"}
	changed.Comment = ""
	sql, err = m.BuildSQL(tab, sqldb.Operation{Kind: "alter_role", Name: "gen_app", Role: &changed})
	want = "ALTER ROLE gen_app WITH NOLOGIN CREATEDB CONNECTION LIMIT 3 VALID UNTIL '2030-01-01T00:00:00Z';\n" +
		"GRANT gen_writers TO gen_app;\nREVOKE gen_readers FROM gen_app;\nCOMMENT ON ROLE gen_app IS NULL;\n"
	if err != nil || sql != want {
		t.Fatalf("alter role:\n%s\n%v", sql, err)
	}
	mustExec(t, m, tab, "", sql)
	if sql, _ := m.BuildSQL(tab, sqldb.Operation{Kind: "alter_role", Name: "gen_app", Role: &changed}); !strings.HasPrefix(sql, "--") {
		t.Errorf("after alter: %s", sql)
	}
	ddl, err := m.DDL(tab, "", "role", "", "gen_app")
	if err != nil || !strings.Contains(ddl, "NOLOGIN") || !strings.Contains(ddl, "GRANT gen_writers TO gen_app;") {
		t.Errorf("role ddl = %s %v", ddl, err)
	}
	for _, op := range []sqldb.Operation{
		{Kind: "grant_role", Name: "gen_app", Target: "gen_readers"},
		{Kind: "revoke_role", Name: "gen_app", Target: "gen_readers"},
		{Kind: "drop_role", Name: "gen_app"},
	} {
		sql, _ := m.BuildSQL(tab, op)
		mustExec(t, m, tab, "", sql)
	}
	if _, err := m.BuildSQL(tab, sqldb.Operation{Kind: "alter_role", Name: "nobody", Role: &changed}); err == nil {
		t.Error("missing role")
	}
}

func TestDDL(t *testing.T) {
	m, tab := openTab(t)
	// The DDL of a table recreates it identically in another schema.
	ddl, err := m.DDL(tab, "", "table", "shop", "orders")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{
		"CREATE TABLE shop.orders (\n    id bigint GENERATED ALWAYS AS IDENTITY NOT NULL,",
		"    status shop.status DEFAULT 'new'::shop.status,",
		"    total numeric GENERATED ALWAYS AS ((amount * (2)::numeric)) STORED,",
		"    CONSTRAINT orders_pkey PRIMARY KEY (id),",
		"CREATE INDEX orders_customer_idx ON shop.orders USING btree (customer_id);",
		"CREATE TRIGGER orders_touch BEFORE UPDATE ON shop.orders",
	} {
		if !strings.Contains(ddl, part) {
			t.Errorf("table DDL lacks %q:\n%s", part, ddl)
		}
	}
	ddl, err = m.DDL(tab, "", "table", "shop", "customer")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ddl, "COMMENT ON TABLE shop.customer IS 'Clients';") || !strings.Contains(ddl, "COMMENT ON COLUMN shop.customer.email IS 'Adresse';") {
		t.Errorf("comments: %s", ddl)
	}
	copyDDL := strings.ReplaceAll(strings.ReplaceAll(ddl, "shop.customer", "ddl_copy.customer"), "customer_lower_idx", "customer_lower_idx2")
	mustExec(t, m, tab, "", "CREATE SCHEMA ddl_copy; CREATE SEQUENCE ddl_copy.customer_id_seq")
	defer m.Exec(tab, "", "DROP SCHEMA ddl_copy CASCADE")
	mustExec(t, m, tab, "", copyDDL)
	orig, _ := m.TableDetails(tab, "", "shop", "customer")
	cp, _ := m.TableDetails(tab, "", "ddl_copy", "customer")
	if len(orig.Columns) != len(cp.Columns) || len(orig.Constraints) != len(cp.Constraints) || len(orig.Indexes) != len(cp.Indexes) ||
		cp.Comment != "Clients" {
		t.Errorf("copy differs: %+v", cp)
	}

	// Function: re-executable as is.
	ddl, err = m.DDL(tab, "", "function", "shop", "add(a integer, b integer)")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ddl, "CREATE OR REPLACE FUNCTION shop.add(a integer, b integer)") || !strings.Contains(ddl, "COMMENT ON FUNCTION shop.add(a integer, b integer) IS 'Somme';") {
		t.Errorf("function ddl = %s", ddl)
	}
	mustExec(t, m, tab, "", ddl)
	if ddl, err = m.DDL(tab, "", "function", "shop", "noop()"); err != nil || !strings.Contains(ddl, "PROCEDURE shop.noop()") {
		t.Errorf("procedure ddl = %s %v", ddl, err)
	}
	mustExec(t, m, tab, "", ddl)

	for _, c := range []struct{ kind, schema, name, want string }{
		{"view", "shop", "v_orders", "CREATE OR REPLACE VIEW shop.v_orders AS\nSELECT o.id,"},
		{"matview", "shop", "mv_count", "CREATE MATERIALIZED VIEW shop.mv_count AS\nSELECT count(*) AS n"},
		{"sequence", "shop", "seq", "CREATE SEQUENCE shop.seq\n    AS bigint\n    INCREMENT BY 5\n    MINVALUE 1\n    MAXVALUE 9223372036854775807\n    START WITH 10\n    CACHE 1\n    NO CYCLE;\n"},
		{"index", "shop", "orders_customer_idx", "CREATE INDEX orders_customer_idx ON shop.orders USING btree (customer_id);\n"},
		{"schema", "", "shop", "CREATE SCHEMA shop AUTHORIZATION postgres;\nCOMMENT ON SCHEMA shop IS 'Boutique';\n"},
		{"role", "", "postgres", "CREATE ROLE postgres WITH\n    LOGIN\n    SUPERUSER"},
	} {
		ddl, err := m.DDL(tab, "", c.kind, c.schema, c.name)
		if err != nil || !strings.HasPrefix(ddl, c.want) {
			t.Errorf("%s ddl = %q %v", c.kind, ddl, err)
		}
	}
	mustExec(t, m, tab, "", strings.Replace(mustDDL(t, m, tab, "view", "shop", "v_orders"), "shop.v_orders", "ddl_copy.v", 1))
	// Partitioned table and partition.
	mustExec(t, m, tab, "", `CREATE TABLE ddl_copy.events (id int, at date NOT NULL) PARTITION BY RANGE (at);
CREATE TABLE ddl_copy.events_2024 PARTITION OF ddl_copy.events FOR VALUES FROM ('2024-01-01') TO ('2025-01-01')`)
	if ddl := mustDDL(t, m, tab, "partitioned", "ddl_copy", "events"); !strings.Contains(ddl, "\n)\nPARTITION BY RANGE (at);") {
		t.Errorf("partitioned ddl = %s", ddl)
	}
	if ddl := mustDDL(t, m, tab, "table", "ddl_copy", "events_2024"); ddl != "CREATE TABLE ddl_copy.events_2024 PARTITION OF ddl_copy.events\n    FOR VALUES FROM ('2024-01-01') TO ('2025-01-01');\n" {
		t.Errorf("partition ddl = %q", ddl)
	}
	if objs, _ := m.Objects(tab, "", "ddl_copy"); len(objs.Relations) != 5 || objs.Relations[2].Kind != "partitioned" || objs.Relations[2].SizeBytes < 0 {
		t.Errorf("objects = %+v", objs.Relations)
	}
	if _, err := m.DDL(tab, "", "function", "shop", "nope()"); err == nil {
		t.Error("missing function")
	}
}

func mustDDL(t *testing.T, m *Manager, tab, kind, schema, name string) string {
	t.Helper()
	ddl, err := m.DDL(tab, "", kind, schema, name)
	if err != nil {
		t.Fatal(err)
	}
	return ddl
}

func TestExecNotices(t *testing.T) {
	m, tab := openTab(t)
	res := mustExec(t, m, tab, "", "DO $$ BEGIN RAISE WARNING 'careful'; END $$; SELECT 1")
	if len(res.Notices) != 1 || res.Notices[0] != "WARNING:  careful" || len(res.Sets) != 2 {
		t.Errorf("res = %+v", res)
	}
	res, err := m.Exec(tab, "", "SELECT 1; SELECT nope; SELECT 3")
	if err != nil || res.Error == nil || res.Error.Position != len("SELECT 1; SELECT ")+1 || len(res.Sets) != 1 {
		t.Errorf("res = %+v %v", res, err)
	}
}

func TestConcurrentCalls(t *testing.T) {
	m, tab := openTab(t)
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := 0; i < 10; i++ {
		wg.Add(4)
		go func() { defer wg.Done(); _, err := m.Objects(tab, "", "shop"); errs <- err }()
		go func() { defer wg.Done(); _, err := m.TableDetails(tab, "", "shop", "orders"); errs <- err }()
		go func() {
			defer wg.Done()
			_, err := m.TableData(tab, "", "shop", "customer", sqldb.DataRequest{})
			errs <- err
		}()
		go func(i int) {
			defer wg.Done()
			_, err := m.Query(context.Background(), tab, "c"+strconv.Itoa(i%3), "", "SELECT pg_sleep(0.01)", 10)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	m.CloseAll()
	if _, err := m.Query(context.Background(), tab, "c0", "", "SELECT 1", 10); err == nil {
		t.Error("query after CloseAll")
	}
}

// A database in another encoding than UTF-8 (LATIN1 here, SQL_ASCII when the
// server was created in the C locale) opens and round-trips accented text:
// the client encoding is forced to UTF-8, as pgx's simple protocol requires.
func TestNonUTF8Database(t *testing.T) {
	m, tab := openTab(t)
	mustExec(t, m, tab, "", `CREATE DATABASE latin_db ENCODING 'LATIN1' LC_COLLATE 'C' LC_CTYPE 'C' TEMPLATE template0`)
	// Default client encoding of the database itself, as on a server created
	// in a non-UTF-8 locale.
	mustExec(t, m, tab, "", `ALTER DATABASE latin_db SET client_encoding = 'LATIN1'`)
	t.Cleanup(func() { _, _ = m.Exec(tab, "", `DROP DATABASE IF EXISTS latin_db WITH (FORCE)`) })
	res, err := m.Query(context.Background(), tab, "latin", "latin_db", `SELECT 'été' AS v, current_setting('server_encoding') AS enc`, 10)
	if err != nil {
		t.Fatal(err)
	}
	if res.Error != nil || len(res.Sets) != 1 || len(res.Sets[0].Rows) != 1 {
		t.Fatalf("res = %+v", res)
	}
	if row := res.Sets[0].Rows[0]; cell(row[0]) != "été" || cell(row[1]) != "LATIN1" {
		t.Fatalf("row = %s %s", cell(row[0]), cell(row[1]))
	}
	// The explorer's queries have parameters, which pgx only accepts with a
	// UTF-8 client encoding.
	mustExec(t, m, tab, "latin_db", `CREATE TABLE café (nom text PRIMARY KEY)`)
	objs, err := m.Objects(tab, "latin_db", "public")
	if err != nil {
		t.Fatal(err)
	}
	if len(objs.Relations) != 1 || objs.Relations[0].Name != "café" {
		t.Fatalf("relations = %+v", objs.Relations)
	}
}
