// Children of an explorer node, read from the server: the tree content, without
// state (the explorer keeps the tree and merges what this returns).
import { t } from '../i18n';
import { Database, dbapi, RelationKind, roleKey, ServerInfo, TableDetails } from './dbapi';
import { capsOf, Dialect, serverLabel } from './dialect';
import {
  childId,
  constraintKindLabel,
  DATABASES_ID,
  databaseId,
  formatRows,
  formatSize,
  GroupKind,
  groupId,
  groupLabel,
  groupOf,
  hasDetails,
  list,
  relationKindLabel,
  ROLES_ID,
  ROOT_ID,
  routineSignature,
  schemaId,
  schemasId,
  TreeNode,
} from './explorer-model';

export interface Fetched {
  nodes: TreeNode[];
  children: Record<string, string[]>;
  /** Nodes to expand the first time (e.g. "Schémas" under a database). */
  expand?: string[];
}

export interface FetchContext {
  tabId: string;
  dialect: Dialect;
  api: Pick<typeof dbapi, 'databases' | 'schemas' | 'objects' | 'tableDetails' | 'roles'>;
  /** The databases were listed (the tab's database selector). */
  onDatabases: (dbs: Database[]) => void;
  /** Details of a relation were read (kept for the menus). */
  onDetails: (id: string, d: TableDetails) => void;
}

/** Root node of the tree: the server, labelled with its engine and version. */
export const serverNode = (server: ServerInfo | null): TreeNode => ({
  id: ROOT_ID,
  parent: null,
  kind: 'server',
  label:
    server && server.dialect !== 'postgres'
      ? `${serverLabel(server.dialect, server.version)} ${server.version}`
      : server
        ? t('db.postgresql', { version: server.version })
        : 'PostgreSQL',
  hint: server?.currentUser,
});

type GroupFields = { db: string; schema: string; table?: string; relKind?: RelationKind };

/**
 * Children of `parent` sorted in groups (tables, columns…): `group` adds a group
 * node with the children `make` builds, skipped when empty unless `always`.
 */
function groups(parent: string, fields: GroupFields) {
  const out: Fetched = { nodes: [], children: { [parent]: [] } };
  const group = (g: GroupKind, always: boolean, make: (gid: string) => TreeNode[]) => {
    const gid = groupId(parent, g);
    const kids = make(gid);
    if (!kids.length && !always) return;
    out.nodes.push({ id: gid, parent, kind: 'group', group: g, ...fields, label: groupLabel(g), count: kids.length }, ...kids);
    out.children[parent].push(gid);
    out.children[gid] = kids.map((k) => k.id);
  };
  return { out, group };
}

/** Tables, views, routines, types of a schema (MySQL: of a database). */
async function objectsOf(ctx: FetchContext, n: { id: string; db: string; schema: string }): Promise<Fetched> {
  const objs = await ctx.api.objects(ctx.tabId, n.db, n.schema);
  const rels = list(objs.relations).sort((a, b) => a.name.localeCompare(b.name));
  const routines = list(objs.routines).sort((a, b) => a.name.localeCompare(b.name) || a.arguments.localeCompare(b.arguments));
  const types = list(objs.types).sort();
  const { out, group } = groups(n.id, { db: n.db, schema: n.schema });
  const relGroup = (g: GroupKind, always: boolean) =>
    group(g, always, (gid) =>
      rels
        .filter((r) => groupOf(r.kind) === g)
        .map((r) => ({
          id: childId(gid, `r:${r.name}`),
          parent: gid,
          kind: 'relation' as const,
          db: n.db,
          schema: n.schema,
          data: r,
          label: r.name,
          hint: [formatRows(r.rowEstimate), formatSize(r.sizeBytes)].filter(Boolean).join(' · '),
          title: [relationKindLabel(r.kind), r.comment].filter(Boolean).join('\n'),
          leaf: !hasDetails(r.kind),
        })),
    );
  relGroup('tables', true);
  relGroup('views', false);
  relGroup('matviews', false);
  relGroup('sequences', false);
  group('functions', false, (gid) =>
    routines.map((r) => ({
      id: childId(gid, `f:${routineSignature(r)}`),
      parent: gid,
      kind: 'routine' as const,
      db: n.db,
      schema: n.schema,
      data: r,
      label: routineSignature(r),
      hint: r.returns ? `→ ${r.returns}` : r.kind,
      title: [r.comment, `${r.kind} · ${r.language}`].filter(Boolean).join('\n'),
      leaf: true,
    })),
  );
  group('types', false, (gid) =>
    types.map((name) => ({ id: childId(gid, `t:${name}`), parent: gid, kind: 'type' as const, db: n.db, schema: n.schema, name, label: name, leaf: true })),
  );
  return out;
}

/** Columns, keys, indexes, foreign keys and triggers of a relation. */
async function detailsOf(ctx: FetchContext, n: Extract<TreeNode, { kind: 'relation' }>): Promise<Fetched> {
  const d = await ctx.api.tableDetails(ctx.tabId, n.db, n.schema, n.data.name);
  ctx.onDetails(n.id, d);
  const pk = new Set(list(d.primaryKey));
  const cons = list(d.constraints);
  const fkCols = new Set(cons.filter((c) => c.kind === 'foreign').flatMap((c) => list(c.columns)));
  const base = { db: n.db, schema: n.schema, table: n.data.name };
  const { out, group } = groups(n.id, { ...base, relKind: n.data.kind });
  group('columns', true, (gid) =>
    list(d.columns)
      .sort((a, b) => a.position - b.position)
      .map((c) => ({
        id: childId(gid, `c:${c.name}`),
        parent: gid,
        kind: 'column' as const,
        ...base,
        relKind: n.data.kind,
        data: c,
        pk: pk.has(c.name),
        fk: fkCols.has(c.name),
        label: c.name,
        hint: `${c.type}${c.nullable ? '' : ' · NOT NULL'}`,
        title: [
          c.type,
          c.nullable ? t('db.nullable') : t('db.not_null'),
          c.identity ? t('db.identity_2', { mode: c.identity }) : c.default ? t('db.default_2', { expr: c.default }) : '',
          c.comment,
        ]
          .filter(Boolean)
          .join('\n'),
        leaf: true,
      })),
  );
  group('keys', false, (gid) =>
    cons
      .filter((c) => c.kind !== 'foreign')
      .map((c) => ({ id: childId(gid, `k:${c.name}`), parent: gid, kind: 'constraint' as const, ...base, data: c, label: c.name, hint: `${constraintKindLabel(c.kind)} (${list(c.columns).join(', ')})`, title: c.definition, leaf: true })),
  );
  group('indexes', false, (gid) =>
    list(d.indexes).map((i) => ({
      id: childId(gid, `i:${i.name}`),
      parent: gid,
      kind: 'index' as const,
      ...base,
      data: i,
      label: i.name,
      hint: `${i.unique ? `${t('db.unique_hint')} · ` : ''}${i.method} (${list(i.columns).join(', ')})`,
      title: i.definition,
      leaf: true,
    })),
  );
  group('fks', false, (gid) =>
    cons
      .filter((c) => c.kind === 'foreign')
      .map((c) => ({
        id: childId(gid, `k:${c.name}`),
        parent: gid,
        kind: 'constraint' as const,
        ...base,
        data: c,
        label: c.name,
        hint: `(${list(c.columns).join(', ')}) → ${c.refSchema && c.refSchema !== n.schema ? `${c.refSchema}.` : ''}${c.refTable}`,
        title: c.definition,
        leaf: true,
      })),
  );
  group('triggers', false, (gid) =>
    list(d.triggers).map((tr) => ({ id: childId(gid, `tr:${tr.name}`), parent: gid, kind: 'trigger' as const, ...base, data: tr, label: tr.name, hint: tr.enabled ? '' : t('db.disabled'), title: tr.definition, leaf: true })),
  );
  return out;
}

/** Children of a node, read from the server (nothing for the other nodes). */
export async function fetchChildren(ctx: FetchContext, n: TreeNode): Promise<Fetched> {
  const caps = capsOf(ctx.dialect);
  switch (n.kind) {
    case 'server': {
      const dbs: TreeNode = { id: DATABASES_ID, parent: n.id, kind: 'databases', label: t('common.databases') };
      const label = ctx.dialect === 'mysql' ? t('db.accounts') : ctx.dialect === 'oracle' ? t('db.users_and_roles') : t('db.roles');
      const roles: TreeNode = { id: ROLES_ID, parent: n.id, kind: 'roles', label };
      return { nodes: [dbs, roles], children: { [n.id]: [DATABASES_ID, ROLES_ID] } };
    }
    case 'databases': {
      const dbs = list(await ctx.api.databases(ctx.tabId)).sort((a, b) => a.name.localeCompare(b.name));
      ctx.onDatabases(dbs);
      const nodes: TreeNode[] = dbs.map((d) => ({
        id: databaseId(d.name),
        parent: n.id,
        kind: 'database',
        db: d.name,
        data: d,
        label: d.name,
        hint: formatSize(d.sizeBytes),
        title: [d.comment, t('db.owner_2', { owner: d.owner }), `${d.encoding} · ${d.collation}`].filter(Boolean).join('\n'),
      }));
      return { nodes, children: { [n.id]: nodes.map((x) => x.id) } };
    }
    case 'database': {
      // MySQL: the objects sit directly under the database.
      if (!caps.schemas) return objectsOf(ctx, { id: n.id, db: n.db, schema: n.db });
      const id = schemasId(n.db);
      const node: TreeNode = { id, parent: n.id, kind: 'schemas', db: n.db, label: t('db.schemas') };
      return { nodes: [node], children: { [n.id]: [id] }, expand: [id] };
    }
    case 'schemas': {
      const schemas = list(await ctx.api.schemas(ctx.tabId, n.db)).sort((a, b) => Number(a.system) - Number(b.system) || a.name.localeCompare(b.name));
      const nodes: TreeNode[] = schemas.map((s) => ({
        id: schemaId(n.db, s.name),
        parent: n.id,
        kind: 'schema',
        db: n.db,
        schema: s.name,
        data: s,
        label: s.name,
        title: [s.comment, t('db.owner_2', { owner: s.owner })].filter(Boolean).join('\n'),
      }));
      return { nodes, children: { [n.id]: nodes.map((x) => x.id) } };
    }
    case 'schema':
      return objectsOf(ctx, n);
    case 'relation':
      return detailsOf(ctx, n);
    case 'roles': {
      const roles = list(await ctx.api.roles(ctx.tabId)).sort((a, b) => Number(a.system) - Number(b.system) || a.name.localeCompare(b.name));
      const nodes: TreeNode[] = roles.map((r) => ({
        id: childId(n.id, `role:${roleKey(r)}`),
        parent: n.id,
        kind: 'role',
        data: r,
        label: roleKey(r),
        hint: [
          r.superuser ? t('db.superuser') : '',
          caps.accounts ? (r.isRole ? t('db.mysql_role') : r.login ? '' : t('db.locked')) : r.login ? '' : t('db.group'),
        ]
          .filter(Boolean)
          .join(' · '),
        title: [r.comment, list(r.memberOf).length ? t('db.member_2', { roles: list(r.memberOf).join(', ') }) : ''].filter(Boolean).join('\n'),
        leaf: true,
      }));
      return { nodes, children: { [n.id]: nodes.map((x) => x.id) } };
    }
    default:
      return { nodes: [], children: { [n.id]: [] } };
  }
}
