package oracle

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sijms/go-ora/v2/network"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// querier runs statements on a connection or in its transaction.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// console is a SQL console: its own connection (a pool of one), created on
// first use. In manual mode a transaction is open on it (Oracle has no
// autocommit switch: the driver commits each statement otherwise).
type console struct {
	mu     sync.Mutex
	db     *sql.DB
	conn   *sql.Conn
	tx     *sql.Tx
	auto   bool
	inTx   bool // statements ran in the transaction since the last COMMIT / ROLLBACK
	closed bool

	cancelMu sync.Mutex
	cancel   context.CancelFunc
}

func (t *tab) console(id string) (*console, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, errNotConnected()
	}
	c := t.consoles[id]
	if c == nil {
		c = &console{auto: true}
		t.consoles[id] = c
	}
	return c, nil
}

func (m *Manager) console(tabID, consoleID string) (*tab, *console, error) {
	t, err := m.tab(tabID)
	if err != nil {
		return nil, nil, err
	}
	c, err := t.console(consoleID)
	return t, c, err
}

func (c *console) setCancel(f context.CancelFunc) {
	c.cancelMu.Lock()
	c.cancel = f
	c.cancelMu.Unlock()
}

func (c *console) close() {
	c.cancelMu.Lock()
	if c.cancel != nil {
		c.cancel()
	}
	c.cancelMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.dropConn()
}

func (c *console) dropConn() {
	if c.tx != nil {
		_ = c.tx.Rollback()
		c.tx = nil
	}
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
	if c.db != nil {
		_ = c.db.Close()
		c.db = nil
	}
	c.inTx = false
}

// ensureConn connects the console (c.mu held), with DBMS_OUTPUT enabled and,
// in manual mode, a transaction open. The connection attempt ends with ctx
// (Cancel of the console) or after the connection timeout.
func (c *console) ensureConn(ctx context.Context, t *tab) error {
	if c.closed {
		return errNotConnected()
	}
	if c.conn == nil {
		db := openDB(t.params, 1)
		ctx, cancel := context.WithTimeout(ctx, connectTimeout+10*time.Second)
		defer cancel()
		conn, err := db.Conn(ctx)
		if err == nil {
			err = conn.PingContext(ctx)
		}
		if err != nil {
			_ = db.Close()
			return connectError(err)
		}
		_, _ = conn.ExecContext(ctx, "BEGIN DBMS_OUTPUT.ENABLE(NULL); END;")
		c.db, c.conn = db, conn
	}
	if !c.auto && c.tx == nil {
		// Not ctx: database/sql rolls a transaction back when the context of
		// BeginTx ends.
		tx, err := c.conn.BeginTx(context.Background(), nil)
		if err != nil {
			return connectError(err)
		}
		c.tx = tx
	}
	return nil
}

// q is where statements run: the transaction in manual mode.
func (c *console) q() querier {
	if c.tx != nil {
		return c.tx
	}
	return c.conn
}

// Query runs a script in a console (SQL and PL/SQL, split as SQL*Plus does).
// At most maxRows rows are kept per result set. Errors of the statements are
// returned in QueryResult.Error, the error return is for connection problems.
func (m *Manager) Query(ctx context.Context, tabID, consoleID, db, script string, maxRows int) (QueryResult, error) {
	t, c, err := m.console(tabID, consoleID)
	if err != nil {
		return QueryResult{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Cancel stops the connection attempt too.
	ctx, cancel := context.WithCancel(ctx)
	c.setCancel(cancel)
	defer func() {
		c.setCancel(nil)
		cancel()
	}()
	if err := c.ensureConn(ctx, t); err != nil {
		return QueryResult{}, err
	}
	res := QueryResult{Sets: []ResultSet{}, Notices: []string{}}
	for _, st := range splitStatements(script) {
		sets, notices, qerr, err := runStatement(ctx, c.q(), st, maxRows)
		if err != nil {
			if isConnError(err) {
				return c.lost(err)
			}
			// Refused by the driver: the session (and its transaction) goes on.
			qerr = &QueryError{Message: i18n.Tf("oracle.request_failed", err)}
		}
		res.Sets = append(res.Sets, sets...)
		res.Notices = append(res.Notices, notices...)
		if !c.auto {
			c.inTx = !endsTransaction(st.SQL)
			if !c.inTx {
				// COMMIT / ROLLBACK typed in the console: a new transaction follows.
				c.restartTx()
			}
		}
		if qerr != nil {
			if qerr.Position > 0 {
				qerr.Position += utf8.RuneCountInString(script[:st.Offset])
			}
			res.Error = qerr
			break
		}
	}
	res.TxStatus = c.txStatus()
	return res, nil
}

func (c *console) txStatus() string {
	if !c.auto && c.inTx {
		return "transaction"
	}
	return "idle"
}

// restartTx replaces the transaction ended by a COMMIT / ROLLBACK statement.
func (c *console) restartTx() {
	if c.tx != nil {
		_ = c.tx.Rollback() // already ended on the server: releases the driver's state
		c.tx = nil
	}
	if tx, err := c.conn.BeginTx(context.Background(), nil); err == nil {
		c.tx = tx
	}
}

var reEndTx = regexp.MustCompile(`(?i)^\s*(COMMIT|ROLLBACK)\b`)

func endsTransaction(stmt string) bool {
	return reEndTx.MatchString(stmt) && !strings.Contains(strings.ToUpper(stmt), "TO SAVEPOINT")
}

func (c *console) lost(err error) (QueryResult, error) {
	c.dropConn()
	return QueryResult{}, i18n.Errorf("oracle.connection_lost", err)
}

// connErrorCodes are the Oracle errors that mean the session is gone
// (killed, not logged on, idle time exceeded, end of file on the
// communication channel, TNS failures).
var connErrorCodes = map[int]bool{28: true, 1012: true, 2396: true, 3113: true, 3114: true, 3135: true,
	12537: true, 12547: true, 12570: true, 12571: true}

// isConnError tells a network or connection failure (the connection is
// gone), as opposed to an error of the server or a request refused by the
// driver.
func isConnError(err error) bool {
	var oe *network.OracleError
	if errors.As(err, &oe) {
		return connErrorCodes[oe.ErrCode]
	}
	var pr *proxyRefusedError
	return errors.As(err, &pr) || sqldb.IsConnError(err)
}

func returnsRows(stmt string) bool {
	s := strings.TrimLeft(stripLeadingComments(stmt), "(")
	word := strings.ToUpper(strings.Fields(s + " ")[0])
	return word == "SELECT" || word == "WITH"
}

// runStatement runs one statement and returns its result set, its notices
// (DBMS_OUTPUT, PL/SQL compilation errors) and its error: a server error is
// a QueryError (Position: 1-based, in the statement), the error return is for
// connection problems.
func runStatement(ctx context.Context, q querier, st statement, maxRows int) ([]ResultSet, []string, *QueryError, error) {
	start := time.Now()
	var sets []ResultSet
	if returnsRows(st.SQL) {
		set, err := querySet(ctx, q, st.SQL, maxRows)
		if err != nil {
			if qerr := toQueryError(err, st.SQL); qerr != nil {
				return nil, output(q), qerr, nil
			}
			return nil, nil, nil, err
		}
		set.DurationMs = float64(time.Since(start).Microseconds()) / 1000
		sets = append(sets, set)
	} else {
		r, err := q.ExecContext(ctx, st.SQL)
		var compileErr bool
		if err != nil {
			var oe *network.OracleError
			// ORA-24344: created with compilation errors (listed as notices).
			compileErr = errors.As(err, &oe) && oe.ErrCode == 24344
			if !compileErr {
				if qerr := toQueryError(err, st.SQL); qerr != nil {
					return nil, output(q), qerr, nil
				}
				return nil, nil, nil, err
			}
		}
		var affected int64
		if r != nil {
			affected, _ = r.RowsAffected()
		}
		set := ResultSet{Command: commandTag(st.SQL, affected), Columns: []ResultColumn{}, RowsAffected: affected,
			DurationMs: float64(time.Since(start).Microseconds()) / 1000}
		sets = append(sets, set)
		notices := output(q)
		if st.PLSQL || compileErr {
			notices = append(notices, compileErrors(ctx, q, st.SQL)...)
		}
		return sets, notices, nil, nil
	}
	return sets, output(q), nil, nil
}

// querySet reads the rows of a query as text.
func querySet(ctx context.Context, q querier, query string, maxRows int) (ResultSet, error) {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return ResultSet{}, err
	}
	defer rows.Close()
	cols, err := rows.ColumnTypes()
	if err != nil {
		return ResultSet{}, err
	}
	set := ResultSet{Columns: resultColumns(cols), Rows: [][]*string{}}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	withTZ := make([]bool, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
		withTZ[i] = timeZoneTypes[strings.ToUpper(cols[i].DatabaseTypeName())]
	}
	for rows.Next() {
		if maxRows > 0 && len(set.Rows) >= maxRows {
			set.Truncated = true
			continue
		}
		if err := rows.Scan(ptrs...); err != nil {
			return ResultSet{}, err
		}
		row := make([]*string, len(vals))
		for i, v := range vals {
			row[i] = columnText(v, withTZ[i])
		}
		set.Rows = append(set.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return ResultSet{}, err
	}
	set.RowsAffected = int64(len(set.Rows))
	set.Command = "SELECT " + strconv.Itoa(len(set.Rows))
	return set, nil
}

// output reads the lines written with DBMS_OUTPUT by the last statement.
func output(q querier) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out []string
	for i := 0; i < 2000; i++ {
		var line sql.NullString
		var status int64
		if _, err := q.ExecContext(ctx, "BEGIN DBMS_OUTPUT.GET_LINE(:1, :2); END;", sql.Out{Dest: &line}, sql.Out{Dest: &status}); err != nil || status != 0 {
			break
		}
		out = append(out, line.String)
	}
	return out
}

var rePLSQLName = regexp.MustCompile(`(?is)^\s*CREATE\s+(?:OR\s+REPLACE\s+)?(?:(?:NON)?EDITIONABLE\s+)?(FUNCTION|PROCEDURE|PACKAGE\s+BODY|PACKAGE|TRIGGER|TYPE\s+BODY|TYPE)\s+(?:("[^"]+"|\w+)\s*\.\s*)?("[^"]+"|\w+)`)

// compileErrors lists the compilation errors of a PL/SQL unit just created.
func compileErrors(ctx context.Context, q querier, stmt string) []string {
	m := rePLSQLName.FindStringSubmatch(stripLeadingComments(stmt))
	if m == nil {
		return nil
	}
	kind := strings.Join(strings.Fields(strings.ToUpper(m[1])), " ")
	name := unquoteName(m[3])
	owner := "USER"
	args := []any{kind, name}
	query := `SELECT line, position, text FROM user_errors WHERE type = :1 AND name = :2 ORDER BY sequence`
	if m[2] != "" {
		owner = unquoteName(m[2])
		query = `SELECT line, position, text FROM all_errors WHERE type = :1 AND name = :2 AND owner = :3 ORDER BY sequence`
		args = append(args, owner)
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var line, pos int64
		var text string
		if rows.Scan(&line, &pos, &text) == nil {
			out = append(out, fmt.Sprintf("%s %s, %d:%d: %s", kind, name, line, pos, strings.TrimSpace(text)))
		}
	}
	return out
}

// unquoteName is the dictionary name of an identifier: quoted as written,
// unquoted in upper case.
func unquoteName(s string) string {
	if strings.HasPrefix(s, `"`) {
		return strings.ReplaceAll(strings.Trim(s, `"`), `""`, `"`)
	}
	return strings.ToUpper(s)
}

// commandTag names a statement without rows: "UPDATE 3", "CREATE TABLE"…
func commandTag(stmt string, affected int64) string {
	words := strings.Fields(strings.ToUpper(stripLeadingComments(stmt)))
	if len(words) == 0 {
		return ""
	}
	switch words[0] {
	case "INSERT", "UPDATE", "DELETE", "MERGE":
		return words[0] + " " + strconv.FormatInt(max(affected, 0), 10)
	case "CREATE", "DROP", "ALTER", "TRUNCATE", "GRANT", "REVOKE", "COMMENT", "RENAME":
		if len(words) > 1 {
			w := strings.Trim(words[1], "(;")
			if w == "OR" && len(words) > 3 { // CREATE OR REPLACE …
				w = words[3]
			}
			return words[0] + " " + w
		}
	case "BEGIN", "DECLARE":
		return "PL/SQL"
	}
	return strings.TrimRight(words[0], ";")
}

// toQueryError converts a server error (nil for other errors); Position is
// 1-based in the statement.
func toQueryError(err error, stmt string) *QueryError {
	var oe *network.OracleError
	if errors.As(err, &oe) && !connErrorCodes[oe.ErrCode] {
		q := &QueryError{Message: strings.TrimSpace(oe.ErrMsg), Code: fmt.Sprintf("ORA-%05d", oe.ErrCode)}
		if p := oe.ErrPos(); p >= 0 && p <= len(stmt) {
			q.Position = utf8.RuneCountInString(stmt[:p]) + 1
		}
		return q
	}
	if errors.Is(err, context.Canceled) {
		return &QueryError{Message: i18n.T("oracle.query_canceled")}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &QueryError{Message: i18n.T("db.statement_timeout")}
	}
	return nil
}

var numericTypes = map[string]bool{"NUMBER": true, "FLOAT": true, "BINARY_FLOAT": true, "BINARY_DOUBLE": true, "INTEGER": true, "DECIMAL": true}

func resultColumns(cols []*sql.ColumnType) []ResultColumn {
	out := make([]ResultColumn, len(cols))
	for i, c := range cols {
		t := strings.ToUpper(c.DatabaseTypeName())
		out[i] = ResultColumn{Name: c.Name(), Type: strings.ToLower(t), Numeric: numericTypes[t]}
	}
	return out
}

// Cancel cancels the statement running in a console (an Oracle break: the
// connection stays usable).
func (m *Manager) Cancel(tabID, consoleID string) {
	t, err := m.tab(tabID)
	if err != nil {
		return
	}
	t.mu.Lock()
	c := t.consoles[consoleID]
	t.mu.Unlock()
	if c == nil {
		return
	}
	c.cancelMu.Lock()
	if c.cancel != nil {
		c.cancel()
	}
	c.cancelMu.Unlock()
}

// SetAutoCommit switches a console between auto-commit and manual
// transactions. Back in auto-commit, an open transaction is committed.
func (m *Manager) SetAutoCommit(tabID, consoleID string, auto bool) error {
	_, c, err := m.console(tabID, consoleID)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.auto == auto {
		return nil
	}
	if auto && c.tx != nil {
		// The transaction is over whatever COMMIT answers: on error the
		// console stays in manual mode (as the interface does), a new
		// transaction starts with the next statement.
		err := c.tx.Commit()
		c.tx, c.inTx = nil, false
		if err != nil {
			if isConnError(err) {
				c.dropConn()
			}
			return i18n.Errorf("pg.commit_failed", err)
		}
	}
	c.auto = auto
	c.inTx = false
	return nil
}

// Commit commits the transaction of a console.
func (m *Manager) Commit(tabID, consoleID string) (QueryResult, error) {
	return m.endTx(tabID, consoleID, true)
}

// Rollback rolls back the transaction of a console.
func (m *Manager) Rollback(tabID, consoleID string) (QueryResult, error) {
	return m.endTx(tabID, consoleID, false)
}

func (m *Manager) endTx(tabID, consoleID string, commit bool) (QueryResult, error) {
	_, c, err := m.console(tabID, consoleID)
	if err != nil {
		return QueryResult{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	res := QueryResult{Sets: []ResultSet{}, Notices: []string{}, TxStatus: "idle"}
	if c.tx == nil {
		return res, nil
	}
	start := time.Now()
	cmd := "ROLLBACK"
	if commit {
		cmd = "COMMIT"
		err = c.tx.Commit()
	} else {
		err = c.tx.Rollback()
	}
	c.tx, c.inTx = nil, false
	if err != nil {
		switch qerr := toQueryError(err, cmd); {
		case qerr != nil:
			res.Error = qerr
		case isConnError(err):
			return c.lost(err)
		default:
			res.Error = &QueryError{Message: i18n.Tf("oracle.request_failed", err)}
		}
	}
	res.Sets = append(res.Sets, ResultSet{Command: cmd, Columns: []ResultColumn{}, DurationMs: float64(time.Since(start).Microseconds()) / 1000})
	if !c.auto {
		if tx, err := c.conn.BeginTx(context.Background(), nil); err == nil {
			c.tx = tx
		}
	}
	return res, nil
}

// CloseConsole closes the connection of a console (the server rolls back).
func (m *Manager) CloseConsole(tabID, consoleID string) {
	t, err := m.tab(tabID)
	if err != nil {
		return
	}
	t.mu.Lock()
	c := t.consoles[consoleID]
	delete(t.consoles, consoleID)
	t.mu.Unlock()
	if c != nil {
		c.close()
	}
}

// execTimeout bounds an administration script (DDL does not wait for locks
// with Oracle: DDL_LOCK_TIMEOUT is 0 by default). A variable for the tests.
var execTimeout = 30 * time.Minute

// Exec runs administration SQL statement by statement, each committed.
func (m *Manager) Exec(tabID, db, script string) (QueryResult, error) {
	pool, err := m.poolOf(tabID)
	if err != nil {
		return QueryResult{}, err
	}
	ctx, cancelExec := context.WithTimeout(context.Background(), execTimeout)
	defer cancelExec()
	acq, cancel := context.WithTimeout(ctx, connectTimeout+10*time.Second)
	conn, err := pool.Conn(acq)
	cancel()
	if err != nil {
		return QueryResult{}, connectError(err)
	}
	defer conn.Close()
	_, _ = conn.ExecContext(ctx, "BEGIN DBMS_OUTPUT.ENABLE(NULL); END;")
	res := QueryResult{Sets: []ResultSet{}, Notices: []string{}, TxStatus: "idle"}
	for _, st := range splitStatements(script) {
		sets, notices, qerr, err := runStatement(ctx, conn, st, defaultPageSize)
		if err != nil {
			if isConnError(err) {
				return QueryResult{}, i18n.Errorf("oracle.connection_lost", err)
			}
			qerr = &QueryError{Message: i18n.Tf("oracle.request_failed", err)}
		}
		res.Sets = append(res.Sets, sets...)
		res.Notices = append(res.Notices, notices...)
		if qerr != nil {
			if qerr.Position > 0 {
				qerr.Position += utf8.RuneCountInString(script[:st.Offset])
			}
			res.Error = qerr
			break
		}
	}
	// Own context: the script's may be over.
	dctx, dcancel := context.WithTimeout(context.Background(), 10*time.Second)
	_, _ = conn.ExecContext(dctx, "BEGIN DBMS_OUTPUT.DISABLE; END;")
	dcancel()
	return res, nil
}
