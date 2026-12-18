package pg

import "strings"

// statement is a statement of a script.
type statement struct {
	SQL    string // text, trimmed, without the terminating semicolon
	Offset int    // byte offset of SQL in the script
}

// splitStatements splits a script on the semicolons that end statements,
// like psql: quotes ('…', E'…', "…"), dollar quotes ($$…$$, $tag$…$tag$),
// comments (--, nested /* */), parentheses (the actions of CREATE RULE … DO
// ALSO (…; …)) and the BEGIN ATOMIC … END bodies of SQL functions are
// respected. Statements made only of comments are dropped.
func splitStatements(s string) []statement {
	var out []statement
	start := 0
	hasCode := false
	var words []string // first words of the statement, upper case
	depth := 0         // BEGIN/CASE … END nesting in CREATE FUNCTION/PROCEDURE
	parens := 0
	flush := func(end int) {
		if hasCode {
			text := s[start:end]
			lead := len(text) - len(strings.TrimLeft(text, " \t\r\n\f\v"))
			out = append(out, statement{SQL: strings.TrimSpace(text), Offset: start + lead})
		}
		start = end + 1
		hasCode = false
		words = nil
		depth = 0
		parens = 0
	}
	i := 0
	for i < len(s) {
		c := s[i]
		if end, kind := skipLiteral(s, i); kind != notLiteral {
			hasCode = hasCode || kind != literalComment
			i = end
			continue
		}
		switch {
		case c == '(':
			hasCode = true
			parens++
			i++
		case c == ')':
			hasCode = true
			if parens > 0 {
				parens--
			}
			i++
		case c == ';':
			if depth == 0 && parens == 0 {
				flush(i)
			}
			i++
		case isIdentStart(c):
			j := i
			for j < len(s) && isIdentChar(s[j]) {
				j++
			}
			hasCode = true
			w := strings.ToUpper(s[i:j])
			if len(words) < 4 {
				words = append(words, w)
			}
			if isRoutineDef(words) {
				switch w {
				case "BEGIN":
					depth++
				case "CASE":
					if depth > 0 {
						depth++
					}
				case "END":
					if depth > 0 {
						depth--
					}
				}
			}
			i = j
		default:
			if c != ' ' && c != '\t' && c != '\n' && c != '\r' && c != '\f' && c != '\v' {
				hasCode = true
			}
			i++
		}
	}
	flush(len(s))
	return out
}

// Kinds of skipLiteral.
const (
	notLiteral = iota
	literalComment
	literalString // '…', E'…', U&'…', $$…$$
	literalIdent  // "…"
)

// skipLiteral skips the comment, string, dollar-quoted string or quoted
// identifier starting at s[i]: the index after it and its kind (notLiteral,
// i unchanged, for anything else). Unterminated ones run to the end.
func skipLiteral(s string, i int) (int, int) {
	c := s[i]
	switch {
	case c == '-' && i+1 < len(s) && s[i+1] == '-':
		j := strings.IndexByte(s[i:], '\n')
		if j < 0 {
			return len(s), literalComment
		}
		return i + j + 1, literalComment
	case c == '/' && i+1 < len(s) && s[i+1] == '*':
		nesting := 1
		i += 2
		for i < len(s) && nesting > 0 {
			switch {
			case s[i] == '/' && i+1 < len(s) && s[i+1] == '*':
				nesting++
				i += 2
			case s[i] == '*' && i+1 < len(s) && s[i+1] == '/':
				nesting--
				i += 2
			default:
				i++
			}
		}
		return i, literalComment
	case c == '\'':
		escape := i > 0 && (s[i-1] == 'E' || s[i-1] == 'e') && (i < 2 || !isIdentChar(s[i-2]))
		i++
		for i < len(s) {
			if escape && s[i] == '\\' {
				i += 2
				continue
			}
			if s[i] == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i += 2
					continue
				}
				return i + 1, literalString
			}
			i++
		}
		return len(s), literalString
	case c == '"':
		i++
		for i < len(s) {
			if s[i] == '"' {
				if i+1 < len(s) && s[i+1] == '"' {
					i += 2
					continue
				}
				return i + 1, literalIdent
			}
			i++
		}
		return len(s), literalIdent
	case c == '$' && (i == 0 || !isIdentChar(s[i-1])):
		if tag := dollarTag(s[i:]); tag != "" {
			end := strings.Index(s[i+len(tag):], tag)
			if end < 0 {
				return len(s), literalString
			}
			return i + 2*len(tag) + end, literalString
		}
	}
	return i, notLiteral
}

// codeOnly is s with its comments and strings blanked out (quoted
// identifiers kept): keyword checks on it do not match a comment or a
// string ("COMMENT ON DATABASE d IS 'drop database d'").
func codeOnly(s string) string {
	b := []byte(s)
	for i := 0; i < len(s); {
		end, kind := skipLiteral(s, i)
		switch kind {
		case notLiteral:
			i++
			continue
		case literalComment, literalString:
			for j := i; j < end; j++ {
				if b[j] != '\n' {
					b[j] = ' '
				}
			}
		}
		i = end
	}
	return string(b)
}

// dollarTag returns the opening dollar quote at the start of s ("$$",
// "$body$"), or "" ($1 is a parameter, not a quote).
func dollarTag(s string) string {
	if len(s) < 2 || s[0] != '$' {
		return ""
	}
	if s[1] == '$' {
		return "$$"
	}
	if !isIdentStart(s[1]) {
		return ""
	}
	for j := 2; j < len(s); j++ {
		if s[j] == '$' {
			return s[:j+1]
		}
		if !isIdentChar(s[j]) || s[j] == '$' {
			return ""
		}
	}
	return ""
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isIdentChar(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9') || c == '$'
}

// isRoutineDef reports a CREATE [OR REPLACE] FUNCTION/PROCEDURE statement.
func isRoutineDef(words []string) bool {
	if len(words) < 2 || words[0] != "CREATE" {
		return false
	}
	if words[1] == "FUNCTION" || words[1] == "PROCEDURE" {
		return true
	}
	return len(words) >= 4 && words[1] == "OR" && words[2] == "REPLACE" &&
		(words[3] == "FUNCTION" || words[3] == "PROCEDURE")
}
