package oracle

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/sijms/go-ora/v2/network"

	"privsock/internal/i18n"
)

// Only the errors that mean the session is gone drop a console: an error of
// the server, a timeout or a request the driver refuses keep it (and its
// manual transaction).
func TestIsConnError(t *testing.T) {
	for _, err := range []error{
		driver.ErrBadConn, io.EOF, sql.ErrConnDone,
		&network.OracleError{ErrCode: 3113, ErrMsg: "ORA-03113: end-of-file on communication channel"},
		fmt.Errorf("x: %w", &network.OracleError{ErrCode: 28, ErrMsg: "ORA-00028: your session has been killed"}),
		&proxyRefusedError{msg: "refused", err: io.EOF},
	} {
		if !isConnError(err) {
			t.Errorf("%v: not a connection error", err)
		}
	}
	for _, err := range []error{
		&network.OracleError{ErrCode: 942, ErrMsg: "ORA-00942: table or view does not exist"},
		context.Canceled, context.DeadlineExceeded, errors.New("sql: expected 1 arguments, got 0"),
	} {
		if isConnError(err) {
			t.Errorf("%v: taken for a connection error", err)
		}
	}
	// A lost session is not a statement error.
	if q := toQueryError(&network.OracleError{ErrCode: 3113, ErrMsg: "x"}, ""); q != nil {
		t.Errorf("ORA-03113 as a statement error: %+v", q)
	}
	if q := toQueryError(&network.OracleError{ErrCode: 942, ErrMsg: "x"}, ""); q == nil || q.Code != "ORA-00942" {
		t.Errorf("server error: %+v", q)
	}
}

// Dictionary errors are classified, not all reported as a lost connection.
func TestMetaError(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{&network.OracleError{ErrCode: 942, ErrMsg: "ORA-00942: nope"}, i18n.Tf("oracle.server_error", "ORA-00942: nope")},
		{io.ErrUnexpectedEOF, i18n.Tf("oracle.connection_lost", io.ErrUnexpectedEOF)},
		{context.DeadlineExceeded, i18n.T("db.statement_timeout")},
		{&proxyRefusedError{msg: "Failed to connect to target", err: io.EOF}, i18n.Tf("oracle.connection_refused", "Failed to connect to target")},
		{errors.New("driver says no"), i18n.Tf("oracle.request_failed", errors.New("driver says no"))},
	} {
		if got := metaError(c.err).Error(); got != c.want {
			t.Errorf("metaError(%v) = %q, want %q", c.err, got, c.want)
		}
	}
	if !invalidIdentifier(&network.OracleError{ErrCode: 904}) || invalidIdentifier(&network.OracleError{ErrCode: 942}) || invalidIdentifier(io.EOF) {
		t.Error("invalidIdentifier")
	}
}

// JSON numbers and booleans of the interface are values, not NULL.
func TestNonStringValues(t *testing.T) {
	if literal(float64(3)) != "'3'" || literal(true) != "'1'" || literal(nil) != "NULL" {
		t.Fatal(literal(float64(3)), literal(true))
	}
	if arg(1.25) != "1.25" || arg(false) != "0" || arg(nil) != nil {
		t.Fatal(arg(1.25), arg(false))
	}
}

// Two concurrent Open of the same tab: the tab stored first is closed.
func TestStoreClosesReplacedTab(t *testing.T) {
	m := NewManager()
	a := &tab{consoles: map[string]*console{}}
	b := &tab{consoles: map[string]*console{}}
	m.store("t", a)
	m.store("t", b)
	if !a.closed || b.closed {
		t.Fatalf("closed: first %v, second %v", a.closed, b.closed)
	}
}

// fakeDriver stands for go-ora in the console tests: statements and COMMIT
// answer what the test says.
type fakeDriver struct {
	exec      func(query string) error
	commitErr error
}

func (d *fakeDriver) Connect(context.Context) (driver.Conn, error) { return &fakeConn{d}, nil }
func (d *fakeDriver) Driver() driver.Driver                        { return nil }

type fakeConn struct{ d *fakeDriver }

func (c *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("no prepare") }
func (c *fakeConn) Close() error                        { return nil }
func (c *fakeConn) Begin() (driver.Tx, error)           { return fakeTx{c.d}, nil }
func (c *fakeConn) ExecContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Result, error) {
	if err := c.d.exec(q); err != nil {
		return nil, err
	}
	return driver.RowsAffected(1), nil
}

type fakeTx struct{ d *fakeDriver }

func (t fakeTx) Commit() error   { return t.d.commitErr }
func (t fakeTx) Rollback() error { return nil }

// fakeConsole is a console of tab "t" connected through d.
func fakeConsole(t *testing.T, d *fakeDriver) (*Manager, *console) {
	t.Helper()
	m := NewManager()
	m.tabs["t"] = &tab{consoles: map[string]*console{}}
	c, err := m.tabs["t"].console("c")
	if err != nil {
		t.Fatal(err)
	}
	c.db = sql.OpenDB(d)
	if c.conn, err = c.db.Conn(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.CloseAll() })
	return m, c
}

// In manual mode, an error that is neither the server's nor the network's
// keeps the session and its transaction; a lost session drops it.
func TestConsoleErrorsInManualMode(t *testing.T) {
	refused := errors.New("refused by the driver")
	d := &fakeDriver{exec: func(q string) error {
		switch q {
		case "UPDATE t SET a = 2":
			return refused
		case "UPDATE t SET a = 3":
			return &network.OracleError{ErrCode: 3113, ErrMsg: "ORA-03113: end-of-file on communication channel"}
		}
		return nil
	}}
	m, c := fakeConsole(t, d)
	ctx := context.Background()
	if err := m.SetAutoCommit("t", "c", false); err != nil {
		t.Fatal(err)
	}
	res, err := m.Query(ctx, "t", "c", "", "UPDATE t SET a = 1", 10)
	if err != nil || res.Error != nil || res.TxStatus != "transaction" {
		t.Fatalf("%+v %v", res, err)
	}
	tx := c.tx
	res, err = m.Query(ctx, "t", "c", "", "UPDATE t SET a = 2", 10)
	if err != nil || res.Error == nil || res.Error.Message != i18n.Tf("oracle.request_failed", refused) || res.TxStatus != "transaction" {
		t.Fatalf("refused statement: %+v %v", res, err)
	}
	if c.tx != tx || c.conn == nil {
		t.Fatal("transaction or connection dropped after an error of the driver")
	}
	if _, err := m.Query(ctx, "t", "c", "", "UPDATE t SET a = 3", 10); err == nil {
		t.Fatal("lost session reported as a statement error")
	}
	if c.conn != nil || c.tx != nil {
		t.Fatal("lost session kept")
	}
}

// Back to auto-commit with a COMMIT that fails: the error says so, the
// transaction is not kept (a new one starts with the next statement) and the
// console stays in manual mode.
func TestSetAutoCommitCommitFails(t *testing.T) {
	d := &fakeDriver{exec: func(string) error { return nil }, commitErr: errors.New("ORA-02091: transaction rolled back")}
	m, c := fakeConsole(t, d)
	if err := m.SetAutoCommit("t", "c", false); err != nil {
		t.Fatal(err)
	}
	if res, err := m.Query(context.Background(), "t", "c", "", "UPDATE t SET a = 1", 10); err != nil || res.Error != nil {
		t.Fatalf("%+v %v", res, err)
	}
	err := m.SetAutoCommit("t", "c", true)
	if err == nil || err.Error() != i18n.Errorf("pg.commit_failed", d.commitErr).Error() {
		t.Fatalf("err = %v", err)
	}
	if c.tx != nil || c.auto || c.inTx {
		t.Fatalf("after a failed commit: tx %v, auto %v, inTx %v", c.tx != nil, c.auto, c.inTx)
	}
	d.commitErr = nil
	if res, err := m.Query(context.Background(), "t", "c", "", "UPDATE t SET a = 1", 10); err != nil || res.Error != nil || c.tx == nil {
		t.Fatalf("next statement: %+v %v", res, err)
	}
	if err := m.SetAutoCommit("t", "c", true); err != nil || c.tx != nil || !c.auto {
		t.Fatalf("commit: %v", err)
	}
}
