package pg

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"privsock/internal/sqldb"
	"testing"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
)

// The integration tests run against a PostgreSQL started by
// embedded-postgres (binaries downloaded at the first run, cached in
// ~/.embedded-postgres-go). They are skipped when it cannot start.

var (
	testParams  sqldb.ConnParams
	testSkipped string // reason when the server is unavailable
)

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	if os.Getenv("PG_TESTS_SKIP") != "" {
		testSkipped = "PG_TESTS_SKIP set"
		return m.Run()
	}
	dir, err := os.MkdirTemp("", "pg-test-")
	if err != nil {
		testSkipped = err.Error()
		return m.Run()
	}
	defer os.RemoveAll(dir)
	port, err := freePort()
	if err != nil {
		testSkipped = err.Error()
		return m.Run()
	}
	cfg := embeddedpostgres.DefaultConfig().
		// UTF-8 whatever the locale of the machine (C in CI containers).
		Encoding("UTF8").
		Port(uint32(port)).
		Username("postgres").Password("secret").Database("postgres").
		RuntimePath(filepath.Join(dir, "runtime")).
		DataPath(filepath.Join(dir, "data")).
		StartTimeout(60 * time.Second).
		Logger(nil)
	if home, err := os.UserHomeDir(); err == nil {
		cfg = cfg.CachePath(filepath.Join(home, ".embedded-postgres-go"))
	}
	db := embeddedpostgres.NewDatabase(cfg)
	if err := db.Start(); err != nil {
		testSkipped = fmt.Sprintf("embedded PostgreSQL unavailable: %v", err)
		return m.Run()
	}
	defer db.Stop()
	testParams = sqldb.ConnParams{Host: "127.0.0.1", Port: port, User: "postgres", Password: "secret", Database: "postgres", SSLMode: "disable"}
	if err := createFixture(); err != nil {
		fmt.Fprintln(os.Stderr, "fixture:", err)
		return 1
	}
	return m.Run()
}

// requirePG skips a test without server.
func requirePG(t *testing.T) {
	t.Helper()
	if testSkipped != "" {
		// The CI sets PG_TESTS_REQUIRED: a server that cannot start (run as
		// root, no download…) must fail there, not silently skip.
		if os.Getenv("PG_TESTS_REQUIRED") != "" {
			t.Fatal(testSkipped)
		}
		t.Skip(testSkipped)
	}
}

// openTab opens a tab on the test server.
func openTab(t *testing.T) (*Manager, string) {
	t.Helper()
	requirePG(t)
	m := NewManager()
	if _, err := m.Open("t", testParams); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.CloseAll)
	return m, "t"
}

const fixtureSQL = `
CREATE SCHEMA shop;
COMMENT ON SCHEMA shop IS 'Boutique';
CREATE TYPE shop.status AS ENUM ('new', 'paid');
CREATE TYPE shop.addr AS (street text, city text);
CREATE DOMAIN shop.pos AS int CHECK (VALUE > 0);
CREATE TABLE shop.customer (
    id serial PRIMARY KEY,
    email text NOT NULL UNIQUE,
    name varchar(64),
    created timestamptz DEFAULT now()
);
COMMENT ON TABLE shop.customer IS 'Clients';
COMMENT ON COLUMN shop.customer.email IS 'Adresse';
CREATE TABLE shop.orders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id int NOT NULL REFERENCES shop.customer (id),
    amount numeric(10,2) CHECK (amount >= 0),
    status shop.status DEFAULT 'new',
    total numeric GENERATED ALWAYS AS (amount * 2) STORED
);
CREATE INDEX orders_customer_idx ON shop.orders (customer_id);
CREATE INDEX customer_lower_idx ON shop.customer (lower(name));
CREATE FUNCTION shop.touch() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RETURN NEW; -- a ; inside
END
$$;
CREATE TRIGGER orders_touch BEFORE UPDATE ON shop.orders FOR EACH ROW EXECUTE FUNCTION shop.touch();
CREATE VIEW shop.v_orders AS SELECT o.id, c.email FROM shop.orders o JOIN shop.customer c ON c.id = o.customer_id;
CREATE MATERIALIZED VIEW shop.mv_count AS SELECT count(*) AS n FROM shop.orders;
CREATE SEQUENCE shop.seq START 10 INCREMENT 5;
CREATE FUNCTION shop.add(a integer, b integer) RETURNS integer LANGUAGE sql IMMUTABLE AS $f$ SELECT a + b $f$;
COMMENT ON FUNCTION shop.add(integer, integer) IS 'Somme';
CREATE PROCEDURE shop.noop() LANGUAGE sql AS $$ SELECT 1 $$;
CREATE TABLE shop.nokey (a int, b text);
INSERT INTO shop.customer (email, name) VALUES ('a@x', 'A'), ('b@x', 'B'), ('c@x', NULL);
INSERT INTO shop.orders (customer_id, amount) VALUES (1, 10), (1, 20), (2, 5);
INSERT INTO shop.nokey VALUES (1, 'x'), (2, 'y'), (2, 'y');
REFRESH MATERIALIZED VIEW shop.mv_count;
ANALYZE;
`

func createFixture() error {
	m := NewManager()
	defer m.CloseAll()
	if _, err := m.Open("fixture", testParams); err != nil {
		return err
	}
	res, err := m.Exec("fixture", "", fixtureSQL)
	if err != nil {
		return err
	}
	if res.Error != nil {
		return fmt.Errorf("%s (position %d)", res.Error.Message, res.Error.Position)
	}
	return nil
}
