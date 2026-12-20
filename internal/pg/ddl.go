package pg

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// DDL returns the SQL that recreates an object. kind: database, schema,
// table, partitioned, view, matview, sequence, foreign, function (name =
// "fname(identity arguments)"), index, role.
func (m *Manager) DDL(tabID, db, kind, schema, name string) (string, error) {
	pool, err := m.poolOf(tabID, db)
	if err != nil {
		return "", err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	var out string
	switch kind {
	case "database":
		out, err = databaseDDL(ctx, pool, name)
	case "schema":
		out, err = schemaDDL(ctx, pool, name)
	case "table", "partitioned", "foreign":
		out, err = tableDDL(ctx, pool, schema, name)
	case "view", "matview":
		out, err = viewDDL(ctx, pool, schema, name)
	case "sequence":
		out, err = sequenceDDL(ctx, pool, schema, name)
	case "function", "procedure", "routine", "aggregate", "window":
		out, err = functionDDL(ctx, pool, schema, name)
	case "index":
		out, err = indexDDL(ctx, pool, schema, name)
	case "role":
		out, err = roleDDL(ctx, pool, name)
	default:
		return "", i18n.Errorf("pg.unsupported_object_type", kind)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", i18n.Errorf("pg.object_not_found", name)
	}
	return out, err
}

func commentSQL(kind, object, comment string) string {
	if comment == "" {
		return ""
	}
	return fmt.Sprintf("COMMENT ON %s %s IS %s;\n", kind, object, quoteLiteral(comment))
}

func databaseDDL(ctx context.Context, pool *pgxpool.Pool, name string) (string, error) {
	var owner, encoding, collate, ctype, comment string
	var connLimit int
	err := pool.QueryRow(ctx, `
SELECT pg_get_userbyid(d.datdba)::text, pg_encoding_to_char(d.encoding)::text,
       coalesce(d.datcollate::text, ''), coalesce(d.datctype::text, ''), d.datconnlimit,
       coalesce(shobj_description(d.oid, 'pg_database'), '')
FROM pg_database d WHERE d.datname = $1`, name).Scan(&owner, &encoding, &collate, &ctype, &connLimit, &comment)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "CREATE DATABASE %s\n    WITH OWNER = %s\n    TEMPLATE = template0\n    ENCODING = %s",
		quoteIdent(name), quoteIdent(owner), quoteLiteral(encoding))
	if collate != "" {
		fmt.Fprintf(&b, "\n    LC_COLLATE = %s", quoteLiteral(collate))
	}
	if ctype != "" {
		fmt.Fprintf(&b, "\n    LC_CTYPE = %s", quoteLiteral(ctype))
	}
	if connLimit != -1 {
		fmt.Fprintf(&b, "\n    CONNECTION LIMIT = %d", connLimit)
	}
	b.WriteString(";\n")
	b.WriteString(commentSQL("DATABASE", quoteIdent(name), comment))
	return b.String(), nil
}

func schemaDDL(ctx context.Context, pool *pgxpool.Pool, name string) (string, error) {
	var owner, comment string
	err := pool.QueryRow(ctx, `
SELECT pg_get_userbyid(n.nspowner)::text, coalesce(obj_description(n.oid, 'pg_namespace'), '')
FROM pg_namespace n WHERE n.nspname = $1`, name).Scan(&owner, &comment)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("CREATE SCHEMA %s AUTHORIZATION %s;\n", quoteIdent(name), quoteIdent(owner)) +
		commentSQL("SCHEMA", quoteIdent(name), comment), nil
}

func tableDDL(ctx context.Context, pool *pgxpool.Pool, schema, name string) (string, error) {
	d, err := tableDetails(ctx, pool, schema, name)
	if err != nil {
		return "", err
	}
	var persistence, partKey, parent, bound, server string
	var isPartition bool
	var ftOptions []string
	var collations []string
	err = pool.QueryRow(ctx, `
SELECT c.relpersistence::text, coalesce(pg_get_partkeydef(c.oid), ''), c.relispartition,
       coalesce((SELECT quote_ident(pn.nspname) || '.' || quote_ident(p.relname)
                 FROM pg_inherits i JOIN pg_class p ON p.oid = i.inhparent
                 JOIN pg_namespace pn ON pn.oid = p.relnamespace
                 WHERE i.inhrelid = c.oid LIMIT 1), ''),
       coalesce(pg_get_expr(c.relpartbound, c.oid), ''),
       coalesce((SELECT quote_ident(s.srvname) FROM pg_foreign_table f JOIN pg_foreign_server s ON s.oid = f.ftserver
                 WHERE f.ftrelid = c.oid), ''),
       coalesce((SELECT f.ftoptions::text[] FROM pg_foreign_table f WHERE f.ftrelid = c.oid), '{}'),
       ARRAY(SELECT CASE WHEN a.attcollation <> 0 AND a.attcollation <> t.typcollation
                         THEN quote_ident(co.collname) ELSE '' END
             FROM pg_attribute a JOIN pg_type t ON t.oid = a.atttypid
             LEFT JOIN pg_collation co ON co.oid = a.attcollation
             WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum)
FROM pg_class c WHERE c.oid = (SELECT c2.oid FROM pg_class c2 JOIN pg_namespace n ON n.oid = c2.relnamespace
                               WHERE n.nspname = $1 AND c2.relname = $2)`, schema, name).
		Scan(&persistence, &partKey, &isPartition, &parent, &bound, &server, &ftOptions, &collations)
	if err != nil {
		return "", err
	}
	qname := qualify(schema, name)
	var b strings.Builder
	create := "CREATE TABLE"
	switch {
	case d.Kind == "foreign":
		create = "CREATE FOREIGN TABLE"
	case persistence == "u":
		create = "CREATE UNLOGGED TABLE"
	}
	if isPartition && parent != "" {
		fmt.Fprintf(&b, "%s %s PARTITION OF %s\n    %s", create, qname, parent, bound)
		if partKey != "" {
			fmt.Fprintf(&b, "\n    PARTITION BY %s", partKey)
		}
		b.WriteString(";\n")
	} else {
		fmt.Fprintf(&b, "%s %s (\n", create, qname)
		var lines []string
		for i, c := range d.Columns {
			line := "    " + quoteIdent(c.Name) + " " + c.Type
			if i < len(collations) && collations[i] != "" {
				line += " COLLATE " + collations[i]
			}
			switch {
			case c.Generated:
				line += " GENERATED ALWAYS AS (" + c.Default + ") STORED"
			case c.Identity == "always":
				line += " GENERATED ALWAYS AS IDENTITY"
			case c.Identity == "by default":
				line += " GENERATED BY DEFAULT AS IDENTITY"
			case c.Default != "":
				line += " DEFAULT " + c.Default
			}
			if !c.Nullable {
				line += " NOT NULL"
			}
			lines = append(lines, line)
		}
		for _, c := range d.Constraints {
			lines = append(lines, "    CONSTRAINT "+quoteIdent(c.Name)+" "+c.Definition)
		}
		b.WriteString(strings.Join(lines, ",\n"))
		b.WriteString("\n)")
		if partKey != "" {
			b.WriteString("\nPARTITION BY " + partKey)
		}
		if d.Kind == "foreign" && server != "" {
			b.WriteString("\nSERVER " + server)
			if len(ftOptions) > 0 {
				b.WriteString("\nOPTIONS (" + formatOptions(ftOptions) + ")")
			}
		}
		b.WriteString(";\n")
	}
	backing := map[string]bool{}
	for _, c := range d.Constraints {
		if c.Kind == "primary" || c.Kind == "unique" || c.Kind == "exclusion" {
			backing[c.Name] = true
		}
	}
	var extra strings.Builder
	for _, ix := range d.Indexes {
		if !backing[ix.Name] && !ix.Primary {
			extra.WriteString(ix.Definition + ";\n")
		}
	}
	for _, t := range d.Triggers {
		extra.WriteString(t.Definition + ";\n")
		if !t.Enabled {
			fmt.Fprintf(&extra, "ALTER TABLE %s DISABLE TRIGGER %s;\n", qname, quoteIdent(t.Name))
		}
	}
	commentKind := "TABLE"
	if d.Kind == "foreign" {
		commentKind = "FOREIGN TABLE"
	}
	extra.WriteString(commentSQL(commentKind, qname, d.Comment))
	for _, c := range d.Columns {
		extra.WriteString(commentSQL("COLUMN", qname+"."+quoteIdent(c.Name), c.Comment))
	}
	if extra.Len() > 0 {
		b.WriteString("\n")
		b.WriteString(extra.String())
	}
	return b.String(), nil
}

// formatOptions formats "key=value" options as key 'value'.
func formatOptions(opts []string) string {
	parts := make([]string, len(opts))
	for i, o := range opts {
		k, v, _ := strings.Cut(o, "=")
		parts[i] = quoteIdent(k) + " " + quoteLiteral(v)
	}
	return strings.Join(parts, ", ")
}

func viewDDL(ctx context.Context, pool *pgxpool.Pool, schema, name string) (string, error) {
	d, err := tableDetails(ctx, pool, schema, name)
	if err != nil {
		return "", err
	}
	var def string
	if err := pool.QueryRow(ctx, `SELECT pg_get_viewdef($1::regclass, true)`, qualify(schema, name)).Scan(&def); err != nil {
		return "", err
	}
	def = strings.TrimRight(strings.TrimSpace(def), ";")
	qname := qualify(schema, name)
	var b strings.Builder
	kind := "VIEW"
	if d.Kind == "matview" {
		kind = "MATERIALIZED VIEW"
		fmt.Fprintf(&b, "CREATE MATERIALIZED VIEW %s AS\n%s\nWITH DATA;\n", qname, def)
	} else {
		fmt.Fprintf(&b, "CREATE OR REPLACE VIEW %s AS\n%s;\n", qname, def)
	}
	var extra strings.Builder
	for _, ix := range d.Indexes {
		extra.WriteString(ix.Definition + ";\n")
	}
	for _, t := range d.Triggers {
		extra.WriteString(t.Definition + ";\n")
	}
	extra.WriteString(commentSQL(kind, qname, d.Comment))
	for _, c := range d.Columns {
		extra.WriteString(commentSQL("COLUMN", qname+"."+quoteIdent(c.Name), c.Comment))
	}
	if extra.Len() > 0 {
		b.WriteString("\n" + extra.String())
	}
	return b.String(), nil
}

func sequenceDDL(ctx context.Context, pool *pgxpool.Pool, schema, name string) (string, error) {
	var typ, comment string
	var start, inc, minv, maxv, cache int64
	var cycle bool
	err := pool.QueryRow(ctx, `
SELECT format_type(s.seqtypid, NULL), s.seqstart, s.seqincrement, s.seqmin, s.seqmax, s.seqcache, s.seqcycle,
       coalesce(obj_description(c.oid, 'pg_class'), '')
FROM pg_sequence s JOIN pg_class c ON c.oid = s.seqrelid JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relname = $2`, schema, name).Scan(&typ, &start, &inc, &minv, &maxv, &cache, &cycle, &comment)
	if err != nil {
		return "", err
	}
	qname := qualify(schema, name)
	cyc := "NO CYCLE"
	if cycle {
		cyc = "CYCLE"
	}
	return fmt.Sprintf("CREATE SEQUENCE %s\n    AS %s\n    INCREMENT BY %d\n    MINVALUE %d\n    MAXVALUE %d\n    START WITH %d\n    CACHE %d\n    %s;\n",
		qname, typ, inc, minv, maxv, start, cache, cyc) + commentSQL("SEQUENCE", qname, comment), nil
}

// splitRoutine splits "fname(arguments)" (arguments = "" when absent).
func splitRoutine(name string) (fname, args string, hasArgs bool) {
	i := strings.IndexByte(name, '(')
	if i < 0 || !strings.HasSuffix(name, ")") {
		return name, "", false
	}
	return name[:i], name[i+1 : len(name)-1], true
}

func functionDDL(ctx context.Context, pool *pgxpool.Pool, schema, name string) (string, error) {
	fname, args, hasArgs := splitRoutine(name)
	var def, kind, identity, comment string
	err := pool.QueryRow(ctx, `
SELECT CASE WHEN p.prokind = 'a' THEN '' ELSE pg_get_functiondef(p.oid) END, p.prokind::text,
       pg_get_function_identity_arguments(p.oid), coalesce(obj_description(p.oid, 'pg_proc'), '')
FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE n.nspname = $1 AND p.proname = $2 AND (NOT $3 OR pg_get_function_identity_arguments(p.oid) = $4)
ORDER BY p.oid LIMIT 1`, schema, fname, hasArgs, args).Scan(&def, &kind, &identity, &comment)
	if err != nil {
		return "", err
	}
	if kind == "a" {
		return "", i18n.Error("pg.definition_aggregates_not_available")
	}
	def = strings.TrimRight(def, " \n") + ";\n"
	word := "FUNCTION"
	if kind == "p" {
		word = "PROCEDURE"
	}
	return def + commentSQL(word, qualify(schema, fname)+"("+identity+")", comment), nil
}

func indexDDL(ctx context.Context, pool *pgxpool.Pool, schema, name string) (string, error) {
	var def, comment string
	err := pool.QueryRow(ctx, `
SELECT pg_get_indexdef(c.oid), coalesce(obj_description(c.oid, 'pg_class'), '')
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relname = $2 AND c.relkind IN ('i', 'I')`, schema, name).Scan(&def, &comment)
	if err != nil {
		return "", err
	}
	return def + ";\n" + commentSQL("INDEX", qualify(schema, name), comment), nil
}

func roleDDL(ctx context.Context, pool *pgxpool.Pool, name string) (string, error) {
	r, err := role(ctx, pool, name)
	if err != nil {
		return "", err
	}
	if r == nil {
		return "", pgx.ErrNoRows
	}
	attrs := []string{
		flag(r.Login, "LOGIN", "NOLOGIN"),
		flag(r.Superuser, "SUPERUSER", "NOSUPERUSER"),
		flag(r.CreateDB, "CREATEDB", "NOCREATEDB"),
		flag(r.CreateRole, "CREATEROLE", "NOCREATEROLE"),
		flag(r.Inherit, "INHERIT", "NOINHERIT"),
		flag(r.Replication, "REPLICATION", "NOREPLICATION"),
		flag(r.BypassRLS, "BYPASSRLS", "NOBYPASSRLS"),
		fmt.Sprintf("CONNECTION LIMIT %d", r.ConnLimit),
	}
	if r.ValidUntil != "" {
		attrs = append(attrs, "VALID UNTIL "+quoteLiteral(r.ValidUntil))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "CREATE ROLE %s WITH\n    %s;\n", quoteIdent(r.Name), strings.Join(attrs, "\n    "))
	for _, g := range r.MemberOf {
		fmt.Fprintf(&b, "GRANT %s TO %s;\n", quoteIdent(g), quoteIdent(r.Name))
	}
	b.WriteString(commentSQL("ROLE", quoteIdent(r.Name), r.Comment))
	return b.String(), nil
}

func flag(on bool, yes, no string) string {
	if on {
		return yes
	}
	return no
}
