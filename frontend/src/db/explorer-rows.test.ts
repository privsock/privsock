import { describe, expect, it } from 'vitest';
import type { Schema } from './dbapi';
import { childId, ROOT_ID, Tree, TreeNode } from './explorer-model';
import { RowOptions, visibleChildren, visibleRows } from './explorer-rows';

const schema = (name: string, system = false): Schema => ({ name, owner: 'o', comment: '', system });

// server ─ a (folder) ─ public, pg_catalog (system)
//        └ b (folder, loaded, empty)
const A = childId(ROOT_ID, 'a');
const B = childId(ROOT_ID, 'b');
const PUBLIC = childId(A, 'public');
const CATALOG = childId(A, 'pg_catalog');
const node = (id: string, parent: string | null, label: string): TreeNode => ({ id, parent, kind: 'databases', label });
const tree: Tree = {
  nodes: {
    [ROOT_ID]: { id: ROOT_ID, parent: null, kind: 'server', label: 'srv' },
    [A]: node(A, ROOT_ID, 'alpha'),
    [B]: node(B, ROOT_ID, 'beta'),
    [PUBLIC]: { id: PUBLIC, parent: A, kind: 'schema', db: 'd', schema: 'public', data: schema('public'), label: 'public', leaf: true },
    [CATALOG]: { id: CATALOG, parent: A, kind: 'schema', db: 'd', schema: 'pg_catalog', data: schema('pg_catalog', true), label: 'pg_catalog', leaf: true },
  },
  children: { [ROOT_ID]: [A, B], [A]: [PUBLIC, CATALOG], [B]: [] },
};

const opts = (o: Partial<RowOptions> = {}): RowOptions => ({ expanded: new Set([ROOT_ID]), errors: {}, needle: '', showSystemSchemas: false, showSystemRoles: false, ...o });
const ids = (o: Partial<RowOptions>) => visibleRows(tree, opts(o)).rows.map((r) => (r.type === 'node' ? `${'  '.repeat(r.depth)}${tree.nodes[r.id].label}` : `${'  '.repeat(r.depth)}<${r.type}>`));

describe('visibleRows', () => {
  it('shows the expanded nodes, hiding system schemas unless asked', () => {
    expect(ids({})).toEqual(['srv', '  alpha', '  beta']);
    expect(ids({ expanded: new Set([ROOT_ID, A]) })).toEqual(['srv', '  alpha', '    public', '  beta']);
    expect(ids({ expanded: new Set([ROOT_ID, A]), showSystemSchemas: true })).toEqual(['srv', '  alpha', '    public', '    pg_catalog', '  beta']);
    expect(visibleChildren(tree, A, { showSystemSchemas: false, showSystemRoles: false })).toEqual([PUBLIC]);
  });

  it('says when a loaded node is empty, and shows its load error', () => {
    expect(ids({ expanded: new Set([ROOT_ID, B]) })).toEqual(['srv', '  alpha', '  beta', '    <empty>']);
    const { rows } = visibleRows(tree, opts({ expanded: new Set([ROOT_ID, B]), errors: { [B]: 'boom' } }));
    expect(rows.slice(-1)).toEqual([{ type: 'error', id: B, depth: 2, message: 'boom' }]);
  });

  it('filters: matches and their ancestors, opened even when collapsed', () => {
    const r = visibleRows(tree, opts({ expanded: new Set([ROOT_ID]), needle: 'pub' }));
    expect(r.rows.map((x) => x.id)).toEqual([ROOT_ID, A, PUBLIC]);
    expect([...r.matchInside].sort()).toEqual([ROOT_ID, A].sort());
  });

  it('filters: a matching node opened by the user shows all its children', () => {
    expect(ids({ expanded: new Set([ROOT_ID, A]), needle: 'alp' })).toEqual(['srv', '  alpha', '    public']);
    expect(ids({ expanded: new Set([ROOT_ID]), needle: 'alp' })).toEqual(['srv', '  alpha']);
  });
});
