package mysql

import (
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"privsock/internal/mysql/mysqltest"
	"privsock/internal/sqldb"
)

// The integration tests run against go-mysql-server, a MySQL-compatible
// server in Go (no binary to download, no Docker), started once with the
// sample "shop" database of mysqltest. Tests that change data use a database
// of their own (openFresh): "shop" stays as seeded.

var (
	srvOnce sync.Once
	srv     *mysqltest.Server
	srvErr  error
)

func startServer(t *testing.T) sqldb.ConnParams {
	t.Helper()
	srvOnce.Do(func() { srv, srvErr = mysqltest.StartServer("127.0.0.1:0") })
	if srvErr != nil {
		t.Fatalf("MySQL test server: %v", srvErr)
	}
	host, port, _ := net.SplitHostPort(srv.Addr)
	p, _ := strconv.Atoi(port)
	return sqldb.ConnParams{Host: host, Port: p, User: "root", Database: "shop", SSLMode: "disable"}
}

func TestMain(m *testing.M) {
	connectTimeout = 10 * time.Second
	code := m.Run()
	if srv != nil {
		_ = srv.Stop()
	}
	os.Exit(code)
}

// openTab connects a tab of a new manager to the test server ("shop", not to
// be modified).
func openTab(t *testing.T) (*Manager, string) {
	t.Helper()
	p := startServer(t)
	m := NewManager()
	id := t.Name()
	if _, err := m.Open(id, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(id) })
	return m, id
}

// openFresh connects a tab to a new database seeded as "shop", for a test
// that changes data; it returns the manager, the tab and the database.
func openFresh(t *testing.T) (*Manager, string, string) {
	t.Helper()
	p := startServer(t)
	db := "t_" + strings.ToLower(strings.NewReplacer("/", "_", " ", "_", "#", "_").Replace(t.Name()))
	if err := srv.CreateDatabase(db); err != nil {
		t.Fatal(err)
	}
	p.Database = db
	m := NewManager()
	id := t.Name()
	if _, err := m.Open(id, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		m.Close(id)
		if c, err := mysqltest.Open(srv.Addr, ""); err == nil {
			_, _ = c.Exec("DROP DATABASE IF EXISTS `" + db + "`")
			_ = c.Close()
		}
	})
	return m, id, db
}
