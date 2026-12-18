package mysql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"

	"privsock/internal/i18n"
)

// console is a SQL console: its own connection (its own pool of one, so that
// its session state never goes back to a shared pool), created on first use.
type console struct {
	mu     sync.Mutex // held while a statement runs
	db     *sql.DB
	conn   *sql.Conn
	dbName string
	connID int64 // CONNECTION_ID(), for KILL QUERY
	auto   bool
	inTx   bool // manual mode: statements ran since the last COMMIT / ROLLBACK
	closed bool

	cancelMu sync.Mutex
	cancel   context.CancelFunc // of the running call (Query, endTx), nil = none
	running  bool
	run      uint64 // number of the running call (0 = none), from runs
	runs     uint64
	stopped  bool // Cancel asked: the running call starts no further statement
	onServer bool // a statement of the running call is on the server

	// killMu is held while KILL QUERY is sent, and to start or end a
	// statement: KILL QUERY reaches the statement Cancel was asked for, never
	// a later one (the next statement, or the next call, waits for it).
	killMu sync.Mutex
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
	c.running = f != nil
	c.stopped, c.onServer = false, false
	c.run = 0
	if f != nil {
		c.runs++
		c.run = c.runs
	}
	c.cancelMu.Unlock()
}

// beginStatement records that a statement of the running call goes to the
// server; false when Cancel stopped the call.
func (c *console) beginStatement() bool {
	c.killMu.Lock()
	defer c.killMu.Unlock()
	c.cancelMu.Lock()
	defer c.cancelMu.Unlock()
	if c.stopped {
		return false
	}
	c.onServer = true
	return true
}

// endStatement records the end of the statement (after a KILL QUERY being
// sent for it, if any).
func (c *console) endStatement() {
	c.killMu.Lock()
	c.cancelMu.Lock()
	c.onServer = false
	c.cancelMu.Unlock()
	c.killMu.Unlock()
}

// runStatementOf runs a statement of the call that holds c.mu, unless Cancel
// stopped the call (a canceled QueryError then).
func (c *console) runStatementOf(ctx context.Context, stmt string, maxRows int) ([]ResultSet, []string, *QueryError, error) {
	if !c.beginStatement() {
		return nil, nil, &QueryError{Message: i18n.T("mysql.query_canceled")}, nil
	}
	defer c.endStatement()
	return statementRunner(ctx, c.conn, stmt, maxRows)
}

// close closes the connection (the server rolls back an open transaction).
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
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
	if c.db != nil {
		_ = c.db.Close()
		c.db = nil
	}
	c.inTx = false
	c.cancelMu.Lock()
	c.connID = 0 // never KILL a connection ID that is not ours any more
	c.cancelMu.Unlock()
}

// ensureConn connects the console to db (c.mu held), reconnecting when the
// database changed. The connection attempt ends with ctx (Cancel of the
// console) or after the connection timeout.
func (c *console) ensureConn(ctx context.Context, t *tab, db string) error {
	if c.closed {
		return errNotConnected()
	}
	if c.conn != nil && c.dbName != db {
		c.dropConn()
	}
	if c.conn != nil {
		return nil
	}
	cfg, err := config(t.params, db)
	if err != nil {
		return err
	}
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return i18n.Errorf("pg.invalid_connection_parameters", err)
	}
	pool := sql.OpenDB(connector)
	pool.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(ctx, connectTimeout+10*time.Second)
	defer cancel()
	conn, err := pool.Conn(ctx)
	if err == nil {
		err = conn.PingContext(ctx)
	}
	if err != nil {
		_ = pool.Close()
		return connectError(err)
	}
	var id int64
	_ = conn.QueryRowContext(ctx, "SELECT CONNECTION_ID()").Scan(&id)
	if !c.auto {
		if _, err := conn.ExecContext(ctx, "SET autocommit = 0"); err != nil {
			_ = conn.Close()
			_ = pool.Close()
			return connectError(err)
		}
	}
	c.db, c.conn = pool, conn
	c.cancelMu.Lock()
	c.connID, c.dbName = id, db
	c.cancelMu.Unlock()
	return nil
}

// Query runs a script in a console (its own connection, created on first
// use, bound to db). At most maxRows rows are kept per result set. Errors of
// the statements are returned in QueryResult.Error, the error return is for
// connection problems. The statements run one by one; in manual mode the
// session has autocommit off, the transaction lasts until Commit / Rollback.
func (m *Manager) Query(ctx context.Context, tabID, consoleID, db, script string, maxRows int) (QueryResult, error) {
	t, c, err := m.console(tabID, consoleID)
	if err != nil {
		return QueryResult{}, err
	}
	if db == "" {
		db = t.params.Database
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
	if err := c.ensureConn(ctx, t, db); err != nil {
		return QueryResult{}, err
	}
	res := QueryResult{Sets: []ResultSet{}, Notices: []string{}}
	for _, st := range splitStatements(script) {
		sets, notices, qerr, err := c.runStatementOf(ctx, st.SQL, maxRows)
		if ctx.Err() != nil {
			if q := c.canceled(); q != nil {
				res.Sets = append(res.Sets, sets...)
				res.Error = q
				break
			}
		}
		if err != nil {
			if isConnError(err) {
				return c.lost(err)
			}
			// Refused by the driver: the session (and its transaction) goes on.
			qerr = &QueryError{Message: i18n.Tf("mysql.request_failed", err)}
		}
		res.Sets = append(res.Sets, sets...)
		res.Notices = append(res.Notices, notices...)
		if !c.auto {
			c.inTx = !endsTransaction(st.SQL)
		}
		if qerr != nil {
			qerr.Position = errorPosition(script, st, qerr)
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

var reEndTx = regexp.MustCompile(`(?i)^\s*(COMMIT|ROLLBACK)\b`)

func endsTransaction(stmt string) bool {
	return reEndTx.MatchString(stmt) && !strings.Contains(strings.ToUpper(stmt), "TO SAVEPOINT")
}

// lost handles a connection problem of a console (c.mu held).
func (c *console) lost(err error) (QueryResult, error) {
	c.dropConn()
	return QueryResult{}, i18n.Errorf("mysql.connection_lost", err)
}

// canceled handles a statement stopped by its context (the fallback of
// Cancel, or the caller), c.mu held: the driver then closes the network
// connection. A connection that does not answer any more is dropped (the
// next statement reconnects) and the error says what was lost with it: the
// open transaction of the manual mode. nil when the connection is still
// usable (canceled before the statement was sent).
func (c *console) canceled() *QueryError {
	if c.conn != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := c.conn.PingContext(ctx)
		cancel()
		if err == nil {
			return nil
		}
	}
	inTx := !c.auto && c.inTx
	c.dropConn()
	if inTx {
		return &QueryError{Message: i18n.T("mysql.canceled_transaction_rolled_back")}
	}
	return &QueryError{Message: i18n.T("mysql.canceled_connection_closed")}
}

// statementRunner runs the statements of the consoles (a variable for the
// tests).
var statementRunner = runStatement

// runStatement runs one statement and returns its result sets (several for a
// CALL), its warnings (as the notices of the console) and its error: a
// server error is a QueryError, the error return is for connection problems.
func runStatement(ctx context.Context, conn *sql.Conn, stmt string, maxRows int) ([]ResultSet, []string, *QueryError, error) {
	start := time.Now()
	if !returnsRows(stmt) {
		return execStatement(ctx, conn, stmt, start)
	}
	rows, err := conn.QueryContext(ctx, stmt)
	if err != nil {
		if qerr := toQueryError(err); qerr != nil {
			return nil, warnings(conn), qerr, nil
		}
		return nil, nil, nil, err
	}
	var sets []ResultSet
	var scanErr error // a row that cannot be read: the result is not complete
	for scanErr == nil {
		cols, err := rows.ColumnTypes()
		if err != nil {
			break
		}
		if len(cols) == 0 {
			break
		}
		set := ResultSet{Columns: resultColumns(cols), Rows: [][]*string{}}
		binary := make([]bool, len(cols))
		for i, c := range set.Columns {
			binary[i] = isBinaryType(c.Type)
		}
		vals := make([]sql.RawBytes, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		for rows.Next() {
			if maxRows > 0 && len(set.Rows) >= maxRows {
				set.Truncated = true
				continue
			}
			if scanErr = rows.Scan(ptrs...); scanErr != nil {
				break
			}
			row := make([]*string, len(vals))
			for i, v := range vals {
				if v != nil {
					s := string(v)
					if binary[i] {
						s = hexLiteral(v)
					}
					row[i] = &s
				}
			}
			set.Rows = append(set.Rows, row)
		}
		set.RowsAffected = int64(len(set.Rows))
		set.Command = "SELECT " + strconv.Itoa(len(set.Rows))
		now := time.Now()
		set.DurationMs = float64(now.Sub(start).Microseconds()) / 1000
		start = now
		sets = append(sets, set)
		if scanErr != nil || !rows.NextResultSet() {
			break
		}
	}
	err = rows.Err()
	rows.Close()
	if err == nil {
		err = scanErr
	}
	if err != nil {
		if qerr := toQueryError(err); qerr != nil {
			return sets, warnings(conn), qerr, nil
		}
		return sets, nil, nil, err
	}
	if len(sets) == 0 { // a statement guessed to return rows that did not
		sets = append(sets, ResultSet{Command: commandTag(stmt, 0), Columns: []ResultColumn{},
			DurationMs: float64(time.Since(start).Microseconds()) / 1000})
	}
	return sets, warnings(conn), nil, nil
}

// rowKeywords start the statements that return rows (others go through
// Exec, which reports the affected rows).
var rowKeywords = map[string]bool{
	"SELECT": true, "SHOW": true, "DESCRIBE": true, "DESC": true, "EXPLAIN": true, "WITH": true, "VALUES": true,
	"TABLE": true, "CALL": true, "HELP": true, "CHECK": true, "CHECKSUM": true, "ANALYZE": true, "OPTIMIZE": true,
	"REPAIR": true, "EXECUTE": true, "XA": true, "(": true,
}

func returnsRows(stmt string) bool {
	s := strings.TrimLeft(stripLeadingComments(stmt), "(")
	if len(s) < len(strings.TrimSpace(stripLeadingComments(stmt))) {
		return true // (SELECT …) UNION …
	}
	word := strings.ToUpper(strings.Fields(s + " ")[0])
	return rowKeywords[strings.TrimRight(word, ";")]
}

// execStatement runs a statement without result set.
func execStatement(ctx context.Context, conn *sql.Conn, stmt string, start time.Time) ([]ResultSet, []string, *QueryError, error) {
	r, err := conn.ExecContext(ctx, stmt)
	if err != nil {
		if qerr := toQueryError(err); qerr != nil {
			return nil, warnings(conn), qerr, nil
		}
		return nil, nil, nil, err
	}
	affected, _ := r.RowsAffected()
	set := ResultSet{Command: commandTag(stmt, affected), Columns: []ResultColumn{}, RowsAffected: affected,
		DurationMs: float64(time.Since(start).Microseconds()) / 1000}
	return []ResultSet{set}, warnings(conn), nil, nil
}

// warnings returns the warnings of the last statement, as "Warning 1365: …"
// (SHOW WARNINGS right after it: a statement in between could clear them).
func warnings(conn *sql.Conn) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rows, err := conn.QueryContext(ctx, "SHOW WARNINGS")
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var level, msg string
		var code int64
		if rows.Scan(&level, &code, &msg) == nil {
			// The error itself is also listed: shown as the error.
			if strings.EqualFold(level, "Error") {
				continue
			}
			out = append(out, level+" "+strconv.FormatInt(code, 10)+": "+msg)
		}
	}
	return out
}

// commandTag names a statement without result: "UPDATE 3", "CREATE TABLE"…
func commandTag(stmt string, affected int64) string {
	words := strings.Fields(strings.ToUpper(stripLeadingComments(stmt)))
	if len(words) == 0 {
		return ""
	}
	switch words[0] {
	case "INSERT", "UPDATE", "DELETE", "REPLACE":
		if affected < 0 {
			affected = 0
		}
		return words[0] + " " + strconv.FormatInt(affected, 10)
	case "CREATE", "DROP", "ALTER", "RENAME", "TRUNCATE", "GRANT", "REVOKE", "START":
		if len(words) > 1 {
			w := strings.Trim(words[1], "(`;")
			if w == "OR" && len(words) > 3 { // CREATE OR REPLACE VIEW
				w = words[3]
			}
			return words[0] + " " + w
		}
	}
	return strings.TrimRight(words[0], ";")
}

func stripLeadingComments(s string) string {
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		switch {
		case strings.HasPrefix(s, "/*") && !strings.HasPrefix(s, "/*!"):
			end := strings.Index(s, "*/")
			if end < 0 {
				return ""
			}
			s = s[end+2:]
		case strings.HasPrefix(s, "#") || dashComment(s, 0):
			nl := strings.IndexByte(s, '\n')
			if nl < 0 {
				return ""
			}
			s = s[nl:]
		default:
			return s
		}
	}
}

// toQueryError converts a server error; nil for other errors.
func toQueryError(err error) *QueryError {
	var myErr *mysql.MySQLError
	if errors.As(err, &myErr) {
		q := &QueryError{Message: myErr.Message, Code: strconv.Itoa(int(myErr.Number))}
		if myErr.SQLState != [5]byte{} {
			q.Detail = "SQLSTATE " + string(myErr.SQLState[:])
		}
		return q
	}
	if errors.Is(err, context.Canceled) {
		return &QueryError{Message: i18n.T("mysql.query_canceled")}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &QueryError{Message: i18n.T("db.statement_timeout")}
	}
	return nil
}

var reNear = regexp.MustCompile(`near '((?s).*?)' at line (\d+)`)

// errorPosition is the 1-based character position, in the script, of a
// syntax error ("… near 'xyz' at line 2"), 0 if unknown.
func errorPosition(script string, st statement, q *QueryError) int {
	m := reNear.FindStringSubmatch(q.Message)
	if m == nil {
		return 0
	}
	line, _ := strconv.Atoi(m[2])
	text := st.SQL
	off := 0
	for l := 1; l < line; l++ {
		nl := strings.IndexByte(text[off:], '\n')
		if nl < 0 {
			break
		}
		off += nl + 1
	}
	near := m[1]
	if len(near) > 20 {
		near = near[:20]
	}
	if near != "" {
		if i := strings.Index(text[off:], near); i >= 0 {
			off += i
		}
	} else {
		off = len(text) // near '' : the end of the statement
	}
	return utf8.RuneCountInString(script[:st.Offset+off]) + 1
}

// numericTypes are right-aligned in the grids.
var numericTypes = map[string]bool{
	"TINYINT": true, "SMALLINT": true, "MEDIUMINT": true, "INT": true, "INTEGER": true, "BIGINT": true,
	"DECIMAL": true, "NUMERIC": true, "FLOAT": true, "DOUBLE": true, "YEAR": true,
}

func resultColumns(cols []*sql.ColumnType) []ResultColumn {
	out := make([]ResultColumn, len(cols))
	for i, c := range cols {
		t := strings.ToUpper(c.DatabaseTypeName())
		out[i] = ResultColumn{Name: c.Name(), Type: strings.ToLower(t), Numeric: numericTypes[strings.TrimPrefix(t, "UNSIGNED ")]}
	}
	return out
}

// killGrace is how long a statement may still run after KILL QUERY before
// the console's connection is dropped (a variable for the tests).
var killGrace = 5 * time.Second

// beforeKill runs before KILL QUERY is sent (nil; a hook for the tests).
var beforeKill func()

// Cancel cancels the call running in a console: no further statement of its
// script starts, and the statement on the server gets KILL QUERY from
// another connection (the console stays connected); when that is not
// possible (other account, no privilege) or not enough, the console's
// connection is dropped. KILL QUERY is sent only while that statement runs:
// once it has ended, the next one (or the next call) waits until it is sent.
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
	running, cancel, id, db, run, onServer := c.running, c.cancel, c.connID, c.dbName, c.run, c.onServer
	if running {
		c.stopped = true
	}
	c.cancelMu.Unlock()
	if !running {
		return
	}
	if !onServer || id <= 0 {
		cancel() // connecting, or between two statements
		return
	}
	// still reports whether the statement Cancel was asked for still runs
	// (the call does not start another one once stopped).
	still := func() bool {
		c.cancelMu.Lock()
		defer c.cancelMu.Unlock()
		return c.run == run && c.onServer
	}
	go func() {
		if beforeKill != nil {
			beforeKill()
		}
		killed := false
		if pool, err := t.pool(db); err == nil {
			c.killMu.Lock()
			if !still() {
				c.killMu.Unlock()
				return // ended meanwhile: nothing to kill
			}
			ctx, done := context.WithTimeout(context.Background(), 15*time.Second)
			_, err := pool.ExecContext(ctx, "KILL QUERY "+strconv.FormatInt(id, 10))
			done()
			killed = err == nil
			c.killMu.Unlock()
		}
		if killed {
			time.Sleep(killGrace)
		}
		if still() {
			cancel()
		}
	}()
}

// SetAutoCommit switches a console between auto-commit and manual
// transactions. Back in auto-commit, an open transaction is committed (as
// JDBC does).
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
	if c.conn != nil {
		ctx, cancel := context.WithTimeout(context.Background(), metaTimeout)
		defer cancel()
		mode := "0"
		if auto {
			mode = "1" // commits the open transaction
		}
		if _, err := c.conn.ExecContext(ctx, "SET autocommit = "+mode); err != nil {
			if isConnError(err) {
				c.dropConn()
			}
			return err
		}
	}
	c.auto = auto
	c.inTx = false
	return nil
}

// Commit commits the transaction of a console.
func (m *Manager) Commit(tabID, consoleID string) (QueryResult, error) {
	return m.endTx(tabID, consoleID, "COMMIT")
}

// Rollback rolls back the transaction of a console.
func (m *Manager) Rollback(tabID, consoleID string) (QueryResult, error) {
	return m.endTx(tabID, consoleID, "ROLLBACK")
}

func (m *Manager) endTx(tabID, consoleID, cmd string) (QueryResult, error) {
	_, c, err := m.console(tabID, consoleID)
	if err != nil {
		return QueryResult{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	res := QueryResult{Sets: []ResultSet{}, Notices: []string{}, TxStatus: "idle"}
	if c.conn == nil {
		return res, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.setCancel(cancel)
	defer func() {
		c.setCancel(nil)
		cancel()
	}()
	sets, notices, qerr, err := c.runStatementOf(ctx, cmd, 0)
	if ctx.Err() != nil {
		if q := c.canceled(); q != nil {
			res.Error = q
			return res, nil
		}
	}
	if err != nil {
		if isConnError(err) {
			return c.lost(err)
		}
		qerr = &QueryError{Message: i18n.Tf("mysql.request_failed", err)}
	}
	res.Sets, res.Notices, res.Error = sets, append(res.Notices, notices...), qerr
	c.inTx = false
	return res, nil
}

// CloseConsole closes the connection of a console.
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

// Administration SQL: a statement waiting for a metadata lock gives up after
// execLockTimeout (lock_wait_timeout, one year by default), a script after
// execTimeout. Variables for the tests.
var (
	execLockTimeout = 30 * time.Second
	execTimeout     = 30 * time.Minute
)

// Exec runs administration SQL in auto-commit, statement by statement, on a
// connection of the pool that is closed afterwards.
func (m *Manager) Exec(tabID, db, script string) (QueryResult, error) {
	pool, err := m.poolOf(tabID, db)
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
	// The script may leave session state (USE, SET ROLE, variables, an open
	// transaction…) that the explorer and the data editors must not inherit:
	// the connection is closed instead of going back to the pool (the
	// driver cannot reset a session; closing rolls back).
	defer func() {
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		_ = conn.Close()
	}()
	_, _ = conn.ExecContext(ctx, "SET SESSION lock_wait_timeout = "+strconv.Itoa(max(int(execLockTimeout/time.Second), 1)))
	res := QueryResult{Sets: []ResultSet{}, Notices: []string{}, TxStatus: "idle"}
	for _, st := range splitStatements(script) {
		sets, notices, qerr, err := runStatement(ctx, conn, st.SQL, defaultPageSize)
		if err != nil {
			if isConnError(err) {
				return QueryResult{}, i18n.Errorf("mysql.connection_lost", err)
			}
			qerr = &QueryError{Message: i18n.Tf("mysql.request_failed", err)}
		}
		res.Sets = append(res.Sets, sets...)
		res.Notices = append(res.Notices, notices...)
		if qerr != nil {
			qerr.Position = errorPosition(script, st, qerr)
			res.Error = qerr
			break
		}
	}
	return res, nil
}
