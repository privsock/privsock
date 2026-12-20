// SQL dialect of a database tab (ServerInfo.dialect): PostgreSQL, MySQL /
// MariaDB or Oracle. The components read it from the context to quote names, label
// the server and offer only the operations the server has.
import { createContext, useContext } from 'react';
import { quoteIdent as pgQuoteIdent } from './dbapi';

export type Dialect = 'postgres' | 'mysql' | 'oracle';

/** Dialect of a ServerInfo.dialect value (PostgreSQL when unknown). */
export const dialectOf = (d?: string): Dialect => (d === 'mysql' || d === 'oracle' ? d : 'postgres');

export const DialectContext = createContext<Dialect>('postgres');

/** Dialect of the current database tab. */
export const useDialect = () => useContext(DialectContext);

/** Oracle reserved words that cannot be bare identifiers (the common ones). */
const ORACLE_RESERVED = new Set(
  ('ACCESS ADD ALL ALTER AND ANY AS ASC AUDIT BETWEEN BY CHAR CHECK CLUSTER COLUMN COMMENT COMPRESS CONNECT CREATE CURRENT DATE DECIMAL DEFAULT DELETE DESC DISTINCT DROP ELSE EXCLUSIVE EXISTS FILE FLOAT FOR FROM GRANT GROUP HAVING IDENTIFIED IMMEDIATE IN INCREMENT INDEX INITIAL INSERT INTEGER INTERSECT INTO IS LEVEL LIKE LOCK LONG MAXEXTENTS MINUS MLSLABEL MODE MODIFY NOAUDIT NOCOMPRESS NOT NOWAIT NULL NUMBER OF OFFLINE ON ONLINE OPTION OR ORDER PCTFREE PRIOR PUBLIC RAW RENAME RESOURCE REVOKE ROW ROWID ROWNUM ROWS SELECT SESSION SET SHARE SIZE SMALLINT START SUCCESSFUL SYNONYM SYSDATE TABLE THEN TO TRIGGER UID UNION UNIQUE UPDATE USER VALIDATE VALUES VARCHAR VARCHAR2 VIEW WHENEVER WHERE WITH').split(' '),
);

/** Quotes an identifier: "name" (PostgreSQL / Oracle, when needed), `name` (MySQL). Oracle names are bare when upper case. */
export function quoteIdentFor(d: Dialect, name: string): string {
  if (d === 'mysql') return '`' + name.replace(/`/g, '``') + '`';
  if (d === 'oracle') return /^[A-Z][A-Z0-9_$#]*$/.test(name) && !ORACLE_RESERVED.has(name) ? name : '"' + name.replace(/"/g, '""') + '"';
  return pgQuoteIdent(name);
}

/** schema.name (MySQL: database.name), quoted. */
export const qualifiedFor = (d: Dialect, schema: string, name: string) => `${quoteIdentFor(d, schema)}.${quoteIdentFor(d, name)}`;

/** Server name shown in the tab: PostgreSQL, MySQL or MariaDB (from the version), Oracle. */
export function serverLabel(d: Dialect, version = ''): string {
  if (d === 'oracle') return 'Oracle';
  if (d !== 'mysql') return 'PostgreSQL';
  return /mariadb/i.test(version) ? 'MariaDB' : 'MySQL';
}

/** Common Oracle types offered in the column forms. */
const ORACLE_TYPES = [
  'BINARY_DOUBLE',
  'BINARY_FLOAT',
  'BLOB',
  'CHAR(1)',
  'CLOB',
  'DATE',
  'FLOAT',
  'INTERVAL DAY TO SECOND',
  'JSON',
  'NCHAR(1)',
  'NCLOB',
  'NUMBER',
  'NUMBER(1)',
  'NUMBER(10)',
  'NUMBER(19)',
  'NUMBER(10,2)',
  'NVARCHAR2(255)',
  'RAW(16)',
  'TIMESTAMP',
  'TIMESTAMP WITH TIME ZONE',
  'VARCHAR2(255)',
  'VARCHAR2(4000)',
];

/** Common MySQL / MariaDB types offered in the column forms. */
const MYSQL_TYPES = [
  'bigint',
  'binary(16)',
  'bit(1)',
  'blob',
  'boolean',
  'char(1)',
  'date',
  'datetime',
  'decimal(10,2)',
  'double',
  'enum(\'a\',\'b\')',
  'float',
  'int',
  'json',
  'longtext',
  'mediumint',
  'mediumtext',
  'smallint',
  'text',
  'time',
  'timestamp',
  'tinyint',
  'tinyint(1)',
  'varbinary(255)',
  'varchar(255)',
  'year',
];

/** Common PostgreSQL types offered in the column forms. */
const POSTGRES_TYPES = [
  'bigint',
  'bigserial',
  'boolean',
  'bytea',
  'char(1)',
  'cidr',
  'date',
  'double precision',
  'inet',
  'integer',
  'interval',
  'json',
  'jsonb',
  'macaddr',
  'money',
  'numeric',
  'numeric(10,2)',
  'real',
  'serial',
  'smallint',
  'smallserial',
  'text',
  'text[]',
  'integer[]',
  'time',
  'timestamp',
  'timestamp with time zone',
  'tsvector',
  'uuid',
  'varchar(255)',
  'xml',
];

/**
 * What each engine has: the components read these flags instead of switching
 * on the dialect themselves.
 */
export interface DialectCaps {
  /** A schema level under each database (MySQL: the objects sit under the database). */
  schemas: boolean;
  /** Databases can be created and dropped (Oracle: the only database is the service). */
  databaseDdl: boolean;
  /** Databases can be renamed, have an owner and a comment (PostgreSQL). */
  databaseAdmin: boolean;
  /** Schemas can be renamed and commented (Oracle: a schema is a user). */
  schemaAdmin: boolean;
  /** Roles can be renamed (Oracle: a user cannot). */
  renameRole: boolean;
  /** DROP … CASCADE (and DROP DATABASE … FORCE) offered (not MySQL). */
  cascade: boolean;
  /** Users and roles as accounts (MySQL, Oracle: AccountEditor) rather than PostgreSQL roles. */
  accounts: boolean;
  /** Overloaded routines, identified by their signature (PostgreSQL). */
  routineSignatures: boolean;
  /** EXPLAIN ANALYZE (Oracle: EXPLAIN PLAN only). */
  explainAnalyze: boolean;
  /** Command-line client. */
  cli: string;
  /** Key column used when a table has no primary key. */
  rowId: string;
  /** Common types offered in the column forms. */
  columnTypes: string[];
  /** First column of a new table: an identity primary key. */
  idColumn: { name: string; type: string };
  /** Index methods offered (MySQL: USING BTREE / HASH only, the engine drops other names). */
  indexMethods: string[];
}

const CAPS: Record<Dialect, DialectCaps> = {
  postgres: {
    schemas: true,
    databaseDdl: true,
    databaseAdmin: true,
    schemaAdmin: true,
    renameRole: true,
    cascade: true,
    accounts: false,
    routineSignatures: true,
    explainAnalyze: true,
    cli: 'psql',
    rowId: 'ctid',
    columnTypes: POSTGRES_TYPES,
    idColumn: { name: 'id', type: 'bigserial' },
    indexMethods: ['btree', 'hash', 'gin', 'gist', 'brin'],
  },
  mysql: {
    schemas: false,
    databaseDdl: true,
    databaseAdmin: false,
    schemaAdmin: true,
    renameRole: true,
    cascade: false,
    accounts: true,
    routineSignatures: false,
    explainAnalyze: true,
    cli: 'mysql',
    rowId: 'ctid',
    columnTypes: MYSQL_TYPES,
    idColumn: { name: 'id', type: 'bigint auto_increment' },
    indexMethods: ['btree', 'hash'],
  },
  oracle: {
    schemas: true,
    databaseDdl: false,
    databaseAdmin: false,
    schemaAdmin: false,
    renameRole: false,
    cascade: true,
    accounts: true,
    routineSignatures: false,
    explainAnalyze: false,
    cli: 'sqlplus',
    rowId: 'ROWID',
    columnTypes: ORACLE_TYPES,
    idColumn: { name: 'ID', type: 'NUMBER GENERATED BY DEFAULT AS IDENTITY' },
    indexMethods: ['btree', 'bitmap'],
  },
};

/** Capabilities of a dialect. */
export const capsOf = (d: Dialect): DialectCaps => CAPS[d];
