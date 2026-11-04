// Package pg is the PostgreSQL client of the database tabs: connections
// through the PAM database proxy, introspection for the explorer tree,
// SQL consoles, table data editing and generation of the administration SQL
// (databases, schemas, tables, columns, roles) shown to the user before it
// runs, like the database tools of IntelliJ IDEA.
//
// Values travel as text, as psql shows them: every cell is a string or nil
// (SQL NULL); writes send text literals that the server converts to the
// column type.
package pg

import "privsock/internal/sqldb"

// The types of the database tabs are shared with the other engines.
type (
	ConnParams    = sqldb.ConnParams
	ServerInfo    = sqldb.ServerInfo
	Database      = sqldb.Database
	Schema        = sqldb.Schema
	Relation      = sqldb.Relation
	Routine       = sqldb.Routine
	SchemaObjects = sqldb.SchemaObjects
	Column        = sqldb.Column
	Constraint    = sqldb.Constraint
	Index         = sqldb.Index
	Trigger       = sqldb.Trigger
	TableDetails  = sqldb.TableDetails
	Role          = sqldb.Role
	Completion    = sqldb.Completion
	ResultColumn  = sqldb.ResultColumn
	ResultSet     = sqldb.ResultSet
	QueryResult   = sqldb.QueryResult
	QueryError    = sqldb.QueryError
	DataRequest   = sqldb.DataRequest
	TableData     = sqldb.TableData
	RowChange     = sqldb.RowChange
	Operation     = sqldb.Operation
	ColumnDef     = sqldb.ColumnDef
	RoleDef       = sqldb.RoleDef
)
