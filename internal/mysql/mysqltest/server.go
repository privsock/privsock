// Package mysqltest starts a MySQL-compatible server in the process
// (go-mysql-server, in memory) with sample data, for the tests and the
// development mode (tools/devmysql). It is not part of the application.
package mysqltest

import (
	"database/sql"
	"fmt"
	"net"
	"time"

	sqle "github.com/dolthub/go-mysql-server"
	"github.com/dolthub/go-mysql-server/memory"
	"github.com/dolthub/go-mysql-server/server"
	gsql "github.com/dolthub/go-mysql-server/sql"
	"github.com/go-sql-driver/mysql"
)

// Seed creates the sample "shop" tables.
var Seed = []string{
	"CREATE TABLE customers (id INT PRIMARY KEY AUTO_INCREMENT, name VARCHAR(64) NOT NULL COMMENT 'full name', city VARCHAR(32) DEFAULT 'Paris', vip TINYINT(1) NOT NULL DEFAULT 0) COMMENT='the customers'",
	"CREATE TABLE orders (id INT PRIMARY KEY, customer_id INT NOT NULL, amount DECIMAL(10,2), note TEXT, KEY idx_customer (customer_id))",
	"CREATE TABLE logbook (at VARCHAR(20), line TEXT)", // no key: read-only in the data editor
	"INSERT INTO customers (name, city, vip) VALUES ('Alice', 'Lyon', 1), ('Bob', NULL, 0), ('Chloé', 'Paris', 0)",
	"INSERT INTO orders VALUES (1, 1, 10.50, 'first'), (2, 1, 99.99, NULL), (3, 2, 5.00, 'o''clock')",
	"INSERT INTO logbook VALUES ('08:00', 'start')",
	"CREATE VIEW big_orders AS SELECT * FROM orders WHERE amount > 50",
}

// Start runs a server on addr ("127.0.0.1:0" for a free port) with a "shop"
// database filled by Seed; user root without password. It returns the
// address it listens on.
func Start(addr string) (string, error) {
	if addr == "" || addr[len(addr)-2:] == ":0" {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return "", err
		}
		addr = l.Addr().String()
		l.Close()
	}
	pro := memory.NewDBProvider(memory.NewDatabase("shop"))
	engine := sqle.NewDefault(pro)
	s, err := server.NewServer(server.Config{Protocol: "tcp", Address: addr}, engine, gsql.NewContext, memory.NewSessionBuilder(pro), nil)
	if err != nil {
		return "", err
	}
	go func() { _ = s.Start() }()
	for i := 0; i < 250; i++ {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	db, err := Open(addr, "shop")
	if err != nil {
		return "", err
	}
	defer db.Close()
	for _, q := range Seed {
		if _, err := db.Exec(q); err != nil {
			return "", fmt.Errorf("%s: %w", q, err)
		}
	}
	return addr, nil
}

// Open connects to the server as root.
func Open(addr, db string) (*sql.DB, error) {
	cfg := mysql.NewConfig()
	cfg.User, cfg.Net, cfg.Addr, cfg.DBName = "root", "tcp", addr, db
	conn, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(conn), nil
}
