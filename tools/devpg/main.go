// Command devpg starts a local PostgreSQL (embedded-postgres) with sample
// data, to develop the database tabs without the PAM proxy:
//
//	go run ./tools/devpg                  # listens on 127.0.0.1:55432
//	PAM_DB_DEV="host=127.0.0.1 port=55432 user=postgres password=postgres dbname=shop" \
//	  "build/bin/PAM Desktop Manager.app/Contents/MacOS/pam-desktop-manager"
//
// The application then opens a database tab on this server directly.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"github.com/jackc/pgx/v5"
)

const fixture = `
CREATE TYPE order_status AS ENUM ('new', 'paid', 'shipped');
CREATE TABLE customers (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name text NOT NULL,
    email text UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now()
);
COMMENT ON TABLE customers IS 'Clients de la boutique';
CREATE TABLE orders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id bigint NOT NULL REFERENCES customers(id),
    status order_status NOT NULL DEFAULT 'new',
    amount numeric(10,2) CHECK (amount >= 0),
    data jsonb
);
CREATE INDEX orders_customer_idx ON orders (customer_id);
CREATE TABLE audit_log (at timestamptz DEFAULT now(), message text);
CREATE VIEW paid_orders AS SELECT * FROM orders WHERE status = 'paid';
CREATE MATERIALIZED VIEW customer_totals AS
    SELECT c.name, sum(o.amount) AS total FROM customers c JOIN orders o ON o.customer_id = c.id GROUP BY c.name;
CREATE SEQUENCE invoice_numbers START 1000;
CREATE FUNCTION order_count(c bigint) RETURNS bigint LANGUAGE sql AS $$ SELECT count(*) FROM orders WHERE customer_id = c $$;
CREATE FUNCTION log_order() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN INSERT INTO audit_log(message) VALUES ('order ' || NEW.id); RETURN NEW; END $$;
CREATE TRIGGER orders_audit AFTER INSERT ON orders FOR EACH ROW EXECUTE FUNCTION log_order();
INSERT INTO customers (name, email) SELECT 'Client ' || i, 'client' || i || '@example.com' FROM generate_series(1, 250) i;
INSERT INTO orders (customer_id, status, amount, data)
    SELECT 1 + i % 250, (ARRAY['new','paid','shipped'])[1 + i % 3]::order_status, (i % 97) * 1.5, jsonb_build_object('i', i, 'tags', jsonb_build_array('a', 'b'))
    FROM generate_series(1, 3000) i;
REFRESH MATERIALIZED VIEW customer_totals;
CREATE SCHEMA reporting;
CREATE TABLE reporting.daily (day date PRIMARY KEY, total numeric);
CREATE ROLE analyst LOGIN PASSWORD 'analyst' CONNECTION LIMIT 5;
CREATE ROLE readers;
GRANT readers TO analyst;
`

func main() {
	dir, err := os.MkdirTemp("", "devpg-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	cfg := embeddedpostgres.DefaultConfig().Port(55432).
		Username("postgres").Password("postgres").Database("postgres").
		RuntimePath(filepath.Join(dir, "runtime")).DataPath(filepath.Join(dir, "data")).
		StartTimeout(90 * time.Second)
	if home, err := os.UserHomeDir(); err == nil {
		cfg = cfg.CachePath(filepath.Join(home, ".embedded-postgres-go"))
	}
	pg := embeddedpostgres.NewDatabase(cfg)
	if err := pg.Start(); err != nil {
		log.Fatal(err)
	}
	defer pg.Stop()

	ctx := context.Background()
	admin, err := pgx.Connect(ctx, "host=127.0.0.1 port=55432 user=postgres password=postgres dbname=postgres sslmode=disable")
	if err != nil {
		log.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE shop"); err != nil {
		log.Fatal(err)
	}
	admin.Close(ctx)
	shop, err := pgx.Connect(ctx, "host=127.0.0.1 port=55432 user=postgres password=postgres dbname=shop sslmode=disable")
	if err != nil {
		log.Fatal(err)
	}
	if _, err := shop.Exec(ctx, fixture); err != nil {
		log.Fatal(err)
	}
	shop.Close(ctx)
	fmt.Println("PostgreSQL prêt sur 127.0.0.1:55432 (bases postgres et shop, utilisateur postgres / postgres). Ctrl+C pour arrêter.")

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
}
