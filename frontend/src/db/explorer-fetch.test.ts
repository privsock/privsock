import { describe, expect, it, vi } from 'vitest';
import { t } from '../i18n';
import { makeFake } from '../test/fakeDbApi';
import type { DbApi } from '../test/fakeDbApi';
import type { Constraint, Database, Relation, Role, SchemaObjects, TableDetails } from './dbapi';
import { Dialect } from './dialect';
import { FetchContext, fetchChildren, serverNode } from './explorer-fetch';
import { childId, DATABASES_ID, databaseId, groupId, ROLES_ID, ROOT_ID, schemaId, schemasId, TreeNode } from './explorer-model';

const db: Database = { name: 'shop', owner: 'o', encoding: 'UTF8', collation: 'C', sizeBytes: 0, comment: '', allowConn: true };
const rel = (name: string, kind: Relation['kind']): Relation => ({ name, kind, owner: 'o', comment: '', rowEstimate: -1, sizeBytes: -1 });
const role = (name: string, extra: Partial<Role> = {}): Role => ({
  name, superuser: false, createDb: false, createRole: false, inherit: true, login: true, replication: false, bypassRls: false,
  connLimit: -1, validUntil: '', memberOf: [], members: [], comment: '', system: false, host: '', privileges: [], isRole: false, ...extra,
});

function context(dialect: Dialect, impl: Parameters<ReturnType<typeof makeFake<DbApi>>['reset']>[0]) {
  const fake = makeFake<DbApi>('dbapi');
  fake.reset(impl);
  const c: FetchContext = { tabId: 'tab', dialect, api: fake.api, onDatabases: vi.fn(), onDetails: vi.fn() };
  return c;
}

const server = serverNode(null);
const databaseNode: TreeNode = { id: databaseId('shop'), parent: DATABASES_ID, kind: 'database', db: 'shop', data: db, label: 'shop' };
const schemaNode: TreeNode = { id: schemaId('shop', 'public'), parent: schemasId('shop'), kind: 'schema', db: 'shop', schema: 'public', data: { name: 'public', owner: 'o', comment: '', system: false }, label: 'public' };

describe('fetchChildren', () => {
  it('lists databases and roles under the server, the roles named per dialect', async () => {
    const pg = await fetchChildren(context('postgres', {}), server);
    expect(pg.children[ROOT_ID]).toEqual([DATABASES_ID, ROLES_ID]);
    expect(pg.nodes.find((n) => n.id === ROLES_ID)?.label).toBe(t('db.roles'));
    expect((await fetchChildren(context('mysql', {}), server)).nodes.find((n) => n.id === ROLES_ID)?.label).toBe(t('db.accounts'));
    expect((await fetchChildren(context('oracle', {}), server)).nodes.find((n) => n.id === ROLES_ID)?.label).toBe(t('db.users_and_roles'));
  });

  it('sorts the databases and reports them', async () => {
    const c = context('postgres', { databases: vi.fn().mockResolvedValue([{ ...db, name: 'zoo' }, db]) });
    const f = await fetchChildren(c, { id: DATABASES_ID, parent: ROOT_ID, kind: 'databases', label: '' });
    expect(f.children[DATABASES_ID]).toEqual([databaseId('shop'), databaseId('zoo')]);
    expect(c.onDatabases).toHaveBeenCalledWith([db, { ...db, name: 'zoo' }]);
  });

  it('puts a schemas folder under a database, opened, or the objects directly without schemas (MySQL)', async () => {
    const pg = await fetchChildren(context('postgres', {}), databaseNode);
    expect(pg.children[databaseNode.id]).toEqual([schemasId('shop')]);
    expect(pg.expand).toEqual([schemasId('shop')]);

    const objects = vi.fn().mockResolvedValue({ relations: [rel('orders', 'table')], routines: [], types: [] } satisfies SchemaObjects);
    const my = await fetchChildren(context('mysql', { objects }), databaseNode);
    expect(objects).toHaveBeenCalledWith('tab', 'shop', 'shop');
    expect(my.children[databaseNode.id]).toEqual([groupId(databaseNode.id, 'tables')]);
  });

  it('groups the objects of a schema by kind, keeping an empty tables group only', async () => {
    const objects = vi.fn().mockResolvedValue({
      relations: [rel('v', 'view'), rel('orders', 'table'), rel('x', 'sequence'), rel('p', 'partitioned'), rel('x', 'table')],
      routines: [{ name: 'f', arguments: 'int', returns: 'int', kind: 'function', language: 'sql', comment: '', owner: 'o' }],
      types: [],
    } satisfies SchemaObjects);
    const f = await fetchChildren(context('postgres', { objects }), schemaNode);
    const s = schemaNode.id;
    expect(f.children[s]).toEqual([groupId(s, 'tables'), groupId(s, 'views'), groupId(s, 'sequences'), groupId(s, 'functions')]);
    expect(f.children[groupId(s, 'tables')]).toEqual(['orders', 'p', 'x'].map((n) => childId(groupId(s, 'tables'), `r:${n}`)));
    // Same name, different kinds: different nodes.
    expect(f.children[groupId(s, 'sequences')]).toEqual([childId(groupId(s, 'sequences'), 'r:x')]);
    expect(f.nodes.find((n) => n.id === groupId(s, 'tables'))).toMatchObject({ kind: 'group', count: 3, db: 'shop', schema: 'public' });

    const empty = await fetchChildren(context('postgres', { objects: vi.fn().mockResolvedValue({ relations: [], routines: [], types: [] }) }), schemaNode);
    expect(empty.children[s]).toEqual([groupId(s, 'tables')]);
  });

  it('reads the details of a relation into columns, keys, indexes and foreign keys', async () => {
    const pk: Constraint = { name: 'orders_pkey', kind: 'primary', columns: ['id'], definition: 'PRIMARY KEY (id)', refSchema: '', refTable: '', refColumns: [] };
    const fk: Constraint = { name: 'orders_customer', kind: 'foreign', columns: ['customer'], definition: 'FOREIGN KEY', refSchema: 'crm', refTable: 'customers', refColumns: ['id'] };
    const d: TableDetails = {
      schema: 'public',
      name: 'orders',
      kind: 'table',
      columns: [
        { name: 'customer', type: 'int', nullable: true, default: '', identity: '', generated: false, comment: '', position: 2 },
        { name: 'id', type: 'int', nullable: false, default: '', identity: '', generated: false, comment: '', position: 1 },
      ],
      constraints: [pk, fk],
      indexes: [],
      triggers: [],
      primaryKey: ['id'],
      comment: '',
    };
    const c = context('postgres', { tableDetails: vi.fn().mockResolvedValue(d) });
    const node: TreeNode = { id: 'rel', parent: 'g', kind: 'relation', db: 'shop', schema: 'public', data: rel('orders', 'table'), label: 'orders' };
    const f = await fetchChildren(c, node);
    expect(c.onDetails).toHaveBeenCalledWith('rel', d);
    expect(f.children.rel).toEqual([groupId('rel', 'columns'), groupId('rel', 'keys'), groupId('rel', 'fks')]);
    const cols = f.children[groupId('rel', 'columns')].map((id) => f.nodes.find((n) => n.id === id));
    expect(cols.map((n) => n?.label)).toEqual(['id', 'customer']);
    expect(cols.map((n) => n?.kind === 'column' && [n.pk, n.fk])).toEqual([[true, false], [false, true]]);
    expect(f.nodes.find((n) => n.id === groupId('rel', 'columns'))).toMatchObject({ table: 'orders', relKind: 'table' });
    expect(f.nodes.find((n) => n.label === 'orders_customer')?.hint).toBe('(customer) → crm.customers');
  });

  it('marks accounts as roles or locked, PostgreSQL roles without login as groups', async () => {
    const roles = vi.fn().mockResolvedValue([role('b', { login: false }), role('a', { system: true }), role('r', { isRole: true, login: false })]);
    const rolesNode: TreeNode = { id: ROLES_ID, parent: ROOT_ID, kind: 'roles', label: '' };
    const pg = await fetchChildren(context('postgres', { roles }), rolesNode);
    expect(pg.nodes.map((n) => [n.label, n.hint])).toEqual([['b', t('db.group')], ['r', t('db.group')], ['a', '']]);
    const ora = await fetchChildren(context('oracle', { roles }), rolesNode);
    expect(ora.nodes.map((n) => [n.label, n.hint])).toEqual([['b', t('db.locked')], ['r', t('db.mysql_role')], ['a', '']]);
  });
});
