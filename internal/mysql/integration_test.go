package mysql

import (
	"context"
	"slices"
	"strings"
	"testing"

	"privsock/internal/sqldb"
)

func cell(s *string) string {
	if s == nil {
		return "NULL"
	}
	return *s
}

func TestOpen(t *testing.T) {
	p := startServer(t)
	m := NewManager()
	defer m.CloseAll()
	info, err := m.Open("t1", p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Dialect != sqldb.DialectMySQL || info.Version == "" || info.CurrentUser == "" || info.DefaultDatabase != "shop" {
		t.Fatalf("server info %+v", info)
	}
	// A wrong port is a connection error, not a hang.
	bad := p
	bad.Port = 1
	if _, err := m.Open("t2", bad); err == nil {
		t.Fatal("connected to a closed port")
	}
	if _, err := m.Databases("t2"); err == nil {
		t.Fatal("failed tab kept")
	}
}

func TestExplorer(t *testing.T) {
	m, tab := openTab(t)
	dbs, err := m.Databases(tab)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, d := range dbs {
		names = append(names, d.Name)
	}
	if !slices.Contains(names, "shop") || names[len(names)-1] != "information_schema" && names[0] != "shop" {
		t.Fatalf("databases %v (system ones last)", names)
	}
	schemas, _ := m.Schemas(tab, "shop")
	if len(schemas) != 1 || schemas[0].Name != "shop" {
		t.Fatalf("schemas %+v", schemas)
	}
	objs, err := m.Objects(tab, "shop", "shop")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, r := range objs.Relations {
		kinds[r.Name] = r.Kind
	}
	if kinds["customers"] != "table" || kinds["orders"] != "table" || kinds["big_orders"] != "view" {
		t.Fatalf("relations %+v", objs.Relations)
	}

	d, err := m.TableDetails(tab, "shop", "shop", "customers")
	if err != nil {
		t.Fatal(err)
	}
	if d.Kind != "table" || d.Comment != "the customers" || len(d.Columns) != 4 {
		t.Fatalf("details %+v", d)
	}
	id, name, city := d.Columns[0], d.Columns[1], d.Columns[2]
	if id.Identity != "auto_increment" || name.Nullable || name.Comment != "full name" || !city.Nullable || city.Default != "'Paris'" {
		t.Fatalf("columns %+v", d.Columns)
	}
	if !slices.Equal(d.PrimaryKey, []string{"id"}) {
		t.Fatalf("primary key %v", d.PrimaryKey)
	}
	o, _ := m.TableDetails(tab, "shop", "shop", "orders")
	found := false
	for _, ix := range o.Indexes {
		if ix.Name == "idx_customer" && slices.Equal(ix.Columns, []string{"customer_id"}) && !ix.Unique {
			found = true
		}
	}
	if !found {
		t.Fatalf("indexes %+v", o.Indexes)
	}
	if _, err := m.TableDetails(tab, "shop", "shop", "nope"); err == nil {
		t.Fatal("details of a missing table")
	}

	comp, err := m.Completion(tab, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(comp.Schemas, "shop") || !slices.Equal(comp.Tables["orders"], []string{"id", "customer_id", "amount", "note"}) || comp.Tables["shop.orders"] == nil {
		t.Fatalf("completion %+v", comp)
	}
}

func TestQuery(t *testing.T) {
	m, tab := openTab(t)
	res, err := m.Query(context.Background(), tab, "c1", "shop", `
-- two statements, a comment, a string with ; and a quote
SELECT name, city FROM customers WHERE name <> 'x;y' ORDER BY id;
# another comment
SELECT 'it''s', NULL, 42;`, 100)
	if err != nil {
		t.Fatal(err)
	}
	if res.Error != nil || len(res.Sets) != 2 {
		t.Fatalf("result %+v", res)
	}
	s0 := res.Sets[0]
	if len(s0.Columns) != 2 || s0.Columns[0].Name != "name" || len(s0.Rows) != 3 || cell(s0.Rows[2][0]) != "Chloé" || cell(s0.Rows[1][1]) != "NULL" {
		t.Fatalf("first set %+v", s0)
	}
	s1 := res.Sets[1]
	if cell(s1.Rows[0][0]) != "it's" || s1.Rows[0][1] != nil || !s1.Columns[2].Numeric {
		t.Fatalf("second set %+v %+v", s1.Columns, s1.Rows)
	}

	// Truncation, errors with their position, statements kept before the error.
	res, _ = m.Query(context.Background(), tab, "c1", "shop", "SELECT * FROM orders;\nSELEC 1;", 2)
	if len(res.Sets) != 1 || !res.Sets[0].Truncated || len(res.Sets[0].Rows) != 2 {
		t.Fatalf("truncation %+v", res.Sets)
	}
	if res.Error == nil || res.Error.Code == "" {
		t.Fatalf("error %+v", res.Error)
	}

	// Statements without rows: affected rows and command tag.
	res, _ = m.Query(context.Background(), tab, "c1", "shop", "UPDATE orders SET note = 'x' WHERE customer_id = 1", 10)
	if res.Error != nil || len(res.Sets) != 1 || res.Sets[0].Command != "UPDATE 2" || res.Sets[0].RowsAffected != 2 {
		t.Fatalf("update %+v %+v", res.Sets, res.Error)
	}
	// Warnings become notices.
	res, _ = m.Query(context.Background(), tab, "c1", "shop", "SELECT 1/0", 10)
	if len(res.Notices) == 0 || !strings.Contains(res.Notices[0], "1365") {
		t.Fatalf("notices %v", res.Notices)
	}
}

func TestManualTransactions(t *testing.T) {
	m, tab := openTab(t)
	ctx := context.Background()
	if err := m.SetAutoCommit(tab, "tx", false); err != nil {
		t.Fatal(err)
	}
	res, _ := m.Query(ctx, tab, "tx", "shop", "INSERT INTO logbook VALUES ('09:00', 'tx')", 10)
	if res.Error != nil || res.TxStatus != "transaction" {
		t.Fatalf("in transaction %+v", res)
	}
	res, err := m.Rollback(tab, "tx")
	if err != nil || res.TxStatus != "idle" {
		t.Fatalf("rollback %+v %v", res, err)
	}
	res, _ = m.Query(ctx, tab, "other", "shop", "SELECT COUNT(*) FROM logbook WHERE line = 'tx'", 10)
	if cell(res.Sets[0].Rows[0][0]) != "0" {
		t.Fatalf("rolled back row visible: %+v", res.Sets[0].Rows)
	}
	_, _ = m.Query(ctx, tab, "tx", "shop", "INSERT INTO logbook VALUES ('09:01', 'kept')", 10)
	if res, err := m.Commit(tab, "tx"); err != nil || res.TxStatus != "idle" {
		t.Fatalf("commit %+v %v", res, err)
	}
	res, _ = m.Query(ctx, tab, "other", "shop", "SELECT COUNT(*) FROM logbook WHERE line = 'kept'", 10)
	if cell(res.Sets[0].Rows[0][0]) != "1" {
		t.Fatalf("committed row missing: %+v", res.Sets[0].Rows)
	}
	m.CloseConsole(tab, "tx")
	if err := m.SetAutoCommit(tab, "tx", true); err != nil {
		t.Fatal(err)
	}
}

func TestTableData(t *testing.T) {
	m, tab := openTab(t)
	page, err := m.TableData(tab, "shop", "shop", "customers", sqldb.DataRequest{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !page.Editable || !slices.Equal(page.KeyColumns, []string{"id"}) || page.Total != 3 || len(page.Result.Rows) != 2 || page.HiddenCtid {
		t.Fatalf("page %+v", page)
	}
	page, err = m.TableData(tab, "shop", "shop", "customers", sqldb.DataRequest{Where: "city = 'Paris'", OrderBy: "name DESC"})
	if err != nil || len(page.Result.Rows) != 1 || cell(page.Result.Rows[0][1]) != "Chloé" || page.Total != 1 {
		t.Fatalf("filtered page %+v %v", page, err)
	}
	// One statement only in a filter.
	if _, err := m.TableData(tab, "shop", "shop", "customers", sqldb.DataRequest{Where: "1=1; DROP TABLE orders"}); err == nil {
		t.Fatal("chained statement accepted in a filter")
	}
	// No key: read-only; views: read-only.
	if page, _ := m.TableData(tab, "shop", "shop", "logbook", sqldb.DataRequest{}); page.Editable {
		t.Fatal("table without key editable")
	}
	if page, _ := m.TableData(tab, "shop", "shop", "big_orders", sqldb.DataRequest{}); page.Editable {
		t.Fatal("view editable")
	}
}

func TestApplyChanges(t *testing.T) {
	m, tab := openTab(t)
	str := func(s string) interface{} { return s }
	changes := []sqldb.RowChange{
		{Kind: "insert", Values: map[string]interface{}{"name": str("Dan \\ O'Neil"), "city": nil}},
		{Kind: "update", Key: map[string]interface{}{"id": str("2")}, Values: map[string]interface{}{"city": str("Nice")}},
	}
	preview, err := m.ApplyChanges(tab, "shop", "shop", "customers", changes, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(preview, "INSERT INTO `shop`.`customers` (`name`, `city`)") || !strings.Contains(preview, `'Dan \\ O''Neil'`) ||
		!strings.Contains(preview, "WHERE `id` = '2'") {
		t.Fatalf("preview:\n%s", preview)
	}
	if _, err := m.ApplyChanges(tab, "shop", "shop", "customers", changes, false); err != nil {
		t.Fatal(err)
	}
	res, _ := m.Query(context.Background(), tab, "c", "shop", "SELECT name, city FROM customers WHERE name LIKE 'Dan%' OR id = 2 ORDER BY id", 10)
	if len(res.Sets[0].Rows) != 2 || cell(res.Sets[0].Rows[0][1]) != "Nice" || cell(res.Sets[0].Rows[1][0]) != `Dan \ O'Neil` {
		t.Fatalf("after changes %+v", res.Sets[0].Rows)
	}
	// A change that hits no row rolls everything back.
	bad := []sqldb.RowChange{
		{Kind: "update", Key: map[string]interface{}{"id": str("1")}, Values: map[string]interface{}{"city": str("Rome")}},
		{Kind: "delete", Key: map[string]interface{}{"id": str("999")}},
	}
	if _, err := m.ApplyChanges(tab, "shop", "shop", "customers", bad, false); err == nil {
		t.Fatal("change of a missing row accepted")
	}
	res, _ = m.Query(context.Background(), tab, "c", "shop", "SELECT city FROM customers WHERE id = 1", 10)
	if cell(res.Sets[0].Rows[0][0]) != "Lyon" {
		t.Fatalf("not rolled back: %+v", res.Sets[0].Rows)
	}
	if _, err := m.ApplyChanges(tab, "shop", "shop", "logbook", bad, true); err == nil {
		t.Fatal("changes on a table without key")
	}
}

func TestDDLAndAdministration(t *testing.T) {
	m, tab := openTab(t)
	ddl, err := m.DDL(tab, "shop", "table", "shop", "customers")
	if err != nil || !strings.HasPrefix(ddl, "CREATE TABLE `customers`") || !strings.HasSuffix(ddl, ";\n") {
		t.Fatalf("table DDL %q %v", ddl, err)
	}
	if ddl, err := m.DDL(tab, "shop", "view", "shop", "big_orders"); err != nil || !strings.Contains(ddl, "VIEW") {
		t.Fatalf("view DDL %q %v", ddl, err)
	}
	if ddl, err := m.DDL(tab, "shop", "database", "", "shop"); err != nil || !strings.Contains(ddl, "CREATE DATABASE `shop`") {
		t.Fatalf("database DDL %q %v", ddl, err)
	}
	if ddl, err := m.DDL(tab, "shop", "index", "shop", "orders.idx_customer"); err != nil || ddl != "CREATE INDEX `idx_customer` ON `shop`.`orders` (`customer_id`) USING BTREE;\n" {
		t.Fatalf("index DDL %q %v", ddl, err)
	}

	// Generated SQL, run on the server.
	ops := []sqldb.Operation{
		{Kind: "create_table", Schema: "shop", Name: "products", Comment: "catalog", Columns: []sqldb.ColumnDef{
			{Name: "sku", Type: "VARCHAR(16)", PrimaryKey: true},
			{Name: "label", Type: "VARCHAR(80)", Nullable: true, Comment: "shown"},
			{Name: "price", Type: "DECIMAL(8,2)", Default: "0"},
		}},
		{Kind: "add_column", Schema: "shop", Name: "products", Columns: []sqldb.ColumnDef{{Name: "stock", Type: "INT", Nullable: true}}},
		{Kind: "alter_column", Schema: "shop", Name: "products", Column: "stock", Columns: []sqldb.ColumnDef{{Name: "stock", Type: "BIGINT", Default: "0"}}},
		{Kind: "rename_column", Schema: "shop", Name: "products", Column: "label", NewName: "title"},
		{Kind: "create_index", Schema: "shop", Name: "products", IndexColumns: []string{"title"}},
		{Kind: "rename_table", Schema: "shop", Name: "products", NewName: "items"},
	}
	for _, op := range ops {
		q, err := m.BuildSQL(tab, op)
		if err != nil {
			t.Fatalf("%s: %v", op.Kind, err)
		}
		res, err := m.Exec(tab, "shop", q)
		if err != nil || res.Error != nil {
			t.Fatalf("%s: %s → %v %+v", op.Kind, q, err, res.Error)
		}
	}
	d, err := m.TableDetails(tab, "shop", "shop", "items")
	if err != nil {
		t.Fatal(err)
	}
	cols := map[string]sqldb.Column{}
	for _, c := range d.Columns {
		cols[c.Name] = c
	}
	if d.Comment != "catalog" || cols["stock"].Type != "bigint" || cols["stock"].Nullable || cols["title"].Comment != "shown" || !slices.Equal(d.PrimaryKey, []string{"sku"}) {
		t.Fatalf("table after administration %+v", d)
	}
	// Table comment (not applied by the test server: the SQL is checked).
	if q, err := m.BuildSQL(tab, sqldb.Operation{Kind: "comment", Target: "table", Schema: "shop", Name: "items", Comment: "the 'catalog'"}); err != nil ||
		q != "ALTER TABLE `shop`.`items` COMMENT = 'the ''catalog''';\n" {
		t.Fatalf("table comment %q %v", q, err)
	}
	// Column comment: MODIFY with the current definition.
	if q, err := m.BuildSQL(tab, sqldb.Operation{Kind: "comment", Target: "column", Schema: "shop", Name: "items", Column: "price", Comment: "net"}); err != nil ||
		q != "ALTER TABLE `shop`.`items` MODIFY COLUMN `price` decimal(8,2) NOT NULL DEFAULT 0 COMMENT 'net';\n" {
		t.Fatalf("column comment %q %v", q, err)
	}
	q, _ := m.BuildSQL(tab, sqldb.Operation{Kind: "drop_index", Schema: "shop", Table: "items", Name: "idx_products_title"})
	if res, err := m.Exec(tab, "shop", q); err != nil || res.Error != nil {
		t.Fatalf("drop index %s %+v %v", q, res.Error, err)
	}
	q, _ = m.BuildSQL(tab, sqldb.Operation{Kind: "drop_table", Schema: "shop", Name: "items"})
	if res, err := m.Exec(tab, "shop", q); err != nil || res.Error != nil {
		t.Fatalf("drop table %+v %v", res.Error, err)
	}
	if _, err := m.BuildSQL(tab, sqldb.Operation{Kind: "create_schema", Name: "x"}); err == nil {
		t.Fatal("schema operation accepted")
	}
}
