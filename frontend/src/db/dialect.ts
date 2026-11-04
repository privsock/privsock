// SQL dialect of a database tab (ServerInfo.dialect): PostgreSQL or MySQL /
// MariaDB. The components read it from the context to quote names, label
// the server and offer only the operations the server has.
import { createContext, useContext } from 'react';
import { quoteIdent as pgQuoteIdent } from './dbapi';

export type Dialect = 'postgres' | 'mysql';

export const DialectContext = createContext<Dialect>('postgres');

/** Dialect of the current database tab. */
export const useDialect = () => useContext(DialectContext);

/** Quotes an identifier: "name" (PostgreSQL, when needed), `name` (MySQL). */
export function quoteIdentFor(d: Dialect, name: string): string {
  return d === 'mysql' ? '`' + name.replace(/`/g, '``') + '`' : pgQuoteIdent(name);
}

/** schema.name (MySQL: database.name), quoted. */
export const qualifiedFor = (d: Dialect, schema: string, name: string) => `${quoteIdentFor(d, schema)}.${quoteIdentFor(d, name)}`;

/** Server name shown in the tab: PostgreSQL, MySQL or MariaDB (from the version). */
export function serverLabel(d: Dialect, version = ''): string {
  if (d !== 'mysql') return 'PostgreSQL';
  return /mariadb/i.test(version) ? 'MariaDB' : 'MySQL';
}

/** Server version without the "-MariaDB…" suffix. */
export const shortVersion = (version: string) => version.replace(/-MariaDB.*$/i, '').replace(/-.*$/, (m) => (m.length > 12 ? '' : m));

/** Command-line client of the dialect. */
export const cliName = (d: Dialect) => (d === 'mysql' ? 'mysql' : 'psql');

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
