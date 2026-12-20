package oracle

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/sijms/go-ora/v2/network"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// queryRows runs a dictionary query and calls fn for each row, the values
// formatted as text ("" for NULL).
func queryRows(ctx context.Context, q querier, query string, args []any, fn func(cols []string, null []bool)) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	names, _ := rows.Columns()
	vals := make([]any, len(names))
	ptrs := make([]any, len(names))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	cols := make([]string, len(names))
	null := make([]bool, len(names))
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		for i, v := range vals {
			if s := textValue(v); s != nil {
				cols[i], null[i] = *s, false
			} else {
				cols[i], null[i] = "", true
			}
		}
		fn(cols, null)
	}
	return rows.Err()
}

// metaQueries runs dictionary queries one after the other and keeps the
// first error: the following ones are skipped. A failing query must not
// leave a silently incomplete description (an index or a foreign key
// missing from the explorer reads as "there is none").
type metaQueries struct {
	ctx context.Context
	q   querier
	err error
}

func (r *metaQueries) rows(query string, args []any, fn func(cols []string, null []bool)) {
	if r.err == nil {
		r.err = queryRows(r.ctx, r.q, query, args, fn)
	}
}

// missingView tells an ORA-00942 (table or view does not exist): a
// dictionary view of a later release.
func missingView(err error) bool {
	var oe *network.OracleError
	return errors.As(err, &oe) && oe.ErrCode == 942
}

// metaError reports an error of a dictionary query: a refusal of the proxy
// (opening a connection) as such, a timeout, an error of the server, a lost
// connection, or a request the driver refused.
func metaError(err error) error {
	var pr *proxyRefusedError
	if errors.As(err, &pr) {
		return connectError(err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return i18n.Error("db.statement_timeout")
	}
	if q := toQueryError(err, ""); q != nil {
		return i18n.Errorf("oracle.server_error", q.Message)
	}
	if isConnError(err) {
		return i18n.Errorf("oracle.connection_lost", err)
	}
	return i18n.Errorf("oracle.request_failed", err)
}

// invalidIdentifier tells ORA-00904 (a column the server does not have).
func invalidIdentifier(err error) bool {
	var oe *network.OracleError
	return errors.As(err, &oe) && oe.ErrCode == 904
}

// Databases returns the service the tab is connected to (the only database).
func (m *Manager) Databases(tabID string) ([]sqldb.Database, error) {
	t, err := m.tabs.Get(tabID)
	if err != nil {
		return nil, err
	}
	pool, err := t.db()
	if err != nil {
		return nil, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	d := sqldb.Database{Name: t.params.Database, SizeBytes: -1, AllowConn: true}
	// Informative only: the database is listed without them.
	_ = pool.QueryRowContext(ctx, `SELECT value FROM nls_database_parameters WHERE parameter = 'NLS_CHARACTERSET'`).Scan(&d.Encoding)
	_ = pool.QueryRowContext(ctx, `SELECT value FROM nls_database_parameters WHERE parameter = 'NLS_SORT'`).Scan(&d.Collation)
	return []sqldb.Database{d}, nil
}

// Schemas lists the users of the database (the schemas), the ones maintained
// by Oracle marked as system (12c+).
func (m *Manager) Schemas(tabID, db string) ([]sqldb.Schema, error) {
	pool, err := m.poolOf(tabID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	out := []sqldb.Schema{}
	err = queryRows(ctx, pool, `SELECT username, oracle_maintained FROM all_users ORDER BY username`, nil, func(c []string, _ []bool) {
		out = append(out, sqldb.Schema{Name: c[0], System: c[1] == "Y"})
	})
	if err != nil {
		// Before 12c: no oracle_maintained column.
		out = out[:0]
		err = queryRows(ctx, pool, `SELECT username FROM all_users ORDER BY username`, nil, func(c []string, _ []bool) {
			out = append(out, sqldb.Schema{Name: c[0], System: systemSchema(c[0])})
		})
	}
	if err != nil {
		return nil, metaError(err)
	}
	return out, nil
}

func systemSchema(name string) bool {
	switch name {
	case "SYS", "SYSTEM", "XDB", "OUTLN", "DBSNMP", "APPQOSSYS", "AUDSYS", "CTXSYS", "DVSYS", "GSMADMIN_INTERNAL",
		"LBACSYS", "MDSYS", "OJVMSYS", "OLAPSYS", "ORDDATA", "ORDSYS", "WMSYS", "ANONYMOUS", "GGSYS", "DBSFWUSER":
		return true
	}
	return false
}

// Objects lists the tables, views, materialized views, sequences, routines
// (functions, procedures, packages) and types of a schema.
func (m *Manager) Objects(tabID, db, schema string) (sqldb.SchemaObjects, error) {
	pool, err := m.poolOf(tabID)
	if err != nil {
		return sqldb.SchemaObjects{}, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	out := sqldb.SchemaObjects{Relations: []sqldb.Relation{}, Routines: []sqldb.Routine{}, Types: []string{}}
	run := &metaQueries{ctx: ctx, q: pool}
	comments := map[string]string{}
	run.rows(`SELECT table_name, comments FROM all_tab_comments WHERE owner = :1 AND comments IS NOT NULL`, []any{schema},
		func(c []string, _ []bool) { comments[c[0]] = c[1] })
	mviews := map[string]bool{}
	run.rows(`SELECT mview_name FROM all_mviews WHERE owner = :1`, []any{schema}, func(c []string, _ []bool) { mviews[c[0]] = true })
	run.rows(`SELECT table_name, num_rows FROM all_tables WHERE owner = :1 AND nested = 'NO' AND secondary = 'N' ORDER BY table_name`,
		[]any{schema}, func(c []string, null []bool) {
			if mviews[c[0]] {
				return // the container table of a materialized view
			}
			r := sqldb.Relation{Name: c[0], Kind: "table", Comment: comments[c[0]], RowEstimate: -1, SizeBytes: -1}
			if !null[1] {
				r.RowEstimate = sqldb.Atoi64(c[1])
			}
			out.Relations = append(out.Relations, r)
		})
	run.rows(`SELECT view_name FROM all_views WHERE owner = :1 ORDER BY view_name`, []any{schema}, func(c []string, _ []bool) {
		out.Relations = append(out.Relations, sqldb.Relation{Name: c[0], Kind: "view", Comment: comments[c[0]], RowEstimate: -1, SizeBytes: -1})
	})
	for name := range mviews {
		out.Relations = append(out.Relations, sqldb.Relation{Name: name, Kind: "matview", Comment: comments[name], RowEstimate: -1, SizeBytes: -1})
	}
	run.rows(`SELECT sequence_name FROM all_sequences WHERE sequence_owner = :1 ORDER BY sequence_name`, []any{schema}, func(c []string, _ []bool) {
		out.Relations = append(out.Relations, sqldb.Relation{Name: c[0], Kind: "sequence", RowEstimate: -1, SizeBytes: -1})
	})
	sort.SliceStable(out.Relations, func(i, j int) bool { return out.Relations[i].Name < out.Relations[j].Name })

	args := map[string]string{}
	returns := map[string]string{}
	run.rows(`SELECT object_name, argument_name, in_out, data_type, position FROM all_arguments
		WHERE owner = :1 AND package_name IS NULL AND data_level = 0 ORDER BY object_name, overload, sequence`, []any{schema},
		func(c []string, null []bool) {
			if c[4] == "0" || null[1] { // the return value of a function
				if c[4] == "0" {
					returns[c[0]] = c[3]
				}
				return
			}
			a := c[1] + " " + strings.ReplaceAll(c[2], "/", " ") + " " + c[3]
			if args[c[0]] != "" {
				a = args[c[0]] + ", " + a
			}
			args[c[0]] = a
		})
	run.rows(`SELECT object_name, object_type, status FROM all_objects
		WHERE owner = :1 AND object_type IN ('FUNCTION', 'PROCEDURE', 'PACKAGE') ORDER BY object_name`, []any{schema},
		func(c []string, _ []bool) {
			r := sqldb.Routine{Name: c[0], Kind: strings.ToLower(c[1]), Arguments: args[c[0]], Returns: returns[c[0]], Language: "plsql", Owner: schema}
			if c[2] != "VALID" {
				r.Comment = strings.ToLower(c[2])
			}
			out.Routines = append(out.Routines, r)
		})
	run.rows(`SELECT type_name FROM all_types WHERE owner = :1 ORDER BY type_name`, []any{schema}, func(c []string, _ []bool) {
		out.Types = append(out.Types, c[0])
	})
	if run.err != nil {
		return sqldb.SchemaObjects{}, metaError(run.err)
	}
	return out, nil
}

// TableDetails describes a table, view or materialized view.
func (m *Manager) TableDetails(tabID, db, schema, table string) (sqldb.TableDetails, error) {
	pool, err := m.poolOf(tabID)
	if err != nil {
		return sqldb.TableDetails{}, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	return tableDetails(ctx, pool, schema, table)
}

func tableDetails(ctx context.Context, q querier, schema, table string) (sqldb.TableDetails, error) {
	d := sqldb.TableDetails{Schema: schema, Name: table, Columns: []sqldb.Column{}, Constraints: []sqldb.Constraint{}, Indexes: []sqldb.Index{}, Triggers: []sqldb.Trigger{}, PrimaryKey: []string{}}
	err := queryRows(ctx, q, `SELECT object_type FROM all_objects WHERE owner = :1 AND object_name = :2
		AND object_type IN ('TABLE', 'VIEW', 'MATERIALIZED VIEW') ORDER BY DECODE(object_type, 'MATERIALIZED VIEW', 0, 1)`,
		[]any{schema, table}, func(c []string, _ []bool) {
			if d.Kind != "" {
				return
			}
			d.Kind = map[string]string{"TABLE": "table", "VIEW": "view", "MATERIALIZED VIEW": "matview"}[c[0]]
		})
	if err != nil {
		return d, metaError(err)
	}
	if d.Kind == "" {
		return d, i18n.Errorf("oracle.table_not_found", schema, table)
	}
	run := &metaQueries{ctx: ctx, q: q}
	if err := tableColumns(run, &d); err != nil {
		return d, err
	}
	if err := tableConstraints(run, &d); err != nil {
		return d, err
	}
	tableIndexes(run, &d)
	tableTriggers(run, &d)
	if run.err != nil {
		return d, metaError(run.err)
	}
	return d, nil
}

// tableColumns reads the comments and the columns of a table; an error stops
// the description (already explained by metaError).
func tableColumns(run *metaQueries, d *sqldb.TableDetails) error {
	ctx, q, schema, table := run.ctx, run.q, d.Schema, d.Name
	run.rows(`SELECT comments FROM all_tab_comments WHERE owner = :1 AND table_name = :2`, []any{schema, table},
		func(c []string, _ []bool) { d.Comment = c[0] })

	colComments := map[string]string{}
	run.rows(`SELECT column_name, comments FROM all_col_comments WHERE owner = :1 AND table_name = :2 AND comments IS NOT NULL`,
		[]any{schema, table}, func(c []string, _ []bool) { colComments[c[0]] = c[1] })
	if run.err != nil {
		return metaError(run.err)
	}
	identity := map[string]string{}
	// all_tab_identity_cols: 12c+; before, no identity columns.
	if err := queryRows(ctx, q, `SELECT column_name, generation_type FROM all_tab_identity_cols WHERE owner = :1 AND table_name = :2`,
		[]any{schema, table}, func(c []string, _ []bool) { identity[c[0]] = strings.ToLower(c[1]) }); err != nil && !missingView(err) {
		return metaError(err)
	}
	err := queryRows(ctx, q, `SELECT column_name, data_type, data_length, data_precision, data_scale, char_length, char_used,
		nullable, data_default, column_id, virtual_column
		FROM all_tab_cols WHERE owner = :1 AND table_name = :2 AND hidden_column = 'NO' ORDER BY column_id`,
		[]any{schema, table}, func(c []string, null []bool) {
			col := sqldb.Column{Name: c[0], Type: columnType(c, null), Nullable: c[7] == "Y", Comment: colComments[c[0]], Position: int(sqldb.Atoi64(c[9]))}
			if !null[8] {
				col.Default = strings.TrimSpace(c[8])
			}
			if g, ok := identity[c[0]]; ok {
				col.Identity, col.Default = g, ""
			}
			col.Generated = c[10] == "YES"
			d.Columns = append(d.Columns, col)
		})
	if err != nil {
		return metaError(err)
	}
	return nil
}

// tableConstraints reads the constraints with their columns (the primary
// key too); the referenced columns of the foreign keys go through run.
func tableConstraints(run *metaQueries, d *sqldb.TableDetails) error {
	ctx, q, schema, table := run.ctx, run.q, d.Schema, d.Name
	type cons struct {
		sqldb.Constraint
		refOwner, refName string
	}
	byName := map[string]*cons{}
	var order []string
	consQuery := `SELECT c.constraint_name, c.constraint_type, %s, c.r_owner, c.r_constraint_name, cc.column_name
		FROM all_constraints c LEFT JOIN all_cons_columns cc ON cc.owner = c.owner AND cc.constraint_name = c.constraint_name
		WHERE c.owner = :1 AND c.table_name = :2 AND c.constraint_type IN ('P', 'U', 'R', 'C')
		ORDER BY c.constraint_name, cc.position`
	scan := func(c []string, null []bool) {
		k := byName[c[0]]
		if k == nil {
			kind := map[string]string{"P": "primary", "U": "unique", "R": "foreign", "C": "check"}[c[1]]
			k = &cons{Constraint: sqldb.Constraint{Name: c[0], Kind: kind, Columns: []string{}, RefColumns: []string{}}, refOwner: c[3], refName: c[4]}
			if kind == "check" {
				k.Definition = "CHECK (" + c[2] + ")"
			}
			byName[c[0]] = k
			order = append(order, c[0])
		}
		if !null[5] {
			k.Columns = append(k.Columns, c[5])
		}
	}
	// search_condition_vc: 12.2+; search_condition (LONG) before. Any other
	// failure is reported: without the primary key the data editor would
	// fall back to ROWID.
	if err := queryRows(ctx, q, fmt.Sprintf(consQuery, "c.search_condition_vc"), []any{schema, table}, scan); err != nil {
		if !invalidIdentifier(err) {
			return metaError(err)
		}
		byName, order = map[string]*cons{}, nil
		if err := queryRows(ctx, q, fmt.Sprintf(consQuery, "c.search_condition"), []any{schema, table}, scan); err != nil {
			return metaError(err)
		}
	}
	for _, n := range order {
		k := byName[n]
		// NOT NULL constraints are checks too: shown as the column's nullability.
		if k.Kind == "check" && strings.HasSuffix(strings.ToUpper(k.Definition), "IS NOT NULL)") && len(k.Columns) == 1 {
			continue
		}
		switch k.Kind {
		case "primary":
			d.PrimaryKey = k.Columns
			k.Definition = "PRIMARY KEY (" + sqldb.QuoteList(k.Columns, QuoteIdent) + ")"
		case "unique":
			k.Definition = "UNIQUE (" + sqldb.QuoteList(k.Columns, QuoteIdent) + ")"
		case "foreign":
			k.RefSchema = k.refOwner
			run.rows(`SELECT c.table_name, cc.column_name FROM all_constraints c
				JOIN all_cons_columns cc ON cc.owner = c.owner AND cc.constraint_name = c.constraint_name
				WHERE c.owner = :1 AND c.constraint_name = :2 ORDER BY cc.position`, []any{k.refOwner, k.refName}, func(c []string, _ []bool) {
				k.RefTable = c[0]
				k.RefColumns = append(k.RefColumns, c[1])
			})
			k.Definition = "FOREIGN KEY (" + sqldb.QuoteList(k.Columns, QuoteIdent) + ") REFERENCES " + qualify(k.RefSchema, k.RefTable) + " (" + sqldb.QuoteList(k.RefColumns, QuoteIdent) + ")"
		}
		d.Constraints = append(d.Constraints, k.Constraint)
	}
	return nil
}

// tableIndexes reads the indexes (after the constraints: the primary key's
// index is flagged).
func tableIndexes(run *metaQueries, d *sqldb.TableDetails) {
	schema, table := d.Schema, d.Name
	idx := map[string]*sqldb.Index{}
	var idxOrder []string
	run.rows(`SELECT i.index_name, i.uniqueness, i.index_type, ic.column_name, e.column_expression
		FROM all_indexes i JOIN all_ind_columns ic ON ic.index_owner = i.owner AND ic.index_name = i.index_name
		LEFT JOIN all_ind_expressions e ON e.index_owner = ic.index_owner AND e.index_name = ic.index_name AND e.column_position = ic.column_position
		WHERE i.table_owner = :1 AND i.table_name = :2 ORDER BY i.index_name, ic.column_position`, []any{schema, table},
		func(c []string, null []bool) {
			ix := idx[c[0]]
			if ix == nil {
				ix = &sqldb.Index{Name: c[0], Unique: c[1] == "UNIQUE", Method: strings.ToLower(c[2]), Columns: []string{}}
				idx[c[0]] = ix
				idxOrder = append(idxOrder, c[0])
			}
			col := c[3]
			if !null[4] {
				col = "(" + strings.TrimSpace(c[4]) + ")"
			}
			ix.Columns = append(ix.Columns, col)
		})
	for _, n := range idxOrder {
		ix := idx[n]
		for _, k := range d.Constraints {
			if k.Kind == "primary" && k.Name == ix.Name {
				ix.Primary = true
			}
		}
		kw := "CREATE INDEX "
		if ix.Unique {
			kw = "CREATE UNIQUE INDEX "
		}
		ix.Definition = kw + qualify(schema, ix.Name) + " ON " + qualify(schema, table) + " (" + sqldb.QuoteList(ix.Columns, QuoteIdent) + ")"
		d.Indexes = append(d.Indexes, *ix)
	}
}

// tableTriggers reads the triggers.
func tableTriggers(run *metaQueries, d *sqldb.TableDetails) {
	schema, table := d.Schema, d.Name
	run.rows(`SELECT trigger_name, trigger_type, triggering_event, status FROM all_triggers
		WHERE table_owner = :1 AND table_name = :2 ORDER BY trigger_name`, []any{schema, table}, func(c []string, _ []bool) {
		d.Triggers = append(d.Triggers, sqldb.Trigger{Name: c[0], Enabled: c[3] == "ENABLED", Definition: strings.ToUpper(c[1]) + " " + c[2]})
	})
}

// columnType formats a column type as written in DDL: VARCHAR2(30 CHAR),
// NUMBER(10,2)…
func columnType(c []string, null []bool) string {
	t := c[1]
	switch t {
	case "VARCHAR2", "NVARCHAR2", "CHAR", "NCHAR":
		size := c[5]
		if c[6] == "B" && (t == "VARCHAR2" || t == "CHAR") {
			return t + "(" + size + ")"
		}
		if t == "NVARCHAR2" || t == "NCHAR" {
			return t + "(" + size + ")"
		}
		return t + "(" + size + " CHAR)"
	case "RAW":
		return t + "(" + c[2] + ")"
	case "NUMBER":
		switch {
		case null[3] && null[4]:
			return "NUMBER"
		case null[3]:
			return "NUMBER(*," + c[4] + ")"
		case c[4] == "0" || null[4]:
			return "NUMBER(" + c[3] + ")"
		default:
			return "NUMBER(" + c[3] + "," + c[4] + ")"
		}
	case "FLOAT":
		if !null[3] {
			return "FLOAT(" + c[3] + ")"
		}
	}
	return t
}

// Roles lists the users and the roles of the database with their system
// privileges and granted roles. Needs the DBA_* views (SELECT_CATALOG_ROLE);
// otherwise the users of ALL_USERS and the roles of the session.
func (m *Manager) Roles(tabID string) ([]sqldb.Role, error) {
	pool, err := m.poolOf(tabID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	return rolesOf(ctx, pool)
}

func rolesOf(ctx context.Context, q querier) ([]sqldb.Role, error) {
	byName := map[string]*sqldb.Role{}
	var order []string
	add := func(name string) *sqldb.Role {
		if r := byName[name]; r != nil {
			return r
		}
		r := &sqldb.Role{Name: name, Login: true, Inherit: true, ConnLimit: -1, Privileges: []string{}, MemberOf: []string{}, Members: []string{}}
		byName[name] = r
		order = append(order, name)
		return r
	}
	err := queryRows(ctx, q, `SELECT username, account_status, oracle_maintained, expiry_date FROM dba_users`, nil, func(c []string, _ []bool) {
		r := add(c[0])
		r.Login = c[1] == "OPEN" || strings.HasPrefix(c[1], "EXPIRED(GRACE)")
		r.System = c[2] == "Y"
		r.ValidUntil = c[3]
	})
	full := err == nil
	if !full {
		if err := queryRows(ctx, q, `SELECT username FROM all_users`, nil, func(c []string, _ []bool) {
			add(c[0]).System = systemSchema(c[0])
		}); err != nil {
			return nil, metaError(err)
		}
	}
	if full {
		// dba_users is readable: the other DBA_* views normally are too
		// (SELECT_CATALOG_ROLE); one that is not only leaves its column empty.
		_ = queryRows(ctx, q, `SELECT role, oracle_maintained FROM dba_roles`, nil, func(c []string, _ []bool) {
			r := add(c[0])
			r.IsRole, r.Login, r.System = true, false, c[1] == "Y"
		})
		_ = queryRows(ctx, q, `SELECT grantee, privilege FROM dba_sys_privs`, nil, func(c []string, _ []bool) {
			if r := byName[c[0]]; r != nil {
				r.Privileges = append(r.Privileges, c[1])
			}
		})
		_ = queryRows(ctx, q, `SELECT grantee, granted_role FROM dba_role_privs`, nil, func(c []string, _ []bool) {
			if r := byName[c[0]]; r != nil {
				r.MemberOf = append(r.MemberOf, c[1])
			}
			if role := byName[c[1]]; role != nil {
				role.Members = append(role.Members, c[0])
			}
		})
	} else {
		if err := queryRows(ctx, q, `SELECT role FROM session_roles`, nil, func(c []string, _ []bool) {
			r := add(c[0])
			r.IsRole, r.Login = true, false
		}); err != nil {
			return nil, metaError(err)
		}
	}
	out := make([]sqldb.Role, 0, len(order))
	for _, n := range order {
		r := byName[n]
		r.Superuser = slices.Contains(r.MemberOf, "DBA")
		r.CreateRole = slices.Contains(r.Privileges, "CREATE ROLE")
		r.CreateDB = slices.Contains(r.Privileges, "CREATE TABLE")
		switch {
		case r.IsRole:
			r.Login = false
		case full && !r.Superuser && !slices.Contains(r.Privileges, "CREATE SESSION") && !hasSessionRole(byName, r):
			r.Login = false // without CREATE SESSION a user cannot connect (a schema owner)
		}
		sort.Strings(r.Privileges)
		sort.Strings(r.MemberOf)
		out = append(out, *r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].System != out[j].System {
			return !out[i].System
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// hasSessionRole reports whether a granted role gives CREATE SESSION
// (CONNECT, or a role holding it).
func hasSessionRole(roles map[string]*sqldb.Role, r *sqldb.Role) bool {
	for _, g := range r.MemberOf {
		if g == "CONNECT" {
			return true
		}
		if role := roles[g]; role != nil && slices.Contains(role.Privileges, "CREATE SESSION") {
			return true
		}
	}
	return false
}

// Completion returns the schemas, and the columns of the tables and views of
// the current user (as "TABLE" and "OWNER.TABLE").
func (m *Manager) Completion(tabID, db string) (sqldb.Completion, error) {
	pool, err := m.poolOf(tabID)
	if err != nil {
		return sqldb.Completion{}, err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	out := sqldb.Completion{Schemas: []string{}, Tables: map[string][]string{}}
	if err := queryRows(ctx, pool, `SELECT username FROM all_users ORDER BY username`, nil, func(c []string, _ []bool) {
		out.Schemas = append(out.Schemas, c[0])
	}); err != nil {
		return sqldb.Completion{}, metaError(err)
	}
	var user string
	if err := pool.QueryRowContext(ctx, `SELECT USER FROM dual`).Scan(&user); err != nil {
		return sqldb.Completion{}, metaError(err)
	}
	err = queryRows(ctx, pool, `SELECT table_name, column_name FROM all_tab_columns WHERE owner = :1 ORDER BY table_name, column_id`,
		[]any{user}, func(c []string, _ []bool) {
			out.Tables[c[0]] = append(out.Tables[c[0]], c[1])
			out.Tables[user+"."+c[0]] = append(out.Tables[user+"."+c[0]], c[1])
		})
	if err != nil {
		return sqldb.Completion{}, metaError(err)
	}
	return out, nil
}
