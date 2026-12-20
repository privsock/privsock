package sqldb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"privsock/internal/i18n"
)

// RequireAll checks the required fields of an operation, given as pairs of
// value and field label (already translated, e.g. i18n.T("db.field_name"),
// so that scripts/i18n.py finds the key): the first empty value is reported.
func RequireAll(pairs ...string) error {
	for i := 0; i+1 < len(pairs); i += 2 {
		if strings.TrimSpace(pairs[i]) == "" {
			return i18n.Errorf("db.missing_required_field", pairs[i+1])
		}
	}
	return nil
}

// NoChanges is the script BuildSQL returns when an operation that compares
// with the server (alter_column, alter_role…) has nothing to change: a
// comment only, the same for every engine.
func NoChanges() string { return "-- " + i18n.T("db.no_changes") + "\n" }

// FormatValue is the text of a value of the data editor: a string, nil (SQL
// NULL, ok false), or a JSON number / boolean sent by the interface (numbers
// in plain decimal notation; booleans as "true" / "false", or "1" / "0" with
// numericBools for the servers without a boolean type).
func FormatValue(v any, numericBools bool) (text string, ok bool) {
	switch x := v.(type) {
	case nil:
		return "", false
	case string:
		return x, true
	case *string:
		if x == nil {
			return "", false
		}
		return *x, true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32), true
	case bool:
		switch {
		case numericBools && x:
			return "1", true
		case numericBools:
			return "0", true
		}
		return strconv.FormatBool(x), true
	default:
		return fmt.Sprint(x), true
	}
}

// OrderedKeys returns the keys of m in the order of the table columns
// (unknown names last, sorted), leaving out the names in skip.
func OrderedKeys(m map[string]any, columns []string, skip ...string) []string {
	keys := make([]string, 0, len(m))
	seen := map[string]bool{}
	for _, s := range skip {
		seen[s] = true
	}
	for _, c := range columns {
		if _, ok := m[c]; ok && !seen[c] {
			keys = append(keys, c)
			seen[c] = true
		}
	}
	var rest []string
	for k := range m {
		if !seen[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	return append(keys, rest...)
}

// IsConnError tells a network or connection failure (the connection is
// gone), as opposed to an error of the server (the session goes on) or a
// request refused by the driver. Context errors are not connection errors
// (context.DeadlineExceeded looks like a network timeout): the caller decides
// what a canceled statement did to its connection.
func IsConnError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var ne net.Error
	return errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) || errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) || errors.As(err, &ne)
}

// privilegeWord is a word of a privilege name (SELECT, CREATE, REPLICATION,
// READ_ONLY, BACKUP_ADMIN…).
var privilegeWord = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// Privilege normalizes the name of a system / global privilege written into
// a GRANT or REVOKE (upper case, single spaces) and checks it: words of
// letters, digits and underscores only, at most 5, none of the keywords that
// would change the statement (TO, FROM, WITH, IDENTIFIED, BY). Anything else
// (quotes, commas, semicolons…) is refused (db.invalid_privilege).
func Privilege(p string) (string, error) {
	words := strings.Fields(strings.ToUpper(p))
	ok := len(words) > 0 && len(words) <= 5
	for _, w := range words {
		switch {
		case !privilegeWord.MatchString(w):
			ok = false
		case w == "TO", w == "FROM", w == "WITH", w == "IDENTIFIED", w == "BY":
			ok = false
		}
	}
	if !ok {
		return "", i18n.Errorf("db.invalid_privilege", p)
	}
	return strings.Join(words, " "), nil
}

// QuoteColumns quotes, with quote, the entries of an index column list that
// are columns of the table (columns: their names), so that a name with
// spaces, quotes or parentheses is not taken for an expression; the other
// entries (expressions, "col DESC", prefixes) are kept as written.
func QuoteColumns(list, columns []string, quote func(string) string) []string {
	known := make(map[string]bool, len(columns))
	for _, c := range columns {
		known[c] = true
	}
	out := make([]string, len(list))
	for i, c := range list {
		if known[c] {
			out[i] = quote(c)
		} else {
			out[i] = c
		}
	}
	return out
}

// QuoteList quotes a column list with quote (ORDER BY, index definitions);
// expressions, written "(…)", stay as they are.
func QuoteList(cols []string, quote func(string) string) string {
	q := make([]string, len(cols))
	for i, c := range cols {
		if strings.HasPrefix(c, "(") {
			q[i] = c
		} else {
			q[i] = quote(c)
		}
	}
	return strings.Join(q, ", ")
}

// IndexColumn quotes, with quote, a column of an index being created;
// expressions (parentheses, spaces, operators, quotes, or one of the extra
// characters) and "col DESC" stay as written.
func IndexColumn(c string, quote func(string) string, extra string) string {
	c = strings.TrimSpace(c)
	if strings.ContainsAny(c, "() +-*/|:'\""+extra) {
		return c
	}
	return quote(c)
}

// IdentPart keeps the letters, digits and underscores of a name, up to a
// parenthesis (generated index names).
func IdentPart(s string) string {
	if i := strings.IndexByte(s, '('); i > 0 {
		s = s[:i]
	}
	return strings.Map(func(r rune) rune {
		if r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return -1
	}, s)
}

// Atoi64 reads the leading digits of a number written as text by a
// dictionary view (blanks around ignored; 0 without digits).
func Atoi64(s string) int64 {
	var n int64
	for _, c := range strings.TrimSpace(s) {
		if c < '0' || c > '9' {
			return n
		}
		n = n*10 + int64(c-'0')
	}
	return n
}

// Statement is a statement of a script split by an engine.
type Statement struct {
	SQL    string // text, trimmed, without the terminating semicolon
	Offset int    // byte offset of SQL in the script
}

// ScriptPosition turns a position in the statement (in characters, from 1;
// 0 = none) into the position in the script.
func (s Statement) ScriptPosition(script string, pos int) int {
	if pos <= 0 {
		return pos
	}
	return pos + utf8.RuneCountInString(script[:s.Offset])
}

var reEndTx = regexp.MustCompile(`(?i)^\s*(COMMIT|ROLLBACK)\b`)

// EndsTransaction tells a COMMIT or ROLLBACK typed in a console (not a
// ROLLBACK TO SAVEPOINT).
func EndsTransaction(stmt string) bool {
	return reEndTx.MatchString(stmt) && !strings.Contains(strings.ToUpper(stmt), "TO SAVEPOINT")
}

// Millis is a duration in milliseconds, to the microsecond (DurationMs).
func Millis(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// LimitClause pages a query with LIMIT / OFFSET (PostgreSQL, MySQL).
func LimitClause(limit, offset int) string {
	s := fmt.Sprintf("\nLIMIT %d", limit)
	if offset > 0 {
		s += fmt.Sprintf(" OFFSET %d", offset)
	}
	return s
}
