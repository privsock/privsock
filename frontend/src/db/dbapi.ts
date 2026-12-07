// Typed facade over the database bindings (db_app.go, internal/pg/types.go).
import * as Go from '../../bindings/privsock/internal/app/app';

const cast = <T,>(p: Promise<unknown>) => p as Promise<T>;

/** A cell: text as psql shows it, null for SQL NULL. */
export type Cell = string | null;

export interface ServerInfo {
  /** "postgres", "mysql" (MySQL / MariaDB) or "oracle". */
  dialect: 'postgres' | 'mysql' | 'oracle';
  version: string;
  currentUser: string;
  defaultDatabase: string;
  superuser: boolean;
}

export interface Database {
  name: string;
  owner: string;
  encoding: string;
  collation: string;
  sizeBytes: number;
  comment: string;
  allowConn: boolean;
}

export interface Schema {
  name: string;
  owner: string;
  comment: string;
  system: boolean;
}

export type RelationKind = 'table' | 'partitioned' | 'view' | 'matview' | 'sequence' | 'foreign';

export interface Relation {
  name: string;
  kind: RelationKind;
  owner: string;
  comment: string;
  rowEstimate: number;
  sizeBytes: number;
}

export interface Routine {
  name: string;
  kind: 'function' | 'procedure' | 'aggregate' | 'window' | 'package';
  arguments: string;
  returns: string;
  language: string;
  owner: string;
  comment: string;
}

export interface SchemaObjects {
  relations: Relation[] | null;
  routines: Routine[] | null;
  types: string[] | null;
}

export interface Column {
  name: string;
  type: string;
  nullable: boolean;
  default: string;
  identity: string;
  generated: boolean;
  comment: string;
  position: number;
}

export interface Constraint {
  name: string;
  kind: 'primary' | 'foreign' | 'unique' | 'check' | 'exclusion';
  columns: string[] | null;
  definition: string;
  refSchema: string;
  refTable: string;
  refColumns: string[] | null;
}

export interface Index {
  name: string;
  columns: string[] | null;
  unique: boolean;
  primary: boolean;
  method: string;
  definition: string;
}

export interface Trigger {
  name: string;
  definition: string;
  enabled: boolean;
}

export interface TableDetails {
  schema: string;
  name: string;
  kind: RelationKind;
  columns: Column[] | null;
  constraints: Constraint[] | null;
  indexes: Index[] | null;
  triggers: Trigger[] | null;
  primaryKey: string[] | null;
  comment: string;
}

export interface Role {
  name: string;
  superuser: boolean;
  createDb: boolean;
  createRole: boolean;
  inherit: boolean;
  login: boolean;
  replication: boolean;
  bypassRls: boolean;
  connLimit: number;
  validUntil: string;
  memberOf: string[] | null;
  members: string[] | null;
  comment: string;
  system: boolean;
  /** MySQL accounts ('user'@'host'). */
  host: string;
  /** MySQL global privileges (ON *.*), Oracle system privileges. */
  privileges: string[] | null;
  /** MySQL 8 role, Oracle role (otherwise an Oracle user). */
  isRole: boolean;
}

/** Key of a role: its name (PostgreSQL), user@host (MySQL). */
export const roleKey = (r: { name: string; host?: string }) => (r.host ? `${r.name}@${r.host}` : r.name);

export interface Completion {
  schemas: string[] | null;
  tables: Record<string, string[]> | null;
}

export interface ResultColumn {
  name: string;
  type: string;
  numeric: boolean;
}

export interface ResultSet {
  command: string;
  columns: ResultColumn[] | null;
  rows: Cell[][] | null;
  rowsAffected: number;
  truncated: boolean;
  durationMs: number;
}

export interface QueryError {
  message: string;
  detail: string;
  hint: string;
  code: string;
  position: number;
}

export interface QueryResult {
  sets: ResultSet[] | null;
  notices: string[] | null;
  txStatus: 'idle' | 'transaction' | 'failed' | '';
  error: QueryError | null;
}

export interface DataRequest {
  where: string;
  orderBy: string;
  limit: number;
  offset: number;
}

export interface TableData {
  result: ResultSet;
  keyColumns: string[] | null;
  hiddenCtid: boolean;
  editable: boolean;
  total: number;
  sql: string;
}

export interface RowChange {
  kind: 'insert' | 'update' | 'delete';
  key: Record<string, Cell>;
  values: Record<string, Cell>;
}

export interface ColumnDef {
  name: string;
  type: string;
  nullable: boolean;
  default: string;
  primaryKey: boolean;
  unique: boolean;
  comment: string;
}

export interface RoleDef {
  name: string;
  login: boolean;
  superuser: boolean;
  createDb: boolean;
  createRole: boolean;
  inherit: boolean;
  replication: boolean;
  bypassRls: boolean;
  connLimit: number;
  validUntil: string;
  password: string;
  memberOf: string[];
  comment: string;
  /** MySQL: host of the account ('%' when empty). */
  host?: string;
  /** MySQL: global privileges (ON *.*); Oracle: system privileges. */
  privileges?: string[];
  /** Oracle: CREATE ROLE instead of CREATE USER. */
  isRole?: boolean;
}

export type OperationKind =
  | 'create_database' | 'drop_database' | 'rename_database' | 'alter_database_owner'
  | 'create_schema' | 'drop_schema' | 'rename_schema'
  | 'create_table' | 'drop_table' | 'rename_table' | 'truncate_table'
  | 'add_column' | 'drop_column' | 'rename_column' | 'alter_column'
  | 'create_index' | 'drop_index'
  | 'drop_view' | 'drop_matview' | 'refresh_matview' | 'drop_sequence' | 'drop_function'
  | 'create_role' | 'alter_role' | 'drop_role' | 'rename_role' | 'grant_role' | 'revoke_role'
  | 'comment';

/** Administration operation (see internal/pg/types.go Operation). */
export interface Operation {
  kind: OperationKind;
  database?: string;
  schema?: string;
  name?: string;
  newName?: string;
  cascade?: boolean;
  force?: boolean;
  owner?: string;
  template?: string;
  /** PostgreSQL encoding, MySQL character set. */
  encoding?: string;
  /** MySQL collation (create_database). */
  collation?: string;
  /** MySQL: table of the index (drop_index). */
  table?: string;
  comment?: string;
  target?: string;
  columns?: ColumnDef[];
  column?: string;
  unique?: boolean;
  method?: string;
  indexColumns?: string[];
  role?: RoleDef;
}

export const dbapi = {
  open: (tab: string, conn: string) => cast<ServerInfo>(Go.DBOpen(tab, conn)),
  /** What the tab connects to (protocol; Oracle: the remembered service name). */
  target: (conn: string) => cast<{ protocol: string; service: string }>(Go.DBTarget(conn)),
  /** Remembers the Oracle service name of a connection. */
  setService: (conn: string, service: string) => Go.SetDBService(conn, service),
  close: (tab: string) => Go.DBClose(tab),
  /** Server of a connected tab: a window attaches to it without connecting again. */
  info: (tab: string) => cast<ServerInfo>(Go.DBInfo(tab)),
  databases: (tab: string) => cast<Database[] | null>(Go.DBDatabases(tab)),
  schemas: (tab: string, db: string) => cast<Schema[] | null>(Go.DBSchemas(tab, db)),
  objects: (tab: string, db: string, schema: string) => cast<SchemaObjects>(Go.DBObjects(tab, db, schema)),
  tableDetails: (tab: string, db: string, schema: string, table: string) => cast<TableDetails>(Go.DBTableDetails(tab, db, schema, table)),
  roles: (tab: string) => cast<Role[] | null>(Go.DBRoles(tab)),
  /** kind: database, schema, table, partitioned, view, matview, sequence, foreign, function ("name(args)"), index, role. */
  ddl: (tab: string, db: string, kind: string, schema: string, name: string) => Go.DBDDL(tab, db, kind, schema, name),
  completion: (tab: string, db: string) => cast<Completion>(Go.DBCompletion(tab, db)),
  query: (tab: string, consoleId: string, db: string, sql: string) => cast<QueryResult>(Go.DBQuery(tab, consoleId, db, sql)),
  cancel: (tab: string, consoleId: string) => Go.DBCancel(tab, consoleId),
  setAutoCommit: (tab: string, consoleId: string, auto: boolean) => Go.DBSetAutoCommit(tab, consoleId, auto),
  commit: (tab: string, consoleId: string) => cast<QueryResult>(Go.DBCommit(tab, consoleId)),
  rollback: (tab: string, consoleId: string) => cast<QueryResult>(Go.DBRollback(tab, consoleId)),
  closeConsole: (tab: string, consoleId: string) => Go.DBCloseConsole(tab, consoleId),
  tableData: (tab: string, db: string, schema: string, table: string, req: DataRequest) =>
    cast<TableData>(Go.DBTableData(tab, db, schema, table, req as never)),
  applyChanges: (tab: string, db: string, schema: string, table: string, changes: RowChange[], dryRun: boolean) =>
    Go.DBApplyChanges(tab, db, schema, table, changes as never, dryRun),
  buildSQL: (tab: string, op: Operation) => Go.DBBuildSQL(tab, op as never),
  exec: (tab: string, db: string, sql: string) => cast<QueryResult>(Go.DBExec(tab, db, sql)),
  psqlStart: (tab: string, conn: string, db: string, cols: number, rows: number) => Go.DBPsqlStart(tab, conn, db, cols, rows),
};

// PostgreSQL keywords that cannot be used as bare identifiers (same list as
// internal/pg/quote.go): "user", "order"… must be quoted.
const KEYWORDS = new Set(
  `all analyse analyze and any array as asc asymmetric both case cast check collate column
constraint create current_catalog current_date current_role current_time current_timestamp
current_user default deferrable desc distinct do else end except false fetch for foreign from
grant group having in initially intersect into lateral leading limit localtime localtimestamp
not null offset on only or order placing primary references returning select session_user some
symmetric system_user table then to trailing true union unique user using variadic when where
window with authorization binary collation concurrently cross current_schema freeze full ilike
inner is isnull join left like natural notnull outer overlaps right similar tablesample verbose
between bigint bit boolean char character coalesce dec decimal exists extract float greatest
grouping inout int integer interval json json_array json_arrayagg json_exists json_object
json_objectagg json_query json_scalar json_serialize json_table json_value least merge_action
national nchar none normalize nullif numeric out overlay position precision real row setof
smallint substring time timestamp treat trim values varchar xmlattributes xmlconcat xmlelement
xmlexists xmlforest xmlnamespaces xmlparse xmlpi xmlroot xmlserialize xmltable`.split(/\s+/),
);

/** Quotes an SQL identifier when needed (lower-case simple names stay bare). */
export function quoteIdent(name: string): string {
  return /^[a-z_][a-z0-9_$]*$/.test(name) && !KEYWORDS.has(name) ? name : `"${name.replace(/"/g, '""')}"`;
}

/** schema.name, quoted when needed. */
export const qualified = (schema: string, name: string) => `${quoteIdent(schema)}.${quoteIdent(name)}`;
