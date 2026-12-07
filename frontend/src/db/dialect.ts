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

/** Server version without the "-MariaDB…" suffix. */
export const shortVersion = (version: string) => version.replace(/-MariaDB.*$/i, '').replace(/-.*$/, (m) => (m.length > 12 ? '' : m));

/** Command-line client of the dialect. */
export const cliName = (d: Dialect) => (d === 'mysql' ? 'mysql' : d === 'oracle' ? 'sqlplus' : 'psql');

/** Name of the key column used when a table has no primary key. */
export const rowIdName = (d: Dialect) => (d === 'oracle' ? 'ROWID' : 'ctid');

/** Common Oracle types offered in the column forms. */
export const ORACLE_TYPES = [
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
export const MYSQL_TYPES = [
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
