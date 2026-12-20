package pg

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// Introspection reads pg_catalog (one round trip per call: the queries of a
// call are sent as one batch).

const userSchemaFilter = `n.nspname !~ '^pg_toast' AND n.nspname !~ '^pg_temp_'`

// relKinds maps pg_class.relkind.
var relKinds = map[string]string{
	"r": "table", "p": "partitioned", "v": "view", "m": "matview", "S": "sequence", "f": "foreign",
}

var routineKinds = map[string]string{"f": "function", "p": "procedure", "a": "aggregate", "w": "window"}

// Databases lists the databases (templates excluded).
func (m *Manager) Databases(tabID string) ([]sqldb.Database, error) {
	pool, err := m.poolOf(tabID, "")
	if err != nil {
		return nil, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	rows, err := pool.Query(ctx, `
SELECT d.datname::text, pg_get_userbyid(d.datdba)::text, pg_encoding_to_char(d.encoding)::text,
       coalesce(d.datcollate::text, ''),
       CASE WHEN has_database_privilege(d.oid, 'CONNECT') THEN pg_database_size(d.oid) ELSE -1 END,
       coalesce(shobj_description(d.oid, 'pg_database'), ''), d.datallowconn
FROM pg_database d
WHERE NOT d.datistemplate
ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (sqldb.Database, error) {
		var d sqldb.Database
		err := r.Scan(&d.Name, &d.Owner, &d.Encoding, &d.Collation, &d.SizeBytes, &d.Comment, &d.AllowConn)
		return d, err
	})
}

// Schemas lists the schemas of a database (system ones flagged).
func (m *Manager) Schemas(tabID, db string) ([]sqldb.Schema, error) {
	pool, err := m.poolOf(tabID, db)
	if err != nil {
		return nil, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	rows, err := pool.Query(ctx, `
SELECT n.nspname::text, pg_get_userbyid(n.nspowner)::text, coalesce(obj_description(n.oid, 'pg_namespace'), ''),
       n.nspname IN ('pg_catalog', 'information_schema') AS system
FROM pg_namespace n
WHERE `+userSchemaFilter+`
ORDER BY system, 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (sqldb.Schema, error) {
		var s sqldb.Schema
		err := r.Scan(&s.Name, &s.Owner, &s.Comment, &s.System)
		return s, err
	})
}

// Objects lists the relations, routines and types of a schema.
func (m *Manager) Objects(tabID, db, schema string) (sqldb.SchemaObjects, error) {
	pool, err := m.poolOf(tabID, db)
	if err != nil {
		return sqldb.SchemaObjects{}, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	b := &pgx.Batch{}
	out := sqldb.SchemaObjects{Relations: []sqldb.Relation{}, Routines: []sqldb.Routine{}, Types: []string{}}
	b.Queue(`
SELECT c.relname::text, c.relkind::text, pg_get_userbyid(c.relowner)::text,
       coalesce(obj_description(c.oid, 'pg_class'), ''),
       CASE WHEN c.relkind IN ('r', 'm', 'f', 'p') AND c.reltuples >= 0 THEN c.reltuples::int8 ELSE -1 END,
       CASE WHEN c.relkind IN ('r', 'm', 'S') THEN pg_total_relation_size(c.oid)
            WHEN c.relkind = 'p' THEN (SELECT coalesce(sum(pg_total_relation_size(t.relid)), 0)::int8
                                       FROM pg_partition_tree(c.oid) t)
            ELSE -1 END
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')
ORDER BY 1`, schema).Query(func(rows pgx.Rows) error {
		var err error
		out.Relations, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (sqldb.Relation, error) {
			var x sqldb.Relation
			err := r.Scan(&x.Name, &x.Kind, &x.Owner, &x.Comment, &x.RowEstimate, &x.SizeBytes)
			x.Kind = relKinds[x.Kind]
			return x, err
		})
		return err
	})
	b.Queue(`
SELECT p.proname::text, p.prokind::text, pg_get_function_identity_arguments(p.oid),
       CASE WHEN p.prokind = 'p' THEN '' ELSE coalesce(pg_get_function_result(p.oid), '') END,
       l.lanname::text, pg_get_userbyid(p.proowner)::text, coalesce(obj_description(p.oid, 'pg_proc'), '')
FROM pg_proc p
JOIN pg_namespace n ON n.oid = p.pronamespace
JOIN pg_language l ON l.oid = p.prolang
WHERE n.nspname = $1
ORDER BY 1, 3`, schema).Query(func(rows pgx.Rows) error {
		var err error
		out.Routines, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (sqldb.Routine, error) {
			var x sqldb.Routine
			err := r.Scan(&x.Name, &x.Kind, &x.Arguments, &x.Returns, &x.Language, &x.Owner, &x.Comment)
			x.Kind = routineKinds[x.Kind]
			return x, err
		})
		return err
	})
	b.Queue(`
SELECT t.typname::text
FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
WHERE n.nspname = $1
  AND (t.typtype IN ('e', 'd', 'r')
       OR (t.typtype = 'c' AND EXISTS (SELECT 1 FROM pg_class c WHERE c.oid = t.typrelid AND c.relkind = 'c')))
ORDER BY 1`, schema).Query(func(rows pgx.Rows) error {
		var err error
		out.Types, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err := pool.SendBatch(ctx, b).Close(); err != nil {
		return sqldb.SchemaObjects{}, err
	}
	return out, nil
}

// relInfo is the identity of a relation.
type relInfo struct {
	OID        uint32
	Kind       string // relKinds value
	Comment    string
	PrimaryKey []string
	Columns    []string // in table order
}

// relInfo finds a relation and its primary key.
func relationInfo(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, schema, table string) (relInfo, error) {
	var r relInfo
	var kind string
	var oid int64
	err := q.QueryRow(ctx, `
SELECT c.oid::int8, c.relkind::text, coalesce(obj_description(c.oid, 'pg_class'), ''),
       ARRAY(SELECT a.attname::text
             FROM pg_index i
             CROSS JOIN LATERAL unnest(i.indkey) WITH ORDINALITY k(attnum, ord)
             JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.attnum
             WHERE i.indrelid = c.oid AND i.indisprimary
             ORDER BY k.ord),
       ARRAY(SELECT a.attname::text FROM pg_attribute a
             WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum)
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relname = $2`, schema, table).Scan(&oid, &kind, &r.Comment, &r.PrimaryKey, &r.Columns)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, i18n.Errorf("pg.relation_not_found", schema, table)
	}
	r.OID = uint32(oid)
	r.Kind = relKinds[kind]
	if r.Kind == "" {
		r.Kind = kind
	}
	if r.PrimaryKey == nil {
		r.PrimaryKey = []string{}
	}
	return r, err
}

// TableDetails describes a relation (columns, constraints, indexes, triggers).
func (m *Manager) TableDetails(tabID, db, schema, table string) (sqldb.TableDetails, error) {
	pool, err := m.poolOf(tabID, db)
	if err != nil {
		return sqldb.TableDetails{}, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	return tableDetails(ctx, pool, schema, table)
}

func tableDetails(ctx context.Context, pool *pgxpool.Pool, schema, table string) (sqldb.TableDetails, error) {
	info, err := relationInfo(ctx, pool, schema, table)
	if err != nil {
		return sqldb.TableDetails{}, err
	}
	d := sqldb.TableDetails{
		Schema: schema, Name: table, Kind: info.Kind, Comment: info.Comment, PrimaryKey: info.PrimaryKey,
		Columns: []sqldb.Column{}, Constraints: []sqldb.Constraint{}, Indexes: []sqldb.Index{}, Triggers: []sqldb.Trigger{},
	}
	oid := int64(info.OID)
	b := &pgx.Batch{}
	b.Queue(`
SELECT a.attname::text, format_type(a.atttypid, a.atttypmod), NOT a.attnotnull,
       coalesce(pg_get_expr(ad.adbin, ad.adrelid), ''), a.attidentity::text, a.attgenerated <> '',
       coalesce(col_description(a.attrelid, a.attnum), ''), a.attnum::int
FROM pg_attribute a
LEFT JOIN pg_attrdef ad ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
WHERE a.attrelid = $1::int8::oid AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY a.attnum`, oid).Query(func(rows pgx.Rows) error {
		var err error
		d.Columns, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (sqldb.Column, error) {
			var c sqldb.Column
			err := r.Scan(&c.Name, &c.Type, &c.Nullable, &c.Default, &c.Identity, &c.Generated, &c.Comment, &c.Position)
			switch c.Identity {
			case "a":
				c.Identity = "always"
			case "d":
				c.Identity = "by default"
			}
			return c, err
		})
		return err
	})
	b.Queue(`
SELECT c.conname::text, c.contype::text,
       ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY k(n, o)
             JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.n ORDER BY k.o),
       pg_get_constraintdef(c.oid, true), coalesce(fn.nspname::text, ''), coalesce(fc.relname::text, ''),
       ARRAY(SELECT a.attname::text FROM unnest(c.confkey) WITH ORDINALITY k(n, o)
             JOIN pg_attribute a ON a.attrelid = c.confrelid AND a.attnum = k.n ORDER BY k.o)
FROM pg_constraint c
LEFT JOIN pg_class fc ON fc.oid = c.confrelid
LEFT JOIN pg_namespace fn ON fn.oid = fc.relnamespace
WHERE c.conrelid = $1::int8::oid AND c.contype IN ('p', 'u', 'c', 'x', 'f')
ORDER BY CASE c.contype WHEN 'p' THEN 0 WHEN 'u' THEN 1 WHEN 'c' THEN 2 WHEN 'x' THEN 3 ELSE 4 END, 1`, oid).
		Query(func(rows pgx.Rows) error {
			var err error
			d.Constraints, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (sqldb.Constraint, error) {
				var c sqldb.Constraint
				err := r.Scan(&c.Name, &c.Kind, &c.Columns, &c.Definition, &c.RefSchema, &c.RefTable, &c.RefColumns)
				c.Kind = map[string]string{"p": "primary", "u": "unique", "c": "check", "x": "exclusion", "f": "foreign"}[c.Kind]
				if c.RefColumns == nil {
					c.RefColumns = []string{}
				}
				return c, err
			})
			return err
		})
	b.Queue(`
SELECT ic.relname::text,
       ARRAY(SELECT pg_get_indexdef(i.indexrelid, k, true) FROM generate_series(1, i.indnkeyatts::int) k),
       i.indisunique, i.indisprimary, am.amname::text, pg_get_indexdef(i.indexrelid)
FROM pg_index i
JOIN pg_class ic ON ic.oid = i.indexrelid
JOIN pg_am am ON am.oid = ic.relam
WHERE i.indrelid = $1::int8::oid
ORDER BY i.indisprimary DESC, 1`, oid).Query(func(rows pgx.Rows) error {
		var err error
		d.Indexes, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (sqldb.Index, error) {
			var x sqldb.Index
			err := r.Scan(&x.Name, &x.Columns, &x.Unique, &x.Primary, &x.Method, &x.Definition)
			return x, err
		})
		return err
	})
	b.Queue(`
SELECT t.tgname::text, pg_get_triggerdef(t.oid, true), t.tgenabled <> 'D'
FROM pg_trigger t
WHERE t.tgrelid = $1::int8::oid AND NOT t.tgisinternal
ORDER BY 1`, oid).Query(func(rows pgx.Rows) error {
		var err error
		d.Triggers, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (sqldb.Trigger, error) {
			var x sqldb.Trigger
			err := r.Scan(&x.Name, &x.Definition, &x.Enabled)
			return x, err
		})
		return err
	})
	if err := pool.SendBatch(ctx, b).Close(); err != nil {
		return sqldb.TableDetails{}, err
	}
	return d, nil
}

const roleQuery = `
SELECT r.rolname::text, r.rolsuper, r.rolcreatedb, r.rolcreaterole, r.rolinherit, r.rolcanlogin,
       r.rolreplication, r.rolbypassrls, r.rolconnlimit,
       CASE WHEN r.rolvaliduntil IS NULL OR r.rolvaliduntil = 'infinity' THEN ''
            ELSE to_char(r.rolvaliduntil AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"') END,
       ARRAY(SELECT DISTINCT g.rolname::text FROM pg_auth_members am JOIN pg_roles g ON g.oid = am.roleid
             WHERE am.member = r.oid ORDER BY 1),
       ARRAY(SELECT DISTINCT u.rolname::text FROM pg_auth_members am JOIN pg_roles u ON u.oid = am.member
             WHERE am.roleid = r.oid ORDER BY 1),
       coalesce(shobj_description(r.oid, 'pg_authid'), ''), r.rolname LIKE 'pg\_%'
FROM pg_roles r`

func scanRole(r pgx.CollectableRow) (sqldb.Role, error) {
	var x sqldb.Role
	err := r.Scan(&x.Name, &x.Superuser, &x.CreateDB, &x.CreateRole, &x.Inherit, &x.Login, &x.Replication,
		&x.BypassRLS, &x.ConnLimit, &x.ValidUntil, &x.MemberOf, &x.Members, &x.Comment, &x.System)
	if x.MemberOf == nil {
		x.MemberOf = []string{}
	}
	if x.Members == nil {
		x.Members = []string{}
	}
	return x, err
}

// Roles lists the roles of the server.
func (m *Manager) Roles(tabID string) ([]sqldb.Role, error) {
	pool, err := m.poolOf(tabID, "")
	if err != nil {
		return nil, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	rows, err := pool.Query(ctx, roleQuery+` ORDER BY r.rolname LIKE 'pg\_%', 1`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanRole)
}

// role reads a role (nil when it does not exist).
func role(ctx context.Context, pool *pgxpool.Pool, name string) (*sqldb.Role, error) {
	rows, err := pool.Query(ctx, roleQuery+` WHERE r.rolname = $1`, name)
	if err != nil {
		return nil, err
	}
	roles, err := pgx.CollectRows(rows, scanRole)
	if err != nil || len(roles) == 0 {
		return nil, err
	}
	return &roles[0], nil
}

// maxCompletionTables caps the tables sent to the SQL editor completion.
const maxCompletionTables = 2000

// Completion returns the schemas, tables and columns for the SQL editor.
func (m *Manager) Completion(tabID, db string) (sqldb.Completion, error) {
	pool, err := m.poolOf(tabID, db)
	if err != nil {
		return sqldb.Completion{}, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	out := sqldb.Completion{Schemas: []string{}, Tables: map[string][]string{}}
	b := &pgx.Batch{}
	b.Queue(`
SELECT n.nspname::text FROM pg_namespace n
WHERE ` + userSchemaFilter + ` AND n.nspname NOT IN ('pg_catalog', 'information_schema')
ORDER BY 1`).Query(func(rows pgx.Rows) error {
		var err error
		out.Schemas, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	b.Queue(`
SELECT n.nspname::text, c.relname::text,
       ARRAY(SELECT a.attname::text FROM pg_attribute a
             WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum),
       coalesce(array_position(current_schemas(false), n.nspname), 0)
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f') AND ` + userSchemaFilter + `
  AND n.nspname NOT IN ('pg_catalog', 'information_schema')
ORDER BY 4 = 0, 4, 1, 2
LIMIT ` + strconv.Itoa(maxCompletionTables)).Query(func(rows pgx.Rows) error {
		for rows.Next() {
			var schema, table string
			var cols []string
			var pathPos int
			if err := rows.Scan(&schema, &table, &cols, &pathPos); err != nil {
				return err
			}
			if cols == nil {
				cols = []string{}
			}
			out.Tables[schema+"."+table] = cols
			if _, ok := out.Tables[table]; pathPos > 0 && !ok {
				out.Tables[table] = cols
			}
		}
		return rows.Err()
	})
	if err := pool.SendBatch(ctx, b).Close(); err != nil {
		return sqldb.Completion{}, err
	}
	if out.Schemas == nil {
		out.Schemas = []string{}
	}
	return out, nil
}
