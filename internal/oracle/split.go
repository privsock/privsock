package oracle

import (
	"privsock/internal/sqldb"
	"regexp"
	"strings"
)

// statement is one statement of a script.
type statement struct {
	sqldb.Statement
	PLSQL bool // PL/SQL block or unit: sent with its final ";"
}

// rePLSQL recognizes the statements that are PL/SQL (blocks, stored units):
// they end with a line holding only "/", not with ";".
var rePLSQL = regexp.MustCompile(`(?is)^(DECLARE|BEGIN|CREATE\s+(OR\s+REPLACE\s+)?((NON)?EDITIONABLE\s+)?(FUNCTION|PROCEDURE|PACKAGE|TRIGGER|TYPE|LIBRARY|JAVA)\b)`)

// reWithPLSQL recognizes the queries declaring PL/SQL functions (WITH
// FUNCTION / PROCEDURE): their inner ";" belong to them, they end with a "/"
// line; they are SQL (a final ";" is left out).
var reWithPLSQL = regexp.MustCompile(`(?is)^WITH\s+(FUNCTION|PROCEDURE)\b`)

// splitStatements splits a script the way SQL*Plus does: SQL statements end
// with ";" (or a "/" line), PL/SQL blocks and units with a line holding only
// "/" (their inner ";" belong to them), as do the queries declaring PL/SQL
// functions (WITH FUNCTION). Quotes ('…', q'[…]', nq'[…]', "…") and
// comments (--, /* */) are skipped. The ";" of SQL statements is dropped (the
// server refuses it), the one ending a PL/SQL block is kept.
func splitStatements(script string) []statement {
	var out []statement
	start := 0
	add := func(end int, plsql bool) {
		text := script[start:end]
		if onlyComments(text) {
			return
		}
		lead := len(text) - len(strings.TrimLeft(text, " \t\r\n"))
		sql := strings.TrimSpace(text)
		if !plsql {
			sql = strings.TrimSpace(strings.TrimSuffix(sql, ";"))
		}
		if sql != "" {
			out = append(out, statement{Statement: sqldb.Statement{SQL: sql, Offset: start + lead}, PLSQL: plsql})
		}
	}
	i := 0
	for i < len(script) {
		// A line holding only "/": end of the current statement.
		if (i == 0 || script[i-1] == '\n') && isSlashLine(script[i:]) {
			add(i, rePLSQL.MatchString(stripLeadingComments(script[start:i])))
			nl := strings.IndexByte(script[i:], '\n')
			if nl < 0 {
				i = len(script)
			} else {
				i += nl + 1
			}
			start = i
			continue
		}
		c := script[i]
		switch {
		case (c == 'q' || c == 'Q') && i+2 < len(script) && script[i+1] == '\'' && (i == 0 || !identByte(script[i-1])):
			i = skipQQuote(script, i)
		case (c == 'n' || c == 'N') && i+3 < len(script) && (script[i+1] == 'q' || script[i+1] == 'Q') && script[i+2] == '\'' &&
			(i == 0 || !identByte(script[i-1])):
			i = skipQQuote(script, i+1) // national q-quote
		case c == '\'' || c == '"':
			i = skipQuoted(script, i)
		case c == '-' && strings.HasPrefix(script[i:], "--"):
			if nl := strings.IndexByte(script[i:], '\n'); nl >= 0 {
				i += nl
			} else {
				i = len(script)
			}
		case c == '/' && strings.HasPrefix(script[i:], "/*"):
			if end := strings.Index(script[i+2:], "*/"); end >= 0 {
				i += end + 4
			} else {
				i = len(script)
			}
		case c == ';':
			if head := stripLeadingComments(script[start:i]); rePLSQL.MatchString(head) || reWithPLSQL.MatchString(head) {
				i++ // inside a PL/SQL unit: up to the "/" line
				continue
			}
			add(i, false)
			i++
			start = i
		default:
			i++
		}
	}
	add(len(script), rePLSQL.MatchString(stripLeadingComments(script[start:])))
	return out
}

func identByte(c byte) bool {
	return c == '_' || c == '$' || c == '#' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isSlashLine(s string) bool {
	line := s
	if nl := strings.IndexByte(s, '\n'); nl >= 0 {
		line = s[:nl]
	}
	return strings.TrimSpace(line) == "/"
}

// skipQuoted returns the index after a '…' or "…" string (doubled quotes).
func skipQuoted(s string, i int) int {
	q := s[i]
	i++
	for i < len(s) {
		if s[i] == q {
			if i+1 < len(s) && s[i+1] == q {
				i += 2
				continue
			}
			return i + 1
		}
		i++
	}
	return len(s)
}

// skipQQuote skips an alternative quoted string q'[…]' (any delimiter).
func skipQQuote(s string, i int) int {
	open := s[i+2]
	closeCh := map[byte]byte{'[': ']', '{': '}', '(': ')', '<': '>'}[open]
	if closeCh == 0 {
		closeCh = open
	}
	end := strings.Index(s[i+3:], string(closeCh)+"'")
	if end < 0 {
		return len(s)
	}
	return i + 3 + end + 2
}

func onlyComments(s string) bool { return strings.TrimSpace(stripLeadingComments(s)) == "" }

// stripLeadingComments removes the blanks and comments before the first word.
func stripLeadingComments(s string) string {
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		switch {
		case strings.HasPrefix(s, "--"):
			nl := strings.IndexByte(s, '\n')
			if nl < 0 {
				return ""
			}
			s = s[nl:]
		case strings.HasPrefix(s, "/*"):
			end := strings.Index(s, "*/")
			if end < 0 {
				return ""
			}
			s = s[end+2:]
		default:
			return s
		}
	}
}
