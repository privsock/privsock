package mysql

import "strings"

// statement is one statement of a script, with its byte offset in it.
type statement struct {
	SQL    string
	Offset int
}

// splitStatements splits a script into statements the way the mysql client
// does: on the delimiter (";" by default) outside quotes ('…', "…", `…`) and
// comments (-- , #, /* */), with the DELIMITER directive changing it (to
// write procedure bodies containing ";"). Statements made only of blanks and
// comments are dropped; the delimiter is not part of the statement.
func splitStatements(script string) []statement {
	var out []statement
	delim := ";"
	start := 0
	add := func(end int) {
		text := script[start:end]
		if !onlyComments(text) {
			lead := len(text) - len(strings.TrimLeft(text, " \t\r\n"))
			out = append(out, statement{SQL: strings.TrimSpace(text), Offset: start + lead})
		}
	}
	i := 0
	lineStart := true
	for i < len(script) {
		c := script[i]
		// DELIMITER directive: a line of its own, handled by the client.
		if lineStart {
			j := i
			for j < len(script) && (script[j] == ' ' || script[j] == '\t') {
				j++
			}
			if len(script)-j >= 10 && strings.EqualFold(script[j:j+9], "DELIMITER") && (script[j+9] == ' ' || script[j+9] == '\t') {
				end := strings.IndexByte(script[j:], '\n')
				if end < 0 {
					end = len(script)
				} else {
					end += j
				}
				if d := strings.TrimSpace(script[j+10 : end]); d != "" {
					add(i)
					delim = d
				}
				i = end
				start = i
				continue
			}
		}
		lineStart = false
		switch {
		case c == '\n':
			lineStart = true
			i++
		case c == '\'' || c == '"' || c == '`':
			i = skipQuoted(script, i)
		case c == '#' || (c == '-' && strings.HasPrefix(script[i:], "--") && (i+2 == len(script) || isSpace(script[i+2]))):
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
		case strings.HasPrefix(script[i:], delim):
			add(i)
			i += len(delim)
			start = i
		default:
			i++
		}
	}
	add(len(script))
	return out
}

// skipQuoted returns the index after the quoted string starting at i
// (backslash escapes in '…' and "…", doubled quotes everywhere).
func skipQuoted(s string, i int) int {
	q := s[i]
	i++
	for i < len(s) {
		switch {
		case s[i] == '\\' && q != '`':
			i += 2
		case s[i] == q:
			if i+1 < len(s) && s[i+1] == q {
				i += 2
				continue
			}
			return i + 1
		default:
			i++
		}
	}
	return len(s)
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

// onlyComments reports whether a text has nothing but blanks and comments.
func onlyComments(s string) bool {
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case isSpace(c):
			i++
		case c == '#' || (c == '-' && strings.HasPrefix(s[i:], "--") && (i+2 == len(s) || isSpace(s[i+2]))):
			nl := strings.IndexByte(s[i:], '\n')
			if nl < 0 {
				return true
			}
			i += nl
		case c == '/' && strings.HasPrefix(s[i:], "/*") && !strings.HasPrefix(s[i:], "/*!"):
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return true
			}
			i += end + 4
		default:
			return false
		}
	}
	return true
}
