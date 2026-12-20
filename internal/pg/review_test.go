package pg

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

func TestKeyCondition(t *testing.T) {
	keyCondition := func(keys []string, values map[string]interface{}) (string, error) {
		stmts, err := sqldb.BuildChanges(changeDialect, "t", nil, keys, []sqldb.RowChange{{Kind: "delete", Key: values}})
		if err != nil {
			return "", err
		}
		return strings.TrimSuffix(strings.TrimPrefix(stmts[0].SQL, "DELETE FROM t\nWHERE "), ";"), nil
	}
	for _, c := range []struct {
		keys   []string
		values map[string]interface{}
		want   string
	}{
		{[]string{"id"}, map[string]interface{}{"id": "1"}, "id = '1'"},
		{[]string{"a", "Select"}, map[string]interface{}{"a": nil, "Select": "it's"}, `a IS NULL AND "Select" = 'it''s'`},
		{[]string{"id"}, map[string]interface{}{"id": float64(42)}, "id = '42'"},
		{[]string{"flag"}, map[string]interface{}{"flag": true}, "flag = 'true'"},
		{[]string{"ctid"}, map[string]interface{}{"ctid": "(0,1)"}, "ctid = '(0,1)'::tid"},
	} {
		got, err := keyCondition(c.keys, c.values)
		if err != nil || got != c.want {
			t.Errorf("keyCondition(%v, %v) = %q, %v; want %q", c.keys, c.values, got, err, c.want)
		}
	}
	if _, err := keyCondition([]string{"id"}, map[string]interface{}{}); err == nil {
		t.Error("missing key value accepted")
	}
	if _, err := keyCondition([]string{"ctid"}, map[string]interface{}{"ctid": nil}); err == nil {
		t.Error("NULL ctid accepted")
	}
}

func TestDatabaseTargets(t *testing.T) {
	got := databaseTargets(codeOnly(`DROP DATABASE IF EXISTS "My ""DB""" WITH (FORCE); ALTER DATABASE Shop RENAME TO shop2; CREATE DATABASE x`))
	if !slices.Equal(got, []string{`My "DB"`, "shop"}) {
		t.Fatal(got)
	}
	// Comments and strings mentioning DROP / ALTER DATABASE are not statements.
	for _, sql := range []string{
		"COMMENT ON DATABASE shop IS 'drop database shop'",
		"-- drop database shop\nSELECT 1",
		"/* alter /* nested */ database shop */ SELECT 1",
		"SELECT $$DROP DATABASE shop$$, E'\\' alter database shop'",
	} {
		if code := codeOnly(sql); reDatabaseDDL.MatchString(code) || len(databaseTargets(code)) > 0 {
			t.Errorf("%q: taken for DROP / ALTER DATABASE", sql)
		}
	}
}

// Two concurrent Open of the same tab: the tab stored first is closed, not
// leaked with its pools.
func TestStoreClosesReplacedTab(t *testing.T) {
	m := NewManager()
	a := &tab{pools: map[string]*pgxpool.Pool{}}
	b := &tab{pools: map[string]*pgxpool.Pool{}}
	m.tabs.Put("t", a)
	m.tabs.Put("t", b)
	if !a.closed || b.closed {
		t.Fatalf("closed: first %v, second %v", a.closed, b.closed)
	}
	if got, _ := m.tabs.Get("t"); got != b {
		t.Fatal("second tab not kept")
	}
}

// Back to auto-commit from a failed transaction: PostgreSQL would answer
// COMMIT with a silent ROLLBACK; the rollback is reported instead.
func TestSetAutoCommitFailedTransaction(t *testing.T) {
	m, tab := openTab(t)
	ctx := context.Background()
	mustExec(t, m, tab, "", "CREATE TABLE public.ac_failed (a int)")
	defer mustExec(t, m, tab, "", "DROP TABLE public.ac_failed")
	if err := m.SetAutoCommit(tab, "c", false); err != nil {
		t.Fatal(err)
	}
	res, _ := m.Query(ctx, tab, "c", "", "INSERT INTO public.ac_failed VALUES (1); SELECT 1/0", 10)
	if res.TxStatus != "failed" {
		t.Fatalf("tx = %+v", res)
	}
	err := m.SetAutoCommit(tab, "c", true)
	if err == nil || err.Error() != i18n.T("pg.failed_transaction_rolled_back") {
		t.Fatalf("err = %v", err)
	}
	// Still in manual mode (the interface keeps it on error), now idle.
	res, _ = m.Query(ctx, tab, "c", "", "SELECT count(*) FROM public.ac_failed", 10)
	if res.Error != nil || res.TxStatus != "transaction" || cell(res.Sets[0].Rows[0][0]) != "0" {
		t.Fatalf("after rollback: %+v", res)
	}
	if err := m.SetAutoCommit(tab, "c", true); err != nil {
		t.Fatal(err)
	}
}

// A canceled call does not start a connection that cannot be canceled.
func TestQueryCanceledBeforeConnecting(t *testing.T) {
	m, tab := openTab(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if _, err := m.Query(ctx, tab, "new", "", "SELECT 1", 10); err == nil {
		t.Fatal("connected with a canceled context")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("connection not stopped by the context")
	}
	if res, err := m.Query(context.Background(), tab, "new", "", "SELECT 1", 10); err != nil || res.Error != nil {
		t.Fatalf("next call: %+v %v", res, err)
	}
}

// Administration SQL waiting for a lock gives up (lock_timeout) instead of
// hanging; the setting does not stay on the pooled connection.
func TestExecLockTimeout(t *testing.T) {
	m, tab := openTab(t)
	ctx := context.Background()
	old := execLockTimeout
	execLockTimeout = 500 * time.Millisecond
	defer func() { execLockTimeout = old }()
	mustExec(t, m, tab, "", "CREATE TABLE public.locked (a int)")
	defer mustExec(t, m, tab, "", "DROP TABLE IF EXISTS public.locked")
	if err := m.SetAutoCommit(tab, "holder", false); err != nil {
		t.Fatal(err)
	}
	if res, err := m.Query(ctx, tab, "holder", "", "LOCK TABLE public.locked IN ACCESS EXCLUSIVE MODE", 10); err != nil || res.Error != nil {
		t.Fatalf("lock: %+v %v", res, err)
	}
	start := time.Now()
	res, err := m.Exec(tab, "", "ALTER TABLE public.locked ADD COLUMN b int")
	if err != nil {
		t.Fatal(err)
	}
	if res.Error == nil || res.Error.Code != "55P03" || time.Since(start) > 10*time.Second {
		t.Fatalf("res = %+v after %s", res.Error, time.Since(start))
	}
	if _, err := m.Rollback(tab, "holder"); err != nil {
		t.Fatal(err)
	}
	pool, err := m.poolOf(tab, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range pool.AcquireAllIdle(ctx) {
		var v string
		if err := c.QueryRow(ctx, "SHOW lock_timeout").Scan(&v); err != nil || v != "0" {
			t.Errorf("lock_timeout left on a pooled connection: %s %v", v, err)
		}
		c.Release()
	}
}

// DROP DATABASE closes the connections of the tab to that database: pools
// and consoles (with a notice).
func TestDropDatabaseClosesConsoles(t *testing.T) {
	m, tab := openTab(t)
	ctx := context.Background()
	mustExec(t, m, tab, "", "CREATE DATABASE drop_me")
	if res, err := m.Query(ctx, tab, "c", "drop_me", "SELECT 1", 10); err != nil || res.Error != nil {
		t.Fatalf("console: %+v %v", res, err)
	}
	if _, err := m.Objects(tab, "drop_me", "public"); err != nil {
		t.Fatal(err)
	}
	if res, err := m.Query(ctx, tab, "other", "", "SELECT 1", 10); err != nil || res.Error != nil {
		t.Fatalf("other console: %+v %v", res, err)
	}
	res := mustExec(t, m, tab, "", "DROP DATABASE drop_me")
	if len(res.Notices) == 0 || !strings.Contains(res.Notices[0], "drop_me") {
		t.Fatalf("notices %v", res.Notices)
	}
	// The console of another database kept its connection.
	if res, err := m.Query(ctx, tab, "other", "", "SELECT 2", 10); err != nil || res.Error != nil {
		t.Fatalf("other console after drop: %+v %v", res, err)
	}
}

// A comment or a string mentioning DROP DATABASE does not disconnect the
// consoles bound to that database.
func TestCommentOnDatabaseKeepsConsoles(t *testing.T) {
	m, tab := openTab(t)
	ctx := context.Background()
	mustExec(t, m, tab, "", "CREATE DATABASE keep_me")
	defer mustExec(t, m, tab, "", "DROP DATABASE keep_me")
	pid := func() string {
		res, err := m.Query(ctx, tab, "c", "keep_me", "SELECT pg_backend_pid()", 10)
		if err != nil || res.Error != nil {
			t.Fatalf("console: %+v %v", res, err)
		}
		return cell(res.Sets[0].Rows[0][0])
	}
	before := pid()
	res := mustExec(t, m, tab, "", "COMMENT ON DATABASE keep_me IS 'drop database keep_me' -- alter database keep_me")
	if len(res.Notices) != 0 {
		t.Fatalf("notices %v", res.Notices)
	}
	if after := pid(); after != before {
		t.Fatalf("console reconnected: backend %s, then %s", before, after)
	}
}

// Administration SQL does not leave its session state (role, search_path)
// on the pooled connections of the explorer and data editors.
func TestExecResetsSession(t *testing.T) {
	m, tab := openTab(t)
	ctx := context.Background()
	mustExec(t, m, tab, "", "CREATE ROLE exec_reset_role")
	defer mustExec(t, m, tab, "", "DROP ROLE exec_reset_role")
	pool, err := m.poolOf(tab, "")
	if err != nil {
		t.Fatal(err)
	}
	var defaultPath string
	if err := pool.QueryRow(ctx, "SHOW search_path").Scan(&defaultPath); err != nil {
		t.Fatal(err)
	}
	mustExec(t, m, tab, "", "SET search_path TO shop; SET ROLE exec_reset_role; CREATE TEMP TABLE exec_tmp (a int); BEGIN")
	conns := pool.AcquireAllIdle(ctx)
	if len(conns) == 0 {
		t.Fatal("no idle connection")
	}
	for _, c := range conns {
		var path, user string
		var tx string
		if err := c.QueryRow(ctx, "SELECT current_setting('search_path'), current_user::text, (SELECT count(*) FROM pg_class WHERE relname = 'exec_tmp')::text").Scan(&path, &user, &tx); err != nil {
			t.Error(err)
		} else if path != defaultPath || user != testParams.User || tx != "0" {
			t.Errorf("session state kept: search_path %q, user %q, temporary tables %s", path, user, tx)
		}
		c.Release()
	}
}

// The console's backend terminated: the next statement says the connection
// is lost, the one after reconnects; the manual transaction is gone and not
// reported open.
func TestConsoleConnectionLost(t *testing.T) {
	m, tab := openTab(t)
	ctx := context.Background()
	mustExec(t, m, tab, "", "CREATE TABLE public.lost_rows (a int)")
	defer mustExec(t, m, tab, "", "DROP TABLE public.lost_rows")
	if err := m.SetAutoCommit(tab, "c", false); err != nil {
		t.Fatal(err)
	}
	res, err := m.Query(ctx, tab, "c", "", "INSERT INTO public.lost_rows VALUES (1); SELECT pg_backend_pid()", 10)
	if err != nil || res.Error != nil || res.TxStatus != "transaction" {
		t.Fatalf("%+v %v", res, err)
	}
	pid := cell(res.Sets[1].Rows[0][0])
	if r := mustExec(t, m, tab, "", "SELECT pg_terminate_backend("+pid+")"); cell(r.Sets[0].Rows[0][0]) != "t" {
		t.Fatalf("not terminated: %+v", r)
	}
	if res, err := m.Query(ctx, tab, "c", "", "SELECT 1", 10); err == nil || !strings.HasPrefix(err.Error(), strings.TrimSuffix(i18n.Errorf("pg.postgresql_connection_lost", errors.New("x")).Error(), "x")) {
		t.Fatalf("terminated backend not reported: %+v %v", res, err)
	}
	_, c, _ := m.console(tab, "c")
	c.mu.Lock()
	status := c.txStatus()
	c.mu.Unlock()
	if status != "idle" {
		t.Fatalf("transaction still reported open: %s", status)
	}
	res, err = m.Query(ctx, tab, "c", "", "SELECT count(*) FROM public.lost_rows", 10)
	if err != nil || res.Error != nil || cell(res.Sets[0].Rows[0][0]) != "0" {
		t.Fatalf("after reconnection: %+v %v", res, err)
	}
	if _, err := m.Rollback(tab, "c"); err != nil {
		t.Fatal(err)
	}
}
