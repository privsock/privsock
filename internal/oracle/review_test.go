package oracle

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/sijms/go-ora/v2/network"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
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

// fakeDriver stands for go-ora in the console and data editor tests:
// statements, queries and COMMIT answer what the test says; every call is
// recorded with its arguments (fake_test.go).
type fakeDriver struct {
	exec      func(query string) error
	commitErr error

	// query answers the queries (nil: no rows); affected is the row count
	// of the statements (1 when nil); output is the DBMS_OUTPUT buffer.
	query    func(query string, args []any) ([]string, [][]driver.Value, error)
	affected func(query string) int64

	mu       sync.Mutex
	output   []string
	calls    []fakeCall
	begins   int
	commits  int
	rollback int
}

// fakeCall is a statement or query received by the driver.
type fakeCall struct {
	query string
	args  []any
}

func (d *fakeDriver) Connect(context.Context) (driver.Conn, error) { return &fakeConn{d}, nil }
func (d *fakeDriver) Driver() driver.Driver                        { return nil }

func (d *fakeDriver) record(q string, nv []driver.NamedValue) []any {
	args := make([]any, len(nv))
	for i, v := range nv {
		args[i] = v.Value
	}
	d.mu.Lock()
	d.calls = append(d.calls, fakeCall{q, args})
	d.mu.Unlock()
	return args
}

type fakeConn struct{ d *fakeDriver }

func (c *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("no prepare") }
func (c *fakeConn) Close() error                        { return nil }
func (c *fakeConn) Begin() (driver.Tx, error) {
	c.d.mu.Lock()
	c.d.begins++
	c.d.mu.Unlock()
	return fakeTx{c.d}, nil
}

// CheckNamedValue takes every argument as it is (sql.Out included).
func (c *fakeConn) CheckNamedValue(*driver.NamedValue) error { return nil }

func (c *fakeConn) ExecContext(_ context.Context, q string, nv []driver.NamedValue) (driver.Result, error) {
	args := c.d.record(q, nv)
	if strings.Contains(q, "DBMS_OUTPUT.GET_LINE") {
		c.d.mu.Lock()
		defer c.d.mu.Unlock()
		line, status := args[0].(sql.Out).Dest.(*sql.NullString), args[1].(sql.Out).Dest.(*int64)
		if len(c.d.output) == 0 {
			*status = 1
			return driver.RowsAffected(0), nil
		}
		*line, *status = sql.NullString{String: c.d.output[0], Valid: true}, 0
		c.d.output = c.d.output[1:]
		return driver.RowsAffected(0), nil
	}
	if c.d.exec != nil {
		if err := c.d.exec(q); err != nil {
			return nil, err
		}
	}
	if c.d.affected != nil {
		return driver.RowsAffected(c.d.affected(q)), nil
	}
	return driver.RowsAffected(1), nil
}

func (c *fakeConn) QueryContext(_ context.Context, q string, nv []driver.NamedValue) (driver.Rows, error) {
	args := c.d.record(q, nv)
	if c.d.query == nil {
		return &fakeRows{}, nil
	}
	cols, rows, err := c.d.query(q, args)
	if err != nil {
		return nil, err
	}
	return &fakeRows{cols: cols, rows: rows}, nil
}

type fakeRows struct {
	cols []string
	rows [][]driver.Value
}

func (r *fakeRows) Columns() []string { return r.cols }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if len(r.rows) == 0 {
		return io.EOF
	}
	copy(dest, r.rows[0])
	r.rows = r.rows[1:]
	return nil
}

type fakeTx struct{ d *fakeDriver }

func (t fakeTx) Commit() error {
	t.d.mu.Lock()
	t.d.commits++
	t.d.mu.Unlock()
	return t.d.commitErr
}
func (t fakeTx) Rollback() error {
	t.d.mu.Lock()
	t.d.rollback++
	t.d.mu.Unlock()
	return nil
}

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

// A system privilege goes into the GRANT as is: anything but a privilege
// name is refused.
func TestPrivilegeNamesChecked(t *testing.T) {
	op := sqldb.Operation{Kind: "create_role", Role: &sqldb.RoleDef{Name: "APP", IsRole: true, Privileges: []string{"create any table", "ON COMMIT REFRESH"}}}
	if q, err := buildSQL(op); err != nil || !strings.Contains(q, "GRANT CREATE ANY TABLE, ON COMMIT REFRESH TO APP;") {
		t.Fatalf("%q %v", q, err)
	}
	for _, p := range []string{"DBA TO SCOTT WITH ADMIN OPTION", "CREATE SESSION; DROP USER SYS", `"X"`} {
		op.Role.Privileges = []string{p}
		if q, err := buildSQL(op); err == nil {
			t.Errorf("%q accepted: %s", p, q)
		}
	}
	if q, err := alterRoleSQL(context.Background(), nil, sqldb.Operation{Kind: "alter_role", Name: "APP",
		Role: &sqldb.RoleDef{Name: "APP", Privileges: []string{"SELECT ANY TABLE, DBA"}}}); err == nil {
		t.Errorf("alter_role accepted: %s", q)
	}
}

// dictConn answers the dictionary queries of tableDetails / rolesOf: the
// object type query finds a table, a query containing one of fail gets
// err, the others return no row.
type dictConn struct {
	fail []string
	err  error
}

func (c *dictConn) Connect(context.Context) (driver.Conn, error) { return c, nil }
func (c *dictConn) Driver() driver.Driver                        { return nil }
func (c *dictConn) Prepare(string) (driver.Stmt, error)          { return nil, errors.New("no prepare") }
func (c *dictConn) Close() error                                 { return nil }
func (c *dictConn) Begin() (driver.Tx, error)                    { return nil, errors.New("no tx") }
func (c *dictConn) QueryContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Rows, error) {
	for _, f := range c.fail {
		if strings.Contains(q, f) {
			return nil, c.err
		}
	}
	if strings.Contains(q, "SELECT object_type FROM all_objects") {
		return &dictRows{cols: []string{"OBJECT_TYPE"}, rows: [][]driver.Value{{"TABLE"}}}, nil
	}
	return &dictRows{}, nil
}

type dictRows struct {
	cols []string
	rows [][]driver.Value
}

func (r *dictRows) Columns() []string { return r.cols }
func (r *dictRows) Close() error      { return nil }
func (r *dictRows) Next(dest []driver.Value) error {
	if len(r.rows) == 0 {
		return io.EOF
	}
	copy(dest, r.rows[0])
	r.rows = r.rows[1:]
	return nil
}

// A failing dictionary query is reported instead of leaving an incomplete
// description (no index, no foreign key target, no trigger…); only the
// views of later releases (ORA-00942 on all_tab_identity_cols) and the
// DBA_* views of an account that reads dba_users are tolerated.
func TestIntrospectionErrorsReported(t *testing.T) {
	boom := errors.New("boom")
	for _, fail := range []string{"all_tab_comments", "all_col_comments", "all_tab_identity_cols", "all_indexes", "all_triggers"} {
		db := sql.OpenDB(&dictConn{fail: []string{fail}, err: boom})
		if _, err := tableDetails(context.Background(), db, "S", "T"); err == nil {
			t.Errorf("%s: error not reported", fail)
		}
		db.Close()
	}
	db := sql.OpenDB(&dictConn{fail: []string{"all_tab_identity_cols"}, err: &network.OracleError{ErrCode: 942}})
	if d, err := tableDetails(context.Background(), db, "S", "T"); err != nil || d.Kind != "table" {
		t.Errorf("identity columns view missing: %+v, %v", d, err)
	}
	db.Close()

	db = sql.OpenDB(&dictConn{fail: []string{"dba_users", "session_roles"}, err: boom})
	if _, err := rolesOf(context.Background(), db); err == nil {
		t.Error("session_roles: error not reported")
	}
	db.Close()
	db = sql.OpenDB(&dictConn{fail: []string{"dba_role_privs"}, err: boom})
	if _, err := rolesOf(context.Background(), db); err != nil {
		t.Errorf("dba_role_privs: %v", err)
	}
	db.Close()
}
