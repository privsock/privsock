package pg

import (
	"privsock/internal/sqldb"
	"strings"
	"testing"
)

func TestBuildSQLStatic(t *testing.T) {
	cols := []sqldb.ColumnDef{
		{Name: "id", Type: "bigint", PrimaryKey: true},
		{Name: "Code", Type: "varchar(10)", Unique: true, Comment: "code"},
		{Name: "qty", Type: "int", Nullable: false, Default: "0"},
		{Name: "note", Type: "text", Nullable: true},
	}
	role := &sqldb.RoleDef{Name: "app", Login: true, Inherit: true, CreateDB: true, ConnLimit: -1, Password: "s'cret",
		ValidUntil: "2030-01-01T00:00:00Z", MemberOf: []string{"readers"}, Comment: "Application"}
	cases := []struct {
		op   sqldb.Operation
		want string
	}{
		{sqldb.Operation{Kind: "create_database", Name: "Sales", Owner: "bob", Template: "template0", Encoding: "UTF8", Comment: "Ventes"},
			"CREATE DATABASE \"Sales\"\n    WITH OWNER = bob\n    TEMPLATE = template0\n    ENCODING = 'UTF8';\nCOMMENT ON DATABASE \"Sales\" IS 'Ventes';\n"},
		{sqldb.Operation{Kind: "create_database", Name: "sales"}, "CREATE DATABASE sales;\n"},
		{sqldb.Operation{Kind: "drop_database", Name: "sales", Force: true}, "DROP DATABASE sales WITH (FORCE);\n"},
		{sqldb.Operation{Kind: "drop_database", Name: "sales"}, "DROP DATABASE sales;\n"},
		{sqldb.Operation{Kind: "rename_database", Name: "sales", NewName: "sales2"}, "ALTER DATABASE sales RENAME TO sales2;\n"},
		{sqldb.Operation{Kind: "alter_database_owner", Name: "sales", Owner: "Bob"}, "ALTER DATABASE sales OWNER TO \"Bob\";\n"},
		{sqldb.Operation{Kind: "create_schema", Name: "app", Owner: "bob", Comment: "x"}, "CREATE SCHEMA app AUTHORIZATION bob;\nCOMMENT ON SCHEMA app IS 'x';\n"},
		{sqldb.Operation{Kind: "drop_schema", Name: "app", Cascade: true}, "DROP SCHEMA app CASCADE;\n"},
		{sqldb.Operation{Kind: "rename_schema", Name: "app", NewName: "app2"}, "ALTER SCHEMA app RENAME TO app2;\n"},
		{sqldb.Operation{Kind: "create_table", Schema: "app", Name: "item", Columns: cols, Comment: "Articles"},
			"CREATE TABLE app.item (\n    id bigint NOT NULL,\n    \"Code\" varchar(10) NOT NULL UNIQUE,\n    qty int DEFAULT 0 NOT NULL,\n    note text,\n    PRIMARY KEY (id)\n);\n" +
				"COMMENT ON TABLE app.item IS 'Articles';\nCOMMENT ON COLUMN app.item.\"Code\" IS 'code';\n"},
		{sqldb.Operation{Kind: "drop_table", Schema: "app", Name: "item"}, "DROP TABLE app.item;\n"},
		{sqldb.Operation{Kind: "drop_table", Schema: "app", Name: "ft", Target: "foreign"}, "DROP FOREIGN TABLE app.ft;\n"},
		{sqldb.Operation{Kind: "rename_table", Schema: "app", Name: "item", NewName: "items"}, "ALTER TABLE app.item RENAME TO items;\n"},
		{sqldb.Operation{Kind: "truncate_table", Schema: "app", Name: "item", Cascade: true}, "TRUNCATE TABLE app.item CASCADE;\n"},
		{sqldb.Operation{Kind: "add_column", Schema: "app", Name: "item", Columns: []sqldb.ColumnDef{{Name: "price", Type: "numeric(10,2)", Default: "0", Comment: "Prix"}}},
			"ALTER TABLE app.item ADD COLUMN price numeric(10,2) DEFAULT 0 NOT NULL;\nCOMMENT ON COLUMN app.item.price IS 'Prix';\n"},
		{sqldb.Operation{Kind: "drop_column", Schema: "app", Name: "item", Column: "price"}, "ALTER TABLE app.item DROP COLUMN price;\n"},
		{sqldb.Operation{Kind: "rename_column", Schema: "app", Name: "item", Column: "price", NewName: "Price"}, "ALTER TABLE app.item RENAME COLUMN price TO \"Price\";\n"},
		{sqldb.Operation{Kind: "create_index", Schema: "app", Name: "item", NewName: "item_code_idx", Unique: true, IndexColumns: []string{"Code", "lower(note)"}},
			"CREATE UNIQUE INDEX item_code_idx ON app.item (\"Code\", lower(note));\n"},
		{sqldb.Operation{Kind: "create_index", Schema: "app", Name: "item", Method: "gin", IndexColumns: []string{"tags"}},
			"CREATE INDEX ON app.item USING gin (tags);\n"},
		{sqldb.Operation{Kind: "drop_index", Schema: "app", Name: "item_code_idx"}, "DROP INDEX app.item_code_idx;\n"},
		{sqldb.Operation{Kind: "drop_view", Schema: "app", Name: "v", Cascade: true}, "DROP VIEW app.v CASCADE;\n"},
		{sqldb.Operation{Kind: "drop_matview", Schema: "app", Name: "mv"}, "DROP MATERIALIZED VIEW app.mv;\n"},
		{sqldb.Operation{Kind: "refresh_matview", Schema: "app", Name: "mv"}, "REFRESH MATERIALIZED VIEW app.mv;\n"},
		{sqldb.Operation{Kind: "drop_sequence", Schema: "app", Name: "s"}, "DROP SEQUENCE app.s;\n"},
		{sqldb.Operation{Kind: "drop_function", Schema: "app", Name: "Add(a integer, b integer)"}, "DROP FUNCTION app.\"Add\"(a integer, b integer);\n"},
		{sqldb.Operation{Kind: "drop_function", Schema: "app", Name: "p()", Target: "procedure"}, "DROP PROCEDURE app.p();\n"},
		{sqldb.Operation{Kind: "create_role", Role: role},
			"CREATE ROLE app WITH\n    LOGIN\n    CREATEDB\n    VALID UNTIL '2030-01-01T00:00:00Z'\n    PASSWORD 's''cret';\nGRANT readers TO app;\nCOMMENT ON ROLE app IS 'Application';\n"},
		{sqldb.Operation{Kind: "create_role", Role: &sqldb.RoleDef{Name: "grp", ConnLimit: 3}}, "CREATE ROLE grp WITH\n    NOLOGIN\n    NOINHERIT\n    CONNECTION LIMIT 3;\n"},
		{sqldb.Operation{Kind: "drop_role", Name: "app"}, "DROP ROLE app;\n"},
		{sqldb.Operation{Kind: "rename_role", Name: "app", NewName: "app2"}, "ALTER ROLE app RENAME TO app2;\n"},
		{sqldb.Operation{Kind: "grant_role", Name: "app", Target: "readers"}, "GRANT readers TO app;\n"},
		{sqldb.Operation{Kind: "revoke_role", Name: "app", Target: "readers"}, "REVOKE readers FROM app;\n"},
		{sqldb.Operation{Kind: "comment", Target: "table", Schema: "app", Name: "item", Comment: "l'article"}, "COMMENT ON TABLE app.item IS 'l''article';\n"},
		{sqldb.Operation{Kind: "comment", Target: "column", Schema: "app", Name: "item", Column: "qty"}, "COMMENT ON COLUMN app.item.qty IS NULL;\n"},
		{sqldb.Operation{Kind: "comment", Target: "matview", Schema: "app", Name: "mv", Comment: "x"}, "COMMENT ON MATERIALIZED VIEW app.mv IS 'x';\n"},
		{sqldb.Operation{Kind: "comment", Target: "database", Name: "sales", Comment: "x"}, "COMMENT ON DATABASE sales IS 'x';\n"},
		{sqldb.Operation{Kind: "comment", Target: "function", Schema: "app", Name: "f(integer)", Comment: "x"}, "COMMENT ON FUNCTION app.f(integer) IS 'x';\n"},
		{sqldb.Operation{Kind: "comment", Target: "role", Name: "app", Comment: "x"}, "COMMENT ON ROLE app IS 'x';\n"},
	}
	for _, c := range cases {
		got, err := buildSQL(c.op)
		if err != nil {
			t.Errorf("%s: %v", c.op.Kind, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s:\ngot  %q\nwant %q", c.op.Kind, got, c.want)
		}
	}
}

func TestBuildSQLValidation(t *testing.T) {
	for _, op := range []sqldb.Operation{
		{Kind: "create_database"},
		{Kind: "rename_schema", Name: "a"},
		{Kind: "create_table", Schema: "s", Name: "t"},
		{Kind: "create_table", Schema: "s", Name: "t", Columns: []sqldb.ColumnDef{{Name: "a"}}},
		{Kind: "create_index", Schema: "s", NewName: "i", IndexColumns: []string{"a"}},
		{Kind: "create_index", Schema: "s", Name: "t"},
		{Kind: "create_role"},
		{Kind: "grant_role", Name: "a"},
		{Kind: "comment", Target: "galaxy", Name: "x"},
		{Kind: "unknown"},
	} {
		if sql, err := buildSQL(op); err == nil {
			t.Errorf("%+v accepted: %s", op, sql)
		} else if strings.TrimSpace(err.Error()) == "" {
			t.Errorf("%+v: empty error", op)
		}
	}
}
