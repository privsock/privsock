// Package sqldb holds the types shared by the database engines of the
// database tabs (internal/pg for PostgreSQL, internal/mysql for MySQL and
// MariaDB, internal/oracle for Oracle): explorer metadata, query results,
// data editing and administration operations, plus small helpers shared by
// the engines (helpers.go). The interface (frontend/src/db) works on them
// whatever the server.
//
// Values travel as text, as the command-line clients show them: every cell is
// a string or nil (SQL NULL); writes send text literals that the server
// converts to the column type.
package sqldb

import (
	"crypto/tls"
	"crypto/x509"
	"sync/atomic"
)

// Dialects of ServerInfo.Dialect.
const (
	DialectPostgres = "postgres"
	DialectMySQL    = "mysql"
	DialectOracle   = "oracle"
)

// ConnParams describe a connection through the PAM database proxy.
type ConnParams struct {
	Host     string // <subdomain>.postgres|mysql|oracle.<platform domain>
	Port     int    // 5432, 3306, 2484
	User     string // PAM connection string: <identity>#<subdomain>@[<target user>@]<address>[#<network>]
	Password string // MFA caching token (DPA-DB)
	Database string // initial database ("postgres" by default; "" = none for MySQL; Oracle: the service name)
	SSLMode  string // "verify-full" (default), "require" (no verification) or "disable" (development)

	// Oracle through the PAM proxy: MFA caching client certificate (mutual
	// TLS, from the short-lived wallet) that also authenticates the user
	// (external TCPS authentication: no user, no password), the authorities
	// of the wallet trusted besides the system's, and the target address put
	// before the service name ("<target>@<service>", as the platform's
	// tnsnames.ora does).
	ClientCert *tls.Certificate
	ExtraCAs   []*x509.Certificate
	Target     string

	// OnStage (optional) reports the progress of the first connection of
	// Open: StageSession once the proxy is reached (TCP and TLS up), while it
	// authenticates the user and connects to the target database. Engines
	// scope it to Open (ScopeStage): later connections report nothing.
	OnStage func(stage string)
}

// StageSession is reported through ConnParams.OnStage when the proxy is
// reached.
const StageSession = "session"

// ScopeStage returns p whose OnStage reports only until stop is called (the
// engines keep p to open their other connections).
func ScopeStage(p ConnParams) (ConnParams, func()) {
	report := p.OnStage
	if report == nil {
		return p, func() {}
	}
	var live atomic.Bool
	live.Store(true)
	p.OnStage = func(stage string) {
		if live.Load() {
			report(stage)
		}
	}
	return p, func() { live.Store(false) }
}

// Stage reports a stage through p.OnStage, when set.
func (p ConnParams) Stage(stage string) {
	if p.OnStage != nil {
		p.OnStage(stage)
	}
}

// ServerInfo is returned when a database tab connects.
type ServerInfo struct {
	Dialect         string `json:"dialect"`         // DialectPostgres, DialectMySQL, DialectOracle
	Version         string `json:"version"`         // server version
	CurrentUser     string `json:"currentUser"`     // current_user
	DefaultDatabase string `json:"defaultDatabase"` // database of the first connection
	Superuser       bool   `json:"superuser"`
}

// ---------------------------------------------------------------- explorer

// Database is a database of the server (templates excluded).
type Database struct {
	Name      string `json:"name"`
	Owner     string `json:"owner"`
	Encoding  string `json:"encoding"`
	Collation string `json:"collation"`
	SizeBytes int64  `json:"sizeBytes"` // -1 when not allowed
	Comment   string `json:"comment"`
	AllowConn bool   `json:"allowConn"`
}

// Schema is a schema of a database. System reports pg_catalog,
// information_schema (pg_toast and temporary schemas are never listed).
type Schema struct {
	Name    string `json:"name"`
	Owner   string `json:"owner"`
	Comment string `json:"comment"`
	System  bool   `json:"system"`
}

// Relation is a table, partitioned table, view, materialized view,
// sequence or foreign table.
type Relation struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"` // "table", "partitioned", "view", "matview", "sequence", "foreign"
	Owner       string `json:"owner"`
	Comment     string `json:"comment"`
	RowEstimate int64  `json:"rowEstimate"` // reltuples, -1 if unknown
	SizeBytes   int64  `json:"sizeBytes"`   // total relation size, -1 if unknown
}

// Routine is a function or procedure.
type Routine struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`      // "function", "procedure", "aggregate", "window"
	Arguments string `json:"arguments"` // pg_get_function_identity_arguments
	Returns   string `json:"returns"`   // pg_get_function_result ("" for procedures)
	Language  string `json:"language"`
	Owner     string `json:"owner"`
	Comment   string `json:"comment"`
}

// SchemaObjects lists the objects of a schema.
type SchemaObjects struct {
	Relations []Relation `json:"relations"`
	Routines  []Routine  `json:"routines"`
	Types     []string   `json:"types"` // user-defined types (enum, composite, domain, range)
}

// Column is a column of a relation.
type Column struct {
	Name      string `json:"name"`
	Type      string `json:"type"` // format_type, e.g. "character varying(64)"
	Nullable  bool   `json:"nullable"`
	Default   string `json:"default"`  // expression, "" if none
	Identity  string `json:"identity"` // "", "always", "by default"
	Generated bool   `json:"generated"`
	Comment   string `json:"comment"`
	Position  int    `json:"position"`
}

// Constraint is a primary key, foreign key, unique, check or exclusion constraint.
type Constraint struct {
	Name       string   `json:"name"`
	Kind       string   `json:"kind"` // "primary", "foreign", "unique", "check", "exclusion"
	Columns    []string `json:"columns"`
	Definition string   `json:"definition"` // pg_get_constraintdef
	// Foreign keys.
	RefSchema  string   `json:"refSchema"`
	RefTable   string   `json:"refTable"`
	RefColumns []string `json:"refColumns"`
}

// Index is an index of a table.
type Index struct {
	Name       string   `json:"name"`
	Columns    []string `json:"columns"` // expressions appear as written
	Unique     bool     `json:"unique"`
	Primary    bool     `json:"primary"`
	Method     string   `json:"method"`     // btree, gin…
	Definition string   `json:"definition"` // pg_get_indexdef
}

// Trigger is a (non internal) trigger of a table.
type Trigger struct {
	Name       string `json:"name"`
	Definition string `json:"definition"` // pg_get_triggerdef
	Enabled    bool   `json:"enabled"`
}

// TableDetails describes a relation for the tree and the data editor.
type TableDetails struct {
	Schema      string       `json:"schema"`
	Name        string       `json:"name"`
	Kind        string       `json:"kind"`
	Columns     []Column     `json:"columns"`
	Constraints []Constraint `json:"constraints"`
	Indexes     []Index      `json:"indexes"`
	Triggers    []Trigger    `json:"triggers"`
	PrimaryKey  []string     `json:"primaryKey"` // empty when there is none
	Comment     string       `json:"comment"`
}

// Role is a role of the server, with its attributes and memberships.
type Role struct {
	Name        string   `json:"name"`
	Superuser   bool     `json:"superuser"`
	CreateDB    bool     `json:"createDb"`
	CreateRole  bool     `json:"createRole"`
	Inherit     bool     `json:"inherit"`
	Login       bool     `json:"login"`
	Replication bool     `json:"replication"`
	BypassRLS   bool     `json:"bypassRls"`
	ConnLimit   int      `json:"connLimit"`  // -1 = unlimited
	ValidUntil  string   `json:"validUntil"` // RFC 3339, "" = forever
	MemberOf    []string `json:"memberOf"`
	Members     []string `json:"members"`
	Comment     string   `json:"comment"`
	System      bool     `json:"system"` // pg_* roles, MySQL system accounts
	// MySQL accounts ('user'@'host'): Name is the user, Login is false for a
	// locked account, Superuser for ALL PRIVILEGES on *.*.
	Host       string   `json:"host"`
	Privileges []string `json:"privileges"` // global privileges (ON *.*)
	IsRole     bool     `json:"isRole"`     // MySQL 8 role (locked account granted to others)
}

// Completion is the metadata used by the SQL editor auto-completion.
type Completion struct {
	Schemas []string            `json:"schemas"`
	Tables  map[string][]string `json:"tables"` // "schema.table" (or "table" for the search_path) → column names
}

// ---------------------------------------------------------------- queries

// ResultColumn describes a column of a result set.
type ResultColumn struct {
	Name    string `json:"name"`
	Type    string `json:"type"`    // type name (int4, text…)
	Numeric bool   `json:"numeric"` // right-aligned in grids
}

// ResultSet is the result of one statement.
type ResultSet struct {
	Command      string         `json:"command"` // command tag: "SELECT 12", "UPDATE 3"…
	Columns      []ResultColumn `json:"columns"` // empty for statements without rows
	Rows         [][]*string    `json:"rows"`    // nil cell = NULL
	RowsAffected int64          `json:"rowsAffected"`
	Truncated    bool           `json:"truncated"` // more rows than maxRows
	DurationMs   float64        `json:"durationMs"`
}

// QueryResult is the result of a script (one or several statements).
type QueryResult struct {
	Sets     []ResultSet `json:"sets"`
	Notices  []string    `json:"notices"`  // RAISE NOTICE / warnings
	TxStatus string      `json:"txStatus"` // "idle", "transaction", "failed" (manual transaction mode)
	Error    *QueryError `json:"error"`    // first error; the sets before it are kept
}

// QueryError is an error of a statement (reported by the server, or the
// statement canceled / refused by the client), with its position in the
// script.
type QueryError struct {
	Message  string `json:"message"`
	Detail   string `json:"detail"`
	Hint     string `json:"hint"`
	Code     string `json:"code"`     // SQLSTATE (PostgreSQL), error number (MySQL), ORA-nnnnn (Oracle)
	Position int    `json:"position"` // 1-based character position in the script, 0 if unknown
}

// DataRequest asks for a page of a table.
type DataRequest struct {
	Where   string `json:"where"`   // SQL condition typed by the user ("" = all rows)
	OrderBy string `json:"orderBy"` // SQL expression list ("" = primary key / none)
	Limit   int    `json:"limit"`
	Offset  int    `json:"offset"`
}

// DefaultPageSize is the page of the data editor when the request gives
// none, and the rows kept per result of an administration script.
const DefaultPageSize = 500

// Page is the page asked: its size (DefaultPageSize by default) and offset
// (0 or more).
func (r DataRequest) Page() (limit, offset int) {
	limit = r.Limit
	if limit <= 0 {
		limit = DefaultPageSize
	}
	return limit, max(r.Offset, 0)
}

// TableData is a page of a table for the data editor.
type TableData struct {
	Result     ResultSet `json:"result"`
	KeyColumns []string  `json:"keyColumns"` // columns identifying a row (primary key, or ["ctid"] / ["ROWID"])
	HiddenCtid bool      `json:"hiddenCtid"` // the first column is ctid / ROWID (no primary key), not shown
	Editable   bool      `json:"editable"`   // tables only (not views…)
	Total      int64     `json:"total"`      // count(*) with the filter, -1 if not computed
	SQL        string    `json:"sql"`        // the SELECT that produced the page
}

// RowChange is an edition of the data editor.
type RowChange struct {
	Kind string `json:"kind"` // "insert", "update", "delete"
	// Values are strings, or nil for NULL (interface{}: the binding generator
	// does not handle map[string]*string); JSON numbers and booleans are
	// accepted too (FormatValue).
	Key    map[string]interface{} `json:"key"`    // original values of the key columns (update, delete)
	Values map[string]interface{} `json:"values"` // new values (insert, update)
	// Columns left out of Values keep their value (update) or default (insert).
}

// Operation is an administration action, turned into SQL by BuildSQL so that
// the user reviews it before it runs.
type Operation struct {
	Kind string `json:"kind"`
	// create_database, drop_database, rename_database, alter_database_owner,
	// create_schema, drop_schema, rename_schema,
	// create_table, drop_table, rename_table, truncate_table,
	// add_column, drop_column, rename_column, alter_column,
	// create_index, drop_index,
	// drop_view, drop_matview, refresh_matview, drop_sequence, drop_function,
	// create_role, alter_role, drop_role, rename_role, grant_role, revoke_role,
	// comment
	Database     string      `json:"database"`
	Schema       string      `json:"schema"`
	Name         string      `json:"name"`    // object name
	NewName      string      `json:"newName"` // rename_*
	Cascade      bool        `json:"cascade"` // drop_*
	Force        bool        `json:"force"`   // drop_database WITH (FORCE)
	Owner        string      `json:"owner"`
	Template     string      `json:"template"`
	Encoding     string      `json:"encoding"`  // PostgreSQL encoding, MySQL character set
	Collation    string      `json:"collation"` // create_database (MySQL)
	Table        string      `json:"table"`     // drop_index (MySQL: indexes belong to a table)
	Comment      string      `json:"comment"`   // comment
	Target       string      `json:"target"`    // comment: "database", "schema", "table", "column", "role"…; grant/revoke: role granted
	Columns      []ColumnDef `json:"columns"`   // create_table, add_column (first), alter_column (first)
	Column       string      `json:"column"`    // drop/rename/alter column, comment on column
	Unique       bool        `json:"unique"`    // create_index
	Method       string      `json:"method"`    // create_index
	IndexColumns []string    `json:"indexColumns"`
	Role         *RoleDef    `json:"role"` // create_role, alter_role
}

// ColumnDef defines a column (create_table, add_column, alter_column).
type ColumnDef struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Nullable   bool   `json:"nullable"`
	Default    string `json:"default"` // SQL expression, "" = none
	PrimaryKey bool   `json:"primaryKey"`
	Unique     bool   `json:"unique"`
	Comment    string `json:"comment"`
}

// RoleDef defines a role (create_role) or its new state (alter_role: only
// the differences with the current role are emitted).
type RoleDef struct {
	Name        string   `json:"name"`
	Login       bool     `json:"login"`
	Superuser   bool     `json:"superuser"`
	CreateDB    bool     `json:"createDb"`
	CreateRole  bool     `json:"createRole"`
	Inherit     bool     `json:"inherit"`
	Replication bool     `json:"replication"`
	BypassRLS   bool     `json:"bypassRls"`
	ConnLimit   int      `json:"connLimit"`
	ValidUntil  string   `json:"validUntil"` // "" = forever
	Password    string   `json:"password"`   // "" = unchanged / none
	MemberOf    []string `json:"memberOf"`
	Comment     string   `json:"comment"`
	// MySQL accounts.
	Host       string   `json:"host"`       // '%' when empty
	Privileges []string `json:"privileges"` // global privileges (ON *.*), Oracle system privileges
	IsRole     bool     `json:"isRole"`     // Oracle: CREATE ROLE instead of CREATE USER
}
