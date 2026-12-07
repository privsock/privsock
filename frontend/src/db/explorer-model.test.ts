import { afterEach, describe, expect, it } from 'vitest';
import { setLanguage } from '../i18n';
import type { Relation, RelationKind, Routine } from './dbapi';
import {
  childId,
  constraintKindLabel,
  DATABASES_ID,
  databaseId,
  ddlTarget,
  formatRows,
  formatSize,
  groupId,
  groupLabel,
  groupOf,
  hasData,
  hasDetails,
  isQueryFailure,
  isTableKind,
  list,
  loadable,
  queryErrorText,
  relationId,
  relationKindLabel,
  ROLES_ID,
  ROOT_ID,
  routineSignature,
  schemaId,
  schemasId,
  TreeNode,
} from './explorer-model';

afterEach(() => setLanguage('fr'));

const rel = (name: string, kind: RelationKind): Relation => ({ name, kind, owner: 'o', comment: '', rowEstimate: 0, sizeBytes: 0 });
const routine: Routine = { name: 'add', kind: 'function', arguments: 'a integer, b integer', returns: 'integer', language: 'sql', owner: 'o', comment: '' };

describe('formatSize / formatRows', () => {
  it('formats sizes with binary units and one decimal below 100', () => {
    setLanguage('en');
    expect(formatSize(0)).toBe('0 B');
    expect(formatSize(1023)).toBe('1,023 B');
    expect(formatSize(1536)).toBe('1.5 KB');
    expect(formatSize(150 * 1024)).toBe('150 KB');
    expect(formatSize(5 * 1024 ** 3)).toBe('5 GB');
    expect(formatSize(3 * 1024 ** 5)).toBe('3,072 TB'); // no unit above TB
  });

  it('uses French units and number format by default', () => {
    expect(formatSize(1536)).toBe('1,5 Ko');
    expect(formatSize(2 * 1024 ** 2)).toBe('2 Mo');
  });

  it('returns an empty string for unknown sizes and row counts', () => {
    expect(formatSize(-1)).toBe('');
    expect(formatSize(null as unknown as number)).toBe('');
    expect(formatRows(-1)).toBe('');
    expect(formatRows(undefined as unknown as number)).toBe('');
  });

  it('formats row estimates rounded, with the locale grouping', () => {
    setLanguage('en');
    expect(formatRows(1234.6)).toBe('~1,235 rows');
    setLanguage('fr');
    expect(formatRows(0)).toBe('~0 lignes');
    expect(formatRows(1200)).toMatch(/^~1\s200 lignes$/u);
  });
});

describe('query errors', () => {
  it('joins the message, detail and hint', () => {
    expect(queryErrorText({ message: 'syntax error', detail: '', hint: '', code: '42601', position: 3 })).toBe('syntax error');
    expect(queryErrorText({ message: 'duplicate key', detail: 'Key (id)=(1) exists.', hint: 'Use another id', code: '23505', position: 0 })).toBe(
      'duplicate key\nDétail\u00a0: Key (id)=(1) exists.\nConseil\u00a0: Use another id',
    );
  });

  it('detects failed results', () => {
    expect(isQueryFailure(null)).toBe(false);
    expect(isQueryFailure({ sets: [], notices: null, txStatus: 'idle', error: null })).toBe(false);
    expect(isQueryFailure({ sets: null, notices: null, txStatus: 'failed', error: { message: 'x', detail: '', hint: '', code: '', position: 0 } })).toBe(true);
  });

  it('turns null lists into empty arrays', () => {
    expect(list(null)).toEqual([]);
    expect(list([1])).toEqual([1]);
  });
});

describe('relation kinds', () => {
  it('knows which kinds have data, details and table semantics', () => {
    const kinds: RelationKind[] = ['table', 'partitioned', 'foreign', 'view', 'matview', 'sequence'];
    expect(kinds.filter(hasData)).toEqual(['table', 'partitioned', 'foreign', 'view', 'matview']);
    expect(kinds.filter(hasDetails)).toEqual(['table', 'partitioned', 'foreign', 'view', 'matview']);
    expect(kinds.filter(isTableKind)).toEqual(['table', 'partitioned', 'foreign']);
  });

  it('puts each relation kind in its tree group', () => {
    expect(groupOf('table')).toBe('tables');
    expect(groupOf('partitioned')).toBe('tables');
    expect(groupOf('foreign')).toBe('tables');
    expect(groupOf('view')).toBe('views');
    expect(groupOf('matview')).toBe('matviews');
    expect(groupOf('sequence')).toBe('sequences');
  });

  it('labels groups, kinds and constraints, translated', () => {
    expect(groupLabel('matviews')).toBe('Vues matérialisées');
    expect(relationKindLabel('partitioned')).toBe('Table partitionnée');
    expect(constraintKindLabel('foreign')).toBe('Clé étrangère');
    setLanguage('en');
    expect(groupLabel('fks')).not.toBe('Clés étrangères');
    expect(relationKindLabel('view')).not.toBe('Vue');
  });
});

describe('node ids', () => {
  it('builds unique, hierarchical ids', () => {
    expect(DATABASES_ID.startsWith(ROOT_ID)).toBe(true);
    expect(ROLES_ID).not.toBe(DATABASES_ID);
    expect(schemasId('shop').startsWith(databaseId('shop'))).toBe(true);
    expect(schemaId('shop', 'public').startsWith(schemasId('shop'))).toBe(true);
    expect(databaseId('shop')).not.toBe(databaseId('shop2'));
  });

  it('does not confuse names containing separators-like characters', () => {
    // A database "a/b" and a database "a" with a child "b" must not collide.
    expect(databaseId('a/b')).not.toBe(childId(databaseId('a'), 'b'));
    expect(schemaId('db', 'x')).not.toBe(schemaId('db:x', ''));
  });

  it('places relations under the group of their kind', () => {
    const s = schemaId('shop', 'public');
    expect(relationId('shop', 'public', rel('orders', 'table'))).toBe(childId(groupId(s, 'tables'), 'r:orders'));
    expect(relationId('shop', 'public', rel('v', 'view'))).toBe(childId(groupId(s, 'views'), 'r:v'));
    // Same name, different kinds: different nodes.
    expect(relationId('shop', 'public', rel('x', 'table'))).not.toBe(relationId('shop', 'public', rel('x', 'sequence')));
  });
});

describe('loadable / ddlTarget', () => {
  const base = { id: 'id', parent: null, label: 'l' };
  const relation = (kind: RelationKind): TreeNode => ({ ...base, kind: 'relation', db: 'shop', schema: 'public', data: rel('orders', kind) });

  it('reloads server-backed nodes and relations with details only', () => {
    expect(loadable({ ...base, kind: 'server' })).toBe(true);
    expect(loadable({ ...base, kind: 'roles' })).toBe(true);
    expect(loadable(relation('table'))).toBe(true);
    expect(loadable(relation('sequence'))).toBe(false);
    expect(loadable({ ...base, kind: 'group', group: 'tables', db: 'shop', schema: 'public' })).toBe(false);
  });

  it('builds the DDL request of each object kind', () => {
    expect(ddlTarget({ ...base, kind: 'database', db: 'shop', data: {} as never })).toEqual({ db: 'shop', kind: 'database', schema: '', name: 'shop' });
    expect(ddlTarget({ ...base, kind: 'schema', db: 'shop', schema: 'sales', data: {} as never })).toEqual({ db: 'shop', kind: 'schema', schema: 'sales', name: 'sales' });
    expect(ddlTarget(relation('matview'))).toEqual({ db: 'shop', kind: 'matview', schema: 'public', name: 'orders' });
    expect(ddlTarget({ ...base, kind: 'routine', db: 'shop', schema: 'public', data: routine })).toEqual({
      db: 'shop',
      kind: 'function',
      schema: 'public',
      name: 'add(a integer, b integer)',
    });
    expect(ddlTarget({ ...base, kind: 'index', db: 'shop', schema: 'public', table: 'orders', data: { name: 'orders_pkey' } as never })).toEqual({
      db: 'shop',
      kind: 'index',
      schema: 'public',
      name: 'orders_pkey',
    });
    expect(ddlTarget({ ...base, kind: 'role', data: { name: 'app' } as never })).toEqual({ db: '', kind: 'role', schema: '', name: 'app' });
    expect(ddlTarget({ ...base, kind: 'server' })).toBeNull();
    expect(ddlTarget({ ...base, kind: 'group', group: 'tables', db: 'shop', schema: 'public' })).toBeNull();
  });

  it('writes routine signatures with their arguments', () => {
    expect(routineSignature({ ...routine, arguments: '' })).toBe('add()');
  });
});
