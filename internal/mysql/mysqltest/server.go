// Package mysqltest starts a MySQL-compatible server in the process
// (go-mysql-server, in memory) with sample data, for the tests and the
// development mode (tools/devmysql). It is not part of the application.
package mysqltest

import (
	"database/sql"
	"fmt"
	"net"

	sqle "github.com/dolthub/go-mysql-server"
	"github.com/dolthub/go-mysql-server/memory"
	"github.com/dolthub/go-mysql-server/server"
	gsql "github.com/dolthub/go-mysql-server/sql"
	"github.com/dolthub/go-mysql-server/sql/mysql_db"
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

// Server is a running test server.
type Server struct {
	Addr string // host:port it listens on
	srv  *server.Server
}

// StartServer runs a server on addr ("127.0.0.1:0" for a free port: the
// listener is opened once and handed to the server, so the port cannot be
// taken meanwhile) with a "shop" database filled by Seed; user root without
// password.
func StartServer(addr string) (*Server, error) { return startServer(addr, false) }

// StartWithAccounts is StartServer with the privilege system enabled (the
// "mysql" database: accounts, CREATE USER, GRANT…); root@'%' without password
// is a superuser.
func StartWithAccounts(addr string) (*Server, error) { return startServer(addr, true) }

func startServer(addr string, accounts bool) (*Server, error) {
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	pro := memory.NewDBProvider(memory.NewDatabase("shop"))
	engine := sqle.NewDefault(pro)
	if accounts {
		mdb := engine.Analyzer.Catalog.MySQLDb
		mdb.SetPersister(&mysql_db.NoopPersister{}) // in memory only
		ed := mdb.Editor()
		mdb.AddSuperUser(ed, "root", "%", "")
		ed.Close()
	}
	s, err := server.NewServer(server.Config{Protocol: "tcp", Address: ln.Addr().String(), Listener: ln}, engine, gsql.NewContext, memory.NewSessionBuilder(pro), nil)
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	go func() { _ = s.Start() }()
	srv := &Server{Addr: ln.Addr().String(), srv: s}
	if err := srv.seed("shop"); err != nil {
		_ = srv.Stop()
		return nil, err
	}
	return srv, nil
}

// Start runs a server as StartServer does and returns its address; the server
// runs until the process ends (development mode, tests that never stop it).
func Start(addr string) (string, error) {
	s, err := StartServer(addr)
	if err != nil {
		return "", err
	}
	return s.Addr, nil
}

// Stop closes the server and its connections.
func (s *Server) Stop() error { return s.srv.Close() }

// CreateDatabase creates a database filled by Seed, for a test that changes
// its data (the tests do not share what they modify).
func (s *Server) CreateDatabase(name string) error {
	db, err := Open(s.Addr, "")
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.Exec("CREATE DATABASE `" + name + "`"); err != nil {
		return err
	}
	return s.seed(name)
}

func (s *Server) seed(name string) error {
	db, err := Open(s.Addr, name)
	if err != nil {
		return err
	}
	defer db.Close()
	for _, q := range Seed {
		if _, err := db.Exec(q); err != nil {
			return fmt.Errorf("%s: %w", q, err)
		}
	}
	return nil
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
