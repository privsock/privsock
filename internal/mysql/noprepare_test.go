package mysql

import (
	"context"
	"database/sql"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"

	"privsock/internal/mysql/mysqltest"
	"privsock/internal/sqldb"
)

// The PAM MySQL proxy does not relay server-side prepared statements: every
// engine call that has arguments must work through a relay that refuses
// COM_STMT_PREPARE (the driver interpolates the arguments), with hostile
// names and values (question marks, quotes, backslashes, NUL, emoji).
func TestNoServerSidePrepare(t *testing.T) {
	srv, err := mysqltest.StartWithAccounts("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	relay, err := mysqltest.StartNoPrepare(srv.Addr)
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Close()

	// The relay does refuse prepared statements.
	cfg := mysql.NewConfig()
	cfg.User, cfg.Net, cfg.Addr = "root", "tcp", relay.Addr()
	conn, err := mysql.NewConnector(cfg)
	if err != nil {
		t.Fatal(err)
	}
	raw := sql.OpenDB(conn)
	defer raw.Close()
	var one int
	if err := raw.QueryRow("SELECT ?", 1).Scan(&one); err == nil || relay.Refused() != 1 {
		t.Fatalf("prepared statement through the relay: %v (refused %d)", err, relay.Refused())
	}

	host, port, _ := net.SplitHostPort(relay.Addr())
	p, _ := strconv.Atoi(port)
	m := NewManager()
	defer m.CloseAll()
	info, err := m.Open("t", sqldb.ConnParams{Host: host, Port: p, User: "root", SSLMode: "disable"})
	if err != nil || !info.Superuser {
		t.Fatalf("open %+v %v", info, err)
	}
	exec := func(db, q string) {
		t.Helper()
		res, err := m.Exec("t", db, q)
		if err != nil || res.Error != nil {
			t.Fatalf("%s: %+v %v", q, res.Error, err)
		}
	}
	exec("", "CREATE DATABASE `n?p`")
	exec("n?p", "CREATE TABLE `t?x` (`id?` INT PRIMARY KEY, `v'?` VARCHAR(40), `b` BLOB, KEY `ix?` (`v'?`)) COMMENT 'what?'")
	exec("n?p", "CREATE VIEW `w?` AS SELECT * FROM `t?x`")

	// Explorer and editor metadata (information_schema queries with arguments).
	if dbs, err := m.Databases("t"); err != nil || !slices.ContainsFunc(dbs, func(d sqldb.Database) bool { return d.Name == "n?p" }) {
		t.Fatalf("databases %+v %v", dbs, err)
	}
	if s, err := m.Schemas("t", "n?p"); err != nil || len(s) != 1 {
		t.Fatalf("schemas %+v %v", s, err)
	}
	objs, err := m.Objects("t", "n?p", "n?p")
	if err != nil || len(objs.Relations) != 2 {
		t.Fatalf("objects %+v %v", objs, err)
	}
	d, err := m.TableDetails("t", "n?p", "n?p", "t?x")
	if err != nil || !slices.Equal(d.PrimaryKey, []string{"id?"}) || len(d.Columns) != 3 || d.Comment != "what?" {
		t.Fatalf("details %+v %v", d, err)
	}
	if comp, err := m.Completion("t", "n?p"); err != nil || len(comp.Tables) == 0 {
		t.Fatalf("completion %+v %v", comp, err)
	}
	if _, err := m.Roles("t"); err != nil {
		t.Fatalf("roles: %v", err)
	}
	for _, k := range [][2]string{{"table", "t?x"}, {"view", "w?"}, {"database", "n?p"}} {
		schema := "n?p"
		if k[0] == "database" {
			schema = ""
		}
		if ddl, err := m.DDL("t", "n?p", k[0], schema, k[1]); err != nil || ddl == "" {
			t.Fatalf("DDL of %s: %q %v", k[1], ddl, err)
		}
	}

	// Data editor: values sent as arguments.
	hostile := "it's ? a \\ \"test\" \x00 🎉 ?"
	changes := []sqldb.RowChange{
		{Kind: "insert", Values: map[string]any{"id?": "1", "v'?": hostile, "b": "0x00013F"}},
		{Kind: "insert", Values: map[string]any{"id?": float64(2), "v'?": nil}},
	}
	if _, err := m.ApplyChanges("t", "n?p", "n?p", "t?x", changes, false); err != nil {
		t.Fatal(err)
	}
	changes = []sqldb.RowChange{
		{Kind: "update", Key: map[string]any{"id?": "1"}, Values: map[string]any{"v'?": hostile + "!"}},
		{Kind: "update", Key: map[string]any{"id?": "2"}, Values: map[string]any{"v'?": nil}}, // same value
		{Kind: "delete", Key: map[string]any{"id?": "2"}},
	}
	if _, err := m.ApplyChanges("t", "n?p", "n?p", "t?x", changes, false); err != nil {
		t.Fatal(err)
	}
	page, err := m.TableData("t", "n?p", "n?p", "t?x", sqldb.DataRequest{Where: "`v'?` LIKE '%?%'", Limit: 10})
	if err != nil || page.Total != 1 || len(page.Result.Rows) != 1 || cell(page.Result.Rows[0][1]) != hostile+"!" || cell(page.Result.Rows[0][2]) != "0x00013F" {
		t.Fatalf("page %+v %v", page, err)
	}

	// Administration SQL that reads the server first.
	for _, op := range []sqldb.Operation{
		{Kind: "alter_column", Schema: "n?p", Name: "t?x", Column: "v'?", Columns: []sqldb.ColumnDef{{Name: "v'?", Type: "VARCHAR(80)", Nullable: true}}},
		{Kind: "comment", Target: "column", Schema: "n?p", Name: "t?x", Column: "v'?", Comment: "why?"},
		{Kind: "create_index", Schema: "n?p", Name: "t?x", NewName: "i?2", IndexColumns: []string{"v'?", "id?"}},
		{Kind: "create_role", Role: &sqldb.RoleDef{Name: "u?", Host: "%", Password: "p?w'", Login: true}},
	} {
		q, err := m.BuildSQL("t", op)
		if err != nil {
			t.Fatalf("%s: %v", op.Kind, err)
		}
		exec("n?p", q)
	}
	if q, err := m.BuildSQL("t", sqldb.Operation{Kind: "alter_role", Name: "u?@%", Role: &sqldb.RoleDef{Name: "u?", Host: "%", Login: false}}); err != nil || !strings.Contains(q, "ACCOUNT LOCK") {
		t.Fatalf("alter_role %q %v", q, err)
	}

	// Consoles.
	res, err := m.Query(context.Background(), "t", "c", "n?p", "SELECT `v'?` FROM `t?x` WHERE `id?` = 1; SELECT '?'", 10)
	if err != nil || res.Error != nil || len(res.Sets) != 2 || cell(res.Sets[1].Rows[0][0]) != "?" {
		t.Fatalf("console %+v %v", res, err)
	}

	if n := relay.Refused(); n != 1 {
		t.Fatalf("%d prepared statements sent by the engine", n-1)
	}
}
