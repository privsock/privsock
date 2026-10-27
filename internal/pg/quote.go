package pg

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// quoteIdent quotes an identifier when needed (as quote_ident does: lower
// case simple names that are not keywords stay bare, for readable SQL).
func quoteIdent(name string) string {
	if isBareIdent(name) {
		return name
	}
	return pgx.Identifier{name}.Sanitize()
}

func isBareIdent(name string) bool {
	if name == "" || keywords[name] {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c == '_' || (c >= 'a' && c <= 'z'):
		case i > 0 && ((c >= '0' && c <= '9') || c == '$'):
		default:
			return false
		}
	}
	return true
}

// keywords are the PostgreSQL keywords that are not "unreserved" (reserved,
// type/function name and column name keywords): quoted when used as names.
var keywords = func() map[string]bool {
	m := map[string]bool{}
	for _, k := range strings.Fields(`all analyse analyze and any array as asc asymmetric both case cast check
collate column constraint create current_catalog current_date current_role current_time current_timestamp
current_user default deferrable desc distinct do else end except false fetch for foreign from grant group
having in initially intersect into lateral leading limit localtime localtimestamp not null offset on only or
order placing primary references returning select session_user some symmetric system_user table then to
trailing true union unique user using variadic when where window with
authorization binary collation concurrently cross current_schema freeze full ilike inner is isnull join left
like natural notnull outer overlaps right similar tablesample verbose
between bigint bit boolean char character coalesce dec decimal exists extract float greatest grouping inout
int integer interval json json_array json_arrayagg json_exists json_object json_objectagg json_query
json_scalar json_serialize json_table json_value least merge_action national nchar none normalize nullif
numeric out overlay position precision real row setof smallint substring time timestamp treat trim values
varchar xmlattributes xmlconcat xmlelement xmlexists xmlforest xmlnamespaces xmlparse xmlpi xmlroot
xmlserialize xmltable`) {
		m[k] = true
	}
	return m
}()

// qualify quotes schema.name ("" schema = name alone).
func qualify(schema, name string) string {
	if schema == "" {
		return quoteIdent(name)
	}
	return quoteIdent(schema) + "." + quoteIdent(name)
}

// quoteLiteral quotes a text literal: 'it”s'; with backslashes, the E”
// form (backslashes doubled) whatever standard_conforming_strings is.
func quoteLiteral(s string) string {
	s = strings.ReplaceAll(s, "\x00", "")
	q := "'" + strings.ReplaceAll(s, "'", "''") + "'"
	if strings.Contains(s, `\`) {
		return "E" + strings.ReplaceAll(q, `\`, `\\`)
	}
	return q
}

// literal turns a value of the data editor (string, nil = NULL, or a JSON
// number/boolean) into an SQL literal.
func literal(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		return quoteLiteral(x)
	case *string:
		if x == nil {
			return "NULL"
		}
		return quoteLiteral(*x)
	case float64:
		return quoteLiteral(strconv.FormatFloat(x, 'f', -1, 64))
	default:
		return quoteLiteral(fmt.Sprint(x))
	}
}
