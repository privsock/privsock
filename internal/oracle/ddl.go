package oracle

import (
	"strings"

	"privsock/internal/i18n"
	"privsock/internal/sqldb"
)

// metadataTypes are the DBMS_METADATA object types of the DDL kinds.
var metadataTypes = map[string]string{
	"table": "TABLE", "view": "VIEW", "matview": "MATERIALIZED_VIEW", "sequence": "SEQUENCE",
	"function": "FUNCTION", "procedure": "PROCEDURE", "package": "PACKAGE", "type": "TYPE",
	"index": "INDEX", "trigger": "TRIGGER", "role": "USER", "schema": "USER",
}

// DDL returns the SQL definition of an object, from DBMS_METADATA.GET_DDL:
// kind is table, view, matview, sequence, function, procedure, package (spec
// and body), type, index, trigger, schema or role (a user, or a role), name
// "name(arguments)" for routines. For a user, its grants follow.
func (m *Manager) DDL(tabID, db, kind, schema, name string) (string, error) {
	pool, err := m.poolOf(tabID)
	if err != nil {
		return "", err
	}
	ctx, cancel := sqldb.MetaCtx()
	defer cancel()
	if i := strings.IndexByte(name, '('); i > 0 {
		name = name[:i]
	}
	if kind == "database" {
		return "-- " + i18n.T("oracle.database_no_ddl") + "\n", nil
	}
	typ, ok := metadataTypes[kind]
	if !ok {
		return "", i18n.Errorf("oracle.operation_not_supported", kind)
	}
	// The transform parameters belong to the session: set on the connection
	// that runs GET_DDL.
	conn, err := pool.Conn(ctx)
	if err != nil {
		return "", metaError(err)
	}
	defer conn.Close()
	// Statements end with ";" (or "/" for PL/SQL), storage clauses left out.
	_, _ = conn.ExecContext(ctx, `BEGIN
		DBMS_METADATA.SET_TRANSFORM_PARAM(DBMS_METADATA.SESSION_TRANSFORM, 'SQLTERMINATOR', TRUE);
		DBMS_METADATA.SET_TRANSFORM_PARAM(DBMS_METADATA.SESSION_TRANSFORM, 'SEGMENT_ATTRIBUTES', FALSE);
		DBMS_METADATA.SET_TRANSFORM_PARAM(DBMS_METADATA.SESSION_TRANSFORM, 'PRETTY', TRUE);
	END;`)
	var ddl string
	if kind == "role" || kind == "schema" {
		var isRole int
		_ = conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM dba_roles WHERE role = :1`, name).Scan(&isRole)
		if isRole > 0 {
			typ = "ROLE"
		}
		err = conn.QueryRowContext(ctx, `SELECT DBMS_METADATA.GET_DDL(:1, :2) FROM dual`, typ, name).Scan(&ddl)
		if err == nil {
			for _, g := range []string{"SYSTEM_GRANT", "ROLE_GRANT", "OBJECT_GRANT"} {
				var grants string
				if conn.QueryRowContext(ctx, `SELECT DBMS_METADATA.GET_GRANTED_DDL(:1, :2) FROM dual`, g, name).Scan(&grants) == nil {
					ddl += "\n" + grants
				}
			}
		}
	} else {
		err = conn.QueryRowContext(ctx, `SELECT DBMS_METADATA.GET_DDL(:1, :2, :3) FROM dual`, typ, name, schema).Scan(&ddl)
	}
	if err != nil {
		return "", metaError(err)
	}
	return strings.TrimSpace(ddl) + "\n", nil
}
