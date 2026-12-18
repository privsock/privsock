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
	code := false // the pending statement has more than blanks and comments
	for i < len(script) {
		c := script[i]
		// DELIMITER directive: a line of its own, handled by the client, at
		// the start of a statement only (as the mysql client: a line of a
		// pending statement is part of it); its argument is the first word.
		if lineStart && !code {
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
				if d := strings.Fields(script[j+10 : end]); len(d) > 0 {
					delim = d[0]
					i = end
					start = i
					continue
				}
			}
		}
		lineStart = false
		switch {
		case c == '\n':
			lineStart = true
			i++
		case c == '\'' || c == '"' || c == '`':
			code = true
			i = skipQuoted(script, i)
		case c == '#' || dashComment(script, i):
			if nl := strings.IndexByte(script[i:], '\n'); nl >= 0 {
				i += nl
			} else {
				i = len(script)
			}
		case c == '/' && strings.HasPrefix(script[i:], "/*"):
			code = code || strings.HasPrefix(script[i:], "/*!") // executable comment
			if end := strings.Index(script[i+2:], "*/"); end >= 0 {
				i += end + 4
			} else {
				i = len(script)
			}
		case strings.HasPrefix(script[i:], delim):
			add(i)
			i += len(delim)
			start = i
			code = false
		default:
			code = code || !isSpace(c)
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

// dashComment reports a "--" comment at s[i]: MySQL wants the second dash
// followed by a blank or a control character (a newline included), or the
// end of the text ("1--2" is a subtraction).
func dashComment(s string, i int) bool {
	return strings.HasPrefix(s[i:], "--") && (i+2 == len(s) || s[i+2] <= ' ')
}

// onlyComments reports whether a text has nothing but blanks and comments.
func onlyComments(s string) bool {
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case isSpace(c):
			i++
		case c == '#' || dashComment(s, i):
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
