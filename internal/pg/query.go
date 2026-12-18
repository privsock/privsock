package pg

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"privsock/internal/i18n"
)

// console is a SQL console: its own connection, created on first use.
type console struct {
	mu     sync.Mutex // held while a statement runs
	conn   *pgx.Conn
	db     string // written with c.mu and cancelMu held (read with either)
	auto   bool
	closed bool

	cancelMu sync.Mutex
	cancel   context.CancelFunc

	noticeMu sync.Mutex
	notices  []string
}

// console returns the console of a tab, created on first use.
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

// setDB records the database of the connection (c.mu held).
func (c *console) setDB(db string) {
	c.cancelMu.Lock()
	c.db = db
	c.cancelMu.Unlock()
}

// boundTo reports whether the console is connected to db (any goroutine).
func (c *console) boundTo(db string) bool {
	c.cancelMu.Lock()
	defer c.cancelMu.Unlock()
	return c.db == db
}

func (c *console) cancelRunning() {
	c.cancelMu.Lock()
	f := c.cancel
	c.cancelMu.Unlock()
	if f != nil {
		f()
	}
}

func (c *console) addNotice(n *pgconn.Notice) {
	msg := formatNotice(n)
	c.noticeMu.Lock()
	c.notices = append(c.notices, msg)
	c.noticeMu.Unlock()
}

// formatNotice formats a notice as psql does.
func formatNotice(n *pgconn.Notice) string {
	msg := n.Severity + ":  " + n.Message
	if n.Detail != "" {
		msg += "\n" + "DETAIL:  " + n.Detail
	}
	if n.Hint != "" {
		msg += "\n" + "HINT:  " + n.Hint
	}
	return msg
}

func (c *console) takeNotices() []string {
	c.noticeMu.Lock()
	defer c.noticeMu.Unlock()
	n := c.notices
	c.notices = nil
	if n == nil {
		n = []string{}
	}
	return n
}

// close cancels the running statement and closes the connection.
func (c *console) close() {
	c.cancelRunning()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.dropConn()
}

// dropConn closes the connection (c.mu held); the server rolls back.
func (c *console) dropConn() {
	if c.conn != nil {
		ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		_ = c.conn.Close(ctx)
		cancel()
		c.conn = nil
	}
}

// ensureConn connects the console to db (c.mu held), reconnecting when the
// database changed or the connection was lost. The connection attempt ends
// with ctx (Cancel of the console) or after the connection timeout.
func (c *console) ensureConn(ctx context.Context, t *tab, db string) error {
	if c.closed {
		return errNotConnected()
	}
	if c.conn != nil && (c.db != db || c.conn.IsClosed()) {
		c.dropConn()
	}
	if c.conn != nil {
		return nil
	}
	cs, err := connString(t.params, db)
	if err != nil {
		return err
	}
	cfg, err := pgx.ParseConfig(cs)
	if err != nil {
		return i18n.Errorf("pg.invalid_connection_parameters", err)
	}
	configureConn(cfg)
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { c.addNotice(n) }
	ctx, cancel := context.WithTimeout(ctx, connectTimeout+10*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return i18n.Errorf("pg.cannot_connect_to_postgresql", err)
	}
	c.conn = conn
	c.setDB(db)
	return nil
}

// txStatus maps the transaction status of a connection.
func txStatus(pc *pgconn.PgConn) string {
	if pc == nil {
		return "idle"
	}
	switch pc.TxStatus() {
	case 'T':
		return "transaction"
	case 'E':
		return "failed"
	}
	return "idle"
}

// Query runs a script in a console (its own connection, created on first
// use, bound to db; a different db reconnects the console). At most maxRows
// rows are kept per result set. Errors of the statements are returned in
// QueryResult.Error, the error return is for connection problems.
//
// The statements run one by one (as psql does with a script): in auto-commit
// each one is committed on its own; in manual mode BEGIN is issued first
// when no transaction is open.
func (m *Manager) Query(ctx context.Context, tabID, consoleID, db, sql string, maxRows int) (QueryResult, error) {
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
	c.takeNotices()

	res := QueryResult{Sets: []ResultSet{}}
	pc := c.conn.PgConn()
	for _, st := range splitStatements(sql) {
		if !c.auto && pc.TxStatus() == 'I' {
			if _, qerr, err := runSQL(ctx, pc, "BEGIN", 0); err != nil || qerr != nil {
				if err != nil {
					return c.lost(err)
				}
				res.Error = qerr
				break
			}
		}
		sets, qerr, err := runSQL(ctx, pc, st.SQL, maxRows)
		if err != nil {
			return c.lost(err)
		}
		res.Sets = append(res.Sets, sets...)
		if qerr != nil {
			if qerr.Position > 0 {
				qerr.Position += utf8.RuneCountInString(sql[:st.Offset])
			}
			res.Error = qerr
			break
		}
	}
	t.nameTypes(db, res.Sets)
	res.Notices = c.takeNotices()
	res.TxStatus = c.txStatus()
	return res, nil
}

// txStatus is the transaction status shown by the console: "idle" in
// auto-commit (c.mu held).
func (c *console) txStatus() string {
	if c.auto || c.conn == nil {
		return "idle"
	}
	return txStatus(c.conn.PgConn())
}

// lost handles a connection problem of a console (c.mu held).
func (c *console) lost(err error) (QueryResult, error) {
	if c.conn != nil && c.conn.IsClosed() {
		c.dropConn()
	}
	return QueryResult{}, i18n.Errorf("pg.postgresql_connection_lost", err)
}

// runSQL runs SQL (normally one statement) with the simple protocol and
// returns its result sets with the values as text. A PostgreSQL error is
// returned as a QueryError (with the sets before it); the error return is
// for connection problems.
func runSQL(ctx context.Context, pc *pgconn.PgConn, sql string, maxRows int) ([]ResultSet, *QueryError, error) {
	var sets []ResultSet
	start := time.Now()
	mrr := pc.Exec(ctx, sql)
	for mrr.NextResult() {
		rr := mrr.ResultReader()
		var set ResultSet
		var cols []pgconn.FieldDescription
		for rr.NextRow() {
			if cols == nil {
				cols = rr.FieldDescriptions()
			}
			if maxRows > 0 && len(set.Rows) >= maxRows {
				set.Truncated = true
				continue
			}
			set.Rows = append(set.Rows, textRow(rr.Values()))
		}
		if cols == nil {
			cols = rr.FieldDescriptions()
		}
		set.Columns = resultColumns(cols)
		tag, err := rr.Close()
		if err != nil {
			break // the error is returned by mrr.Close
		}
		set.Command = tag.String()
		set.RowsAffected = tag.RowsAffected()
		if set.Rows == nil && len(set.Columns) > 0 {
			set.Rows = [][]*string{}
		}
		now := time.Now()
		set.DurationMs = float64(now.Sub(start).Microseconds()) / 1000
		start = now
		if set.Command == "" && len(set.Columns) == 0 {
			continue // empty query
		}
		if set.Columns == nil {
			set.Columns = []ResultColumn{}
		}
		sets = append(sets, set)
	}
	err := mrr.Close()
	if err == nil {
		return sets, nil, nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && !pc.IsClosed() {
		return sets, queryError(pgErr), nil
	}
	// A FATAL error (backend terminated, server shutting down…) closes the
	// connection: it is gone, not a statement error.
	if !pc.IsClosed() {
		// Context done before the statement was sent: the connection is fine.
		return sets, &QueryError{Message: err.Error()}, nil
	}
	return sets, nil, err
}

func queryError(e *pgconn.PgError) *QueryError {
	return &QueryError{Message: e.Message, Detail: e.Detail, Hint: e.Hint, Code: e.Code, Position: int(e.Position)}
}

// textRow copies a row of text values (nil = NULL).
func textRow(values [][]byte) []*string {
	row := make([]*string, len(values))
	for i, v := range values {
		if v != nil {
			s := string(v)
			row[i] = &s
		}
	}
	return row
}

var typeMap = pgtype.NewMap()

// numericOIDs are the types right-aligned in the grids.
var numericOIDs = map[uint32]bool{
	pgtype.Int2OID: true, pgtype.Int4OID: true, pgtype.Int8OID: true, pgtype.NumericOID: true,
	pgtype.Float4OID: true, pgtype.Float8OID: true, pgtype.OIDOID: true, 790: true, // money
}

func resultColumns(fields []pgconn.FieldDescription) []ResultColumn {
	if fields == nil {
		return nil
	}
	cols := make([]ResultColumn, len(fields))
	for i, f := range fields {
		cols[i] = ResultColumn{Name: f.Name, Numeric: numericOIDs[f.DataTypeOID]}
		if typ, ok := typeMap.TypeForOID(f.DataTypeOID); ok {
			cols[i].Type = typ.Name
		} else {
			cols[i].Type = oidKey(f.DataTypeOID)
		}
	}
	return cols
}

// oidKey is the provisional type name of an OID unknown to pgtype, replaced
// by nameTypes.
func oidKey(oid uint32) string { return "\x00" + itoa(int64(oid)) }

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// nameTypes replaces the provisional names of the types unknown to pgtype
// (enums, domains, extensions…) by their pg_type name, cached per database.
func (t *tab) nameTypes(db string, sets []ResultSet) {
	var missing []uint32
	t.mu.Lock()
	cache := t.types[db]
	if cache == nil {
		cache = map[uint32]string{}
		t.types[db] = cache
	}
	seen := map[uint32]bool{}
	for _, s := range sets {
		for _, col := range s.Columns {
			if strings.HasPrefix(col.Type, "\x00") {
				oid := parseOID(col.Type[1:])
				if _, ok := cache[oid]; !ok && !seen[oid] {
					seen[oid] = true
					missing = append(missing, oid)
				}
			}
		}
	}
	t.mu.Unlock()
	if len(missing) > 0 {
		names := map[uint32]string{}
		if pool, err := t.pool(db); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			oids := make([]int64, len(missing))
			for i, o := range missing {
				oids[i] = int64(o)
			}
			rows, err := pool.Query(ctx, `SELECT oid::int8, typname::text FROM pg_type WHERE oid = ANY($1::int8[]::oid[])`, oids)
			if err == nil {
				for rows.Next() {
					var oid int64
					var name string
					if rows.Scan(&oid, &name) == nil {
						names[uint32(oid)] = name
					}
				}
				rows.Close()
			}
			cancel()
		}
		t.mu.Lock()
		for _, o := range missing {
			if n, ok := names[o]; ok {
				cache[o] = n
			}
		}
		t.mu.Unlock()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for si := range sets {
		for ci, col := range sets[si].Columns {
			if strings.HasPrefix(col.Type, "\x00") {
				oid := parseOID(col.Type[1:])
				if n, ok := cache[oid]; ok {
					sets[si].Columns[ci].Type = n
				} else {
					sets[si].Columns[ci].Type = col.Type[1:]
				}
			}
		}
	}
}

func parseOID(s string) uint32 {
	var n uint32
	for i := 0; i < len(s); i++ {
		n = n*10 + uint32(s[i]-'0')
	}
	return n
}

// Cancel cancels the statement running in a console.
func (m *Manager) Cancel(tabID, consoleID string) {
	t, err := m.tab(tabID)
	if err != nil {
		return
	}
	t.mu.Lock()
	c := t.consoles[consoleID]
	t.mu.Unlock()
	if c != nil {
		c.cancelRunning()
	}
}

// SetAutoCommit switches a console between auto-commit and manual
// transactions (BEGIN is issued before the next statement). Back in
// auto-commit, an open transaction is committed (as JDBC does).
func (m *Manager) SetAutoCommit(tabID, consoleID string, auto bool) error {
	_, c, err := m.console(tabID, consoleID)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if auto && !c.auto && c.conn != nil && c.conn.PgConn().TxStatus() != 'I' {
		ctx, cancel := context.WithTimeout(context.Background(), metaTimeout)
		defer cancel()
		// In a failed transaction COMMIT is answered by a ROLLBACK, without
		// error: roll back explicitly and say so (the console stays in manual
		// mode, the interface keeps the mode on error).
		failed := c.conn.PgConn().TxStatus() == 'E'
		cmd := "COMMIT"
		if failed {
			cmd = "ROLLBACK"
		}
		_, qerr, err := runSQL(ctx, c.conn.PgConn(), cmd, 0)
		if err != nil {
			_, err = c.lost(err)
			return err
		}
		if qerr != nil {
			return errors.New(qerr.Message)
		}
		if failed {
			return i18n.Error("pg.failed_transaction_rolled_back")
		}
	}
	c.auto = auto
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
	if c.conn == nil || c.conn.PgConn().TxStatus() == 'I' {
		return res, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.setCancel(cancel)
	defer func() {
		c.setCancel(nil)
		cancel()
	}()
	c.takeNotices()
	pc := c.conn.PgConn()
	sets, qerr, err := runSQL(ctx, pc, cmd, 0)
	if err != nil {
		return c.lost(err)
	}
	res.Sets = append(res.Sets, sets...)
	res.Error = qerr
	res.Notices = c.takeNotices()
	res.TxStatus = c.txStatus()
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

var (
	reDatabaseDDL = regexp.MustCompile(`(?i)\b(DROP|ALTER)\s+DATABASE\b`)
	// The database a DROP / ALTER DATABASE statement names.
	reDatabaseTarget = regexp.MustCompile(`(?i)\b(?:DROP|ALTER)\s+DATABASE\s+(?:IF\s+EXISTS\s+)?("(?:[^"]|"")+"|[A-Za-z_\x80-\x{10FFFF}][\w$\x80-\x{10FFFF}]*)`)
)

// databaseTargets lists the databases named by the DROP / ALTER DATABASE
// statements of a script (unquoted names folded to lower case); sql is the
// script with its comments and strings blanked out (codeOnly).
func databaseTargets(sql string) []string {
	var out []string
	for _, m := range reDatabaseTarget.FindAllStringSubmatch(sql, -1) {
		name := m[1]
		if strings.HasPrefix(name, `"`) {
			name = strings.ReplaceAll(name[1:len(name)-1], `""`, `"`)
		} else {
			name = strings.ToLower(name)
		}
		out = append(out, name)
	}
	return out
}

// Administration SQL: a statement waiting for a lock gives up after
// execLockTimeout (lock_timeout), a script after execTimeout. Variables for
// the tests.
var (
	execLockTimeout = 30 * time.Second
	execTimeout     = 30 * time.Minute
)

// Exec runs administration SQL in auto-commit, statement by statement (CREATE
// DATABASE cannot run in a transaction block, which a multi-statement simple
// query is). Before DROP / ALTER DATABASE, the connections of the tab to that
// database (pools, consoles) are closed: the server refuses while they exist.
func (m *Manager) Exec(tabID, db, sql string) (QueryResult, error) {
	t, err := m.tab(tabID)
	if err != nil {
		return QueryResult{}, err
	}
	var closedNotices []string
	// On the statements' own words: a comment or a string that mentions DROP
	// DATABASE (COMMENT ON DATABASE d IS 'drop database d') does not count.
	if code := codeOnly(sql); reDatabaseDDL.MatchString(code) {
		closedNotices = t.closeDatabases(db, databaseTargets(code))
	}
	pool, err := t.pool(db)
	if err != nil {
		return QueryResult{}, err
	}
	ctx, cancelExec := context.WithTimeout(context.Background(), execTimeout)
	defer cancelExec()
	acq, cancel := context.WithTimeout(ctx, connectTimeout+10*time.Second)
	conn, err := pool.Acquire(acq)
	cancel()
	if err != nil {
		return QueryResult{}, i18n.Errorf("pg.cannot_connect_to_postgresql", err)
	}
	defer conn.Release()
	res := QueryResult{Sets: []ResultSet{}}
	pc := conn.Conn().PgConn()
	sink := t.collectNotices(pc)
	defer t.stopNotices(pc)
	// The session state the script leaves (lock_timeout below, SET ROLE,
	// search_path, temporary tables, an open transaction…) does not go back
	// to the pool with the connection.
	defer resetPooled(conn)
	_, _, _ = runSQL(ctx, pc, "SET lock_timeout = '"+strconv.Itoa(int(execLockTimeout/time.Millisecond))+"ms'", 0)
	for _, st := range splitStatements(sql) {
		sets, qerr, err := runSQL(ctx, pc, st.SQL, defaultPageSize)
		if err != nil {
			return QueryResult{}, i18n.Errorf("pg.postgresql_connection_lost", err)
		}
		res.Sets = append(res.Sets, sets...)
		if qerr != nil {
			if qerr.Position > 0 {
				qerr.Position += utf8.RuneCountInString(sql[:st.Offset])
			}
			res.Error = qerr
			break
		}
	}
	t.nameTypes(db, res.Sets)
	res.Notices = append(closedNotices, sink.take()...)
	res.TxStatus = "idle"
	return res, nil
}

// resetPooled resets the session of a pooled connection before it goes back
// to the pool (own context: the caller's may be over): an open transaction
// rolled back, then DISCARD ALL (settings, role, temporary tables, prepared
// statements…). A connection that cannot be reset is closed: the pool drops
// it instead of handing its session state to the next user.
func resetPooled(conn *pgxpool.Conn) {
	pc := conn.Conn().PgConn()
	if pc.IsClosed() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
	defer cancel()
	if pc.TxStatus() != 'I' {
		_, _, _ = runSQL(ctx, pc, "ROLLBACK", 0)
	}
	if _, qerr, err := runSQL(ctx, pc, "DISCARD ALL", 0); err != nil || qerr != nil {
		_ = conn.Conn().Close(ctx)
	}
}

// noticeSink collects the notices of a pooled connection during a call.
type noticeSink struct {
	mu      sync.Mutex
	notices []string
}

func (s *noticeSink) add(n *pgconn.Notice) {
	s.mu.Lock()
	s.notices = append(s.notices, formatNotice(n))
	s.mu.Unlock()
}

func (s *noticeSink) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.notices
	s.notices = nil
	if n == nil {
		n = []string{}
	}
	return n
}

// collectNotices routes the notices of a pooled connection to a sink until
// stopNotices.
func (t *tab) collectNotices(pc *pgconn.PgConn) *noticeSink {
	s := &noticeSink{}
	t.mu.Lock()
	t.sinks[pc] = s
	t.mu.Unlock()
	return s
}

func (t *tab) stopNotices(pc *pgconn.PgConn) {
	t.mu.Lock()
	delete(t.sinks, pc)
	t.mu.Unlock()
}

// poolNotice is the notice handler of the pooled connections.
func (t *tab) poolNotice(pc *pgconn.PgConn, n *pgconn.Notice) {
	t.mu.Lock()
	s := t.sinks[pc]
	t.mu.Unlock()
	if s != nil {
		s.add(n)
	}
}
