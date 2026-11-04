package mysql

import (
	"net"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"privsock/internal/mysql/mysqltest"
)

// The integration tests run against go-mysql-server, a MySQL-compatible
// server in Go (no binary to download, no Docker), started once with the
// sample "shop" database of mysqltest.

var (
	srvOnce sync.Once
	srvAddr string
	srvErr  error
)

func startServer(t *testing.T) ConnParams {
	t.Helper()
	srvOnce.Do(func() { srvAddr, srvErr = mysqltest.Start("127.0.0.1:0") })
	if srvErr != nil {
		t.Fatalf("MySQL test server: %v", srvErr)
	}
	host, port, _ := net.SplitHostPort(srvAddr)
	p, _ := strconv.Atoi(port)
	return ConnParams{Host: host, Port: p, User: "root", Database: "shop", SSLMode: "disable"}
}

func TestMain(m *testing.M) {
	connectTimeout = 10 * time.Second
	os.Exit(m.Run())
}

// openTab connects a tab of a new manager to the test server.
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
