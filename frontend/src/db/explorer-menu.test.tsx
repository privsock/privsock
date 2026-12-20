import { describe, expect, it, vi } from 'vitest';
import { t } from '../i18n';
import type { Column, Database, Relation, RelationKind, Role, Schema } from './dbapi';
import { capsOf, Dialect, qualifiedFor, quoteIdentFor } from './dialect';
import type { ExplorerActions } from './explorer-actions';
import { consoleFor, copyTextFor, menuFor } from './explorer-menu';
import { DATABASES_ID, ROLES_ID, ROOT_ID, TreeNode } from './explorer-model';

const copy = vi.hoisted(() => vi.fn());
vi.mock('../api', async (orig) => ({ ...(await orig<typeof import('../api')>()), api: { copy } }));

function actions(dialect: Dialect) {
  const props = { onOpenConsole: vi.fn(), onOpenPsql: vi.fn(), onOpenRole: vi.fn(), onOpenData: vi.fn(), onOpenProperties: vi.fn() };
  const a: ExplorerActions = {
    dialect,
    caps: capsOf(dialect),
    quoteIdent: (n) => quoteIdentFor(dialect, n),
    qualified: (s, n) => qualifiedFor(dialect, s, n),
    objectsNodeId: () => 'objects',
    serverDb: () => 'defaultdb',
    admin: vi.fn(),
    renameFlow: vi.fn(),
    refreshNode: vi.fn(),
    openDdl: vi.fn(),
    relationNodeOf: () => null,
    columnsOf: async () => [],
    selectSql: (s, n) => `SELECT * FROM ${qualifiedFor(dialect, s, n)};`,
    sequenceSql: (_s, _n, qn) => `SEQUENCE ${qn}`,
    props,
  };
  return { a, props };
}

const database: Database = { name: 'shop', owner: 'o', encoding: 'UTF8', collation: 'C', sizeBytes: 0, comment: '', allowConn: true };
const schemaData: Schema = { name: 'Sales', owner: 'o', comment: '', system: false };
const rel = (name: string, kind: RelationKind): Relation => ({ name, kind, owner: 'o', comment: '', rowEstimate: 0, sizeBytes: 0 });
const col: Column = { name: 'Order Id', type: 'int', nullable: false, default: '', identity: '', generated: false, comment: '', position: 1 };
const role: Role = {
  name: 'app', superuser: false, createDb: false, createRole: false, inherit: true, login: true, replication: false, bypassRls: false,
  connLimit: -1, validUntil: '', memberOf: [], members: [], comment: '', system: false, host: '', privileges: [], isRole: false,
};

const nodes = {
  server: { id: ROOT_ID, parent: null, kind: 'server', label: 'srv' },
  databases: { id: DATABASES_ID, parent: ROOT_ID, kind: 'databases', label: 'dbs' },
  database: { id: 'db', parent: DATABASES_ID, kind: 'database', db: 'shop', data: database, label: 'shop' },
  schemas: { id: 'schemas', parent: 'db', kind: 'schemas', db: 'shop', label: 'schemas' },
  schema: { id: 'schema', parent: 'schemas', kind: 'schema', db: 'shop', schema: 'Sales', data: schemaData, label: 'Sales' },
  table: { id: 'table', parent: 'g', kind: 'relation', db: 'shop', schema: 'Sales', data: rel('Orders', 'table'), label: 'Orders' },
  sequence: { id: 'seq', parent: 'g', kind: 'relation', db: 'shop', schema: 'Sales', data: rel('order_seq', 'sequence'), label: 'order_seq' },
  column: { id: 'col', parent: 'g', kind: 'column', db: 'shop', schema: 'Sales', table: 'Orders', relKind: 'table', data: col, pk: false, fk: false, label: 'Order Id' },
  roles: { id: ROLES_ID, parent: ROOT_ID, kind: 'roles', label: 'roles' },
  role: { id: 'role', parent: ROLES_ID, kind: 'role', data: role, label: 'app' },
} satisfies Record<string, TreeNode>;

const labels = (items: { label: string; separator?: boolean }[]) => items.filter((x) => !x.separator).map((x) => x.label);
const item = (a: ExplorerActions, n: TreeNode, label: string) => {
  const it = menuFor(a, n).find((x) => x.label === label);
  if (!it) throw new Error(`no item ${label}`);
  return it;
};

describe('consoleFor / copyTextFor: what the shortcuts and the menu items share', () => {
  it('opens a schema console with its search path (PostgreSQL) or current schema (Oracle)', () => {
    expect(consoleFor(actions('postgres').a, nodes.schema)).toEqual({ db: 'shop', sql: 'SET search_path TO "Sales";\n\n' });
    expect(consoleFor(actions('oracle').a, nodes.schema)).toEqual({ db: 'shop', sql: 'ALTER SESSION SET CURRENT_SCHEMA = "Sales";\n\n' });
  });

  it('opens a relation console with its SELECT, a sequence with its own query', () => {
    expect(consoleFor(actions('postgres').a, nodes.table)).toEqual({ db: 'shop', sql: 'SELECT * FROM "Sales"."Orders";' });
    expect(consoleFor(actions('postgres').a, nodes.sequence)).toEqual({ db: 'shop', sql: 'SEQUENCE "Sales".order_seq' });
  });

  it('opens a bare console on the node database, else the server one', () => {
    expect(consoleFor(actions('postgres').a, nodes.database)).toEqual({ db: 'shop' });
    expect(consoleFor(actions('postgres').a, nodes.server)).toEqual({ db: 'defaultdb' });
  });

  it('copies quoted names: qualified relations, quoted columns', () => {
    expect(copyTextFor(actions('postgres').a, nodes.table)).toBe('"Sales"."Orders"');
    expect(copyTextFor(actions('mysql').a, nodes.column)).toBe('`Order Id`');
    expect(copyTextFor(actions('postgres').a, nodes.column)).toBe('"Order Id"');
    expect(copyTextFor(actions('postgres').a, nodes.role)).toBe('app');
  });

  it('the menu items do what the shortcut they show does', () => {
    for (const n of [nodes.schema, nodes.table, nodes.sequence, nodes.database]) {
      const { a, props } = actions('postgres');
      const it = menuFor(a, n).find((x) => x.shortcut && /Enter|↵/.test(x.shortcut) && x.label !== t('common.edit_2'))!;
      it.onClick!();
      const c = consoleFor(a, n);
      expect(props.onOpenConsole).toHaveBeenCalledWith(c.db, c.sql);
    }
    const { a } = actions('postgres');
    copy.mockClear();
    item(a, nodes.column, t('db.copy_name')).onClick!();
    expect(copy).toHaveBeenCalledWith('"Order Id"');
    item(a, nodes.table, t('db.copy_qualified_name')).onClick!();
    expect(copy).toHaveBeenCalledWith('"Sales"."Orders"');
  });
});

describe('menuFor per dialect', () => {
  it('PostgreSQL: databases, schemas and roles can be created, renamed and owned', () => {
    const { a } = actions('postgres');
    expect(labels(menuFor(a, nodes.server))).toEqual([t('db.new_console'), t('db.new_database_2'), t('db.new_role_2'), t('common.refresh')]);
    expect(labels(menuFor(a, nodes.database))).toEqual([
      t('db.new_console'), t('db.open_cli_here', { cli: 'psql' }), t('db.new_schema_2'), t('common.rename'), t('db.change_owner_2'),
      t('db.comment_2'), t('db.ddl'), t('common.delete_2'), t('common.refresh'),
    ]);
    expect(labels(menuFor(a, nodes.schemas))).toEqual([t('db.new_schema_2'), t('common.refresh')]);
    expect(labels(menuFor(a, nodes.schema))).toContain(t('db.comment_2'));
    expect(labels(menuFor(a, nodes.roles))).toEqual([t('db.new_role_2'), t('common.refresh')]);
    expect(labels(menuFor(a, nodes.role))).toContain(t('common.rename'));
  });

  it('MySQL: accounts, no schema level, no database rename or owner', () => {
    const { a } = actions('mysql');
    expect(labels(menuFor(a, nodes.server))).toEqual([t('db.new_console'), t('db.new_database_2'), t('db.new_account'), t('common.refresh')]);
    const db = labels(menuFor(a, nodes.database));
    expect(db).toEqual([t('db.new_console'), t('db.open_cli_here', { cli: 'mysql' }), t('db.new_table_2'), t('db.ddl'), t('common.delete_2'), t('common.refresh')]);
    expect(labels(menuFor(a, nodes.roles))).toEqual([t('db.new_account'), t('common.refresh')]);
  });

  it('Oracle: the service cannot be created, dropped nor renamed; schemas are accounts', () => {
    const { a } = actions('oracle');
    expect(labels(menuFor(a, nodes.server))).toEqual([t('db.new_console'), t('db.new_account'), t('common.refresh')]);
    expect(labels(menuFor(a, nodes.databases))).toEqual([t('common.refresh')]);
    expect(labels(menuFor(a, nodes.database))).toEqual([t('db.new_console'), t('db.open_cli_here', { cli: 'sqlplus' }), t('db.new_account'), t('common.refresh')]);
    expect(labels(menuFor(a, nodes.schemas))).toEqual([t('db.new_account'), t('common.refresh')]);
    const schema = labels(menuFor(a, nodes.schema));
    expect(schema).not.toContain(t('common.rename'));
    expect(schema).not.toContain(t('db.comment_2'));
    expect(labels(menuFor(a, nodes.role))).not.toContain(t('common.rename'));
  });
});
