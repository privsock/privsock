// Database explorer: lazy-loaded tree of a PostgreSQL server (databases,
// schemas, objects, columns…, roles) or of a MySQL / MariaDB server
// (databases, objects…, accounts: no schema level), with IntelliJ-like
// context menus and administration actions (form → SQL preview → execution).
import { MouseEvent as ReactMouseEvent, ReactNode, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import {
  AlertCircle,
  Check,
  ChevronDown,
  ChevronRight,
  ChevronsDownUp,
  CircleCheck,
  Columns3,
  Database as DatabaseIcon,
  Eye,
  Folder,
  Hash,
  Key,
  KeyRound,
  Layers,
  Link2,
  ListOrdered,
  Loader2,
  Rows3,
  Search,
  Server,
  Settings2,
  Shapes,
  SquareFunction,
  Table2,
  TableProperties,
  User,
  Users,
  X,
  Zap,
} from 'lucide-react';
import { errorMessage } from '../api';
import ContextMenu, { MenuItem } from '../components/ContextMenu';
import { useAsk } from '../components/Ask';
import { t } from '../i18n';
import { Database, dbapi, Operation, RelationKind, roleKey, ServerInfo, TableDetails } from './dbapi';
import { Dialect, dialectOf, qualifiedFor, quoteIdentFor, serverLabel } from './dialect';
import { AdminDialog, AdminRequest } from './AdminDialogs';
import { consoleFor, copyTextFor, dropRequest, ExplorerActions, menuFor, renameRequest } from './explorer-menu';
import { useExplorerKeys } from './useExplorerKeys';
import {
  childId,
  constraintKindLabel,
  DATABASES_ID,
  databaseId,
  ddlTarget,
  formatRows,
  formatSize,
  GroupKind,
  groupId,
  groupLabel,
  hasData,
  hasDetails,
  list,
  loadable,
  relationKindLabel,
  ROLES_ID,
  ROOT_ID,
  routineSignature,
  schemaId,
  schemasId,
  TreeNode,
} from './explorer-model';
import './explorer.css';

export interface DdlTarget {
  db: string;
  kind: string;
  schema: string;
  name: string;
}

/** Imperative access for the tab (toolbar refresh, role editor saves). */
export interface ExplorerHandle {
  refreshAll: () => void;
  refreshRoles: () => void;
  /** What a snapshot of the tab keeps (moving it to another window). */
  state: () => ExplorerState;
}

/** Expansion, selection and filters of the explorer (snapshot of the tab). */
export interface ExplorerState {
  expanded: string[];
  selected: string | null;
  filter: string;
  showSystemSchemas: boolean;
  showSystemRoles: boolean;
}

export interface ExplorerProps {
  tabId: string;
  server: ServerInfo | null;
  handleRef: { current: ExplorerHandle | null };
  onSelectDb: (db: string | null) => void;
  onDatabases: (dbs: Database[]) => void;
  onOpenData: (db: string, schema: string, table: string, kind: RelationKind) => void;
  onOpenProperties: (db: string, schema: string, table: string) => void;
  onOpenDdl: (target: DdlTarget) => void;
  onOpenConsole: (db: string, sql?: string) => void;
  onOpenPsql: (db: string) => void;
  onOpenRole: (name: string | null) => void;
  /** State restored at mount (the tab came from another window). */
  initialState?: ExplorerState;
}

interface Tree {
  nodes: Record<string, TreeNode>;
  /** Loaded children (absent: not loaded). */
  children: Record<string, string[]>;
}

interface Fetched {
  nodes: TreeNode[];
  children: Record<string, string[]>;
  /** Nodes to expand the first time (e.g. "Schémas" under a database). */
  expand?: string[];
}

type Row =
  | { type: 'node'; id: string; depth: number }
  | { type: 'error'; id: string; depth: number; message: string }
  | { type: 'empty'; id: string; depth: number };

const serverNode = (server: ServerInfo | null): TreeNode => ({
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

export default function Explorer(p: ExplorerProps) {
  const { tabId, server } = p;
  const dialect: Dialect = dialectOf(server?.dialect);
  const my = dialect === 'mysql';
  /** Oracle: one database (the service), schemas = users, no database / schema DDL. */
  const ora = dialect === 'oracle';
  const quoteIdent = (name: string) => quoteIdentFor(dialect, name);
  const qualified = (schema: string, name: string) => qualifiedFor(dialect, schema, name);
  /** Node holding the objects of a schema (MySQL: the database itself). */
  const objectsNodeId = (db: string, schema: string) => (my ? databaseId(db) : schemaId(db, schema));
  const ask = useAsk();
  const [tree, setTree] = useState<Tree>({ nodes: { [ROOT_ID]: serverNode(server) }, children: {} });
  const [loading, setLoading] = useState<Record<string, boolean>>({});
  const [errors, setErrors] = useState<Record<string, string>>({});
  const init = p.initialState;
  const [expanded, setExpanded] = useState<Set<string>>(() => new Set(init ? [ROOT_ID, ...init.expanded] : [ROOT_ID, DATABASES_ID]));
  const [selected, setSelected] = useState<string | null>(init?.selected ?? null);
  const [filter, setFilter] = useState(init?.filter ?? '');
  const [showSystemSchemas, setShowSystemSchemas] = useState(init?.showSystemSchemas ?? false);
  const [showSystemRoles, setShowSystemRoles] = useState(init?.showSystemRoles ?? false);
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null);
  const [dialog, setDialog] = useState<{ req: AdminRequest; refresh: string[] } | null>(null);
  const treeRef = useRef(tree);
  treeRef.current = tree;
  const expandedRef = useRef(expanded);
  expandedRef.current = expanded;
  const requests = useRef<Record<string, number>>({});
  const details = useRef<Record<string, TableDetails>>({});
  const listRef = useRef<HTMLDivElement>(null);
  const filterRef = useRef<HTMLInputElement>(null);
  const propsRef = useRef(p);
  propsRef.current = p;

  // ------------------------------------------------------------ loading

  /** Tables, views, routines, types of a schema (MySQL: of a database). */
  const objectsOf = async (n: { id: string; db: string; schema: string }): Promise<Fetched> => {
        const objs = await dbapi.objects(tabId, n.db, n.schema);
        const rels = list(objs.relations).sort((a, b) => a.name.localeCompare(b.name));
        const routines = list(objs.routines).sort((a, b) => a.name.localeCompare(b.name) || a.arguments.localeCompare(b.arguments));
        const types = list(objs.types).sort();
        const nodes: TreeNode[] = [];
        const children: Record<string, string[]> = { [n.id]: [] };
        const group = (g: GroupKind, always: boolean, make: (gid: string) => TreeNode[]) => {
          const gid = groupId(n.id, g);
          const kids = make(gid);
          if (!kids.length && !always) return;
          nodes.push({ id: gid, parent: n.id, kind: 'group', group: g, db: n.db, schema: n.schema, label: groupLabel(g), count: kids.length }, ...kids);
          children[n.id].push(gid);
          children[gid] = kids.map((k) => k.id);
        };
        const relGroup = (g: GroupKind, kinds: RelationKind[], always: boolean) =>
          group(g, always, (gid) =>
            rels
              .filter((r) => kinds.includes(r.kind))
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
        relGroup('tables', ['table', 'partitioned', 'foreign'], true);
        relGroup('views', ['view'], false);
        relGroup('matviews', ['matview'], false);
        relGroup('sequences', ['sequence'], false);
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
        return { nodes, children };
  };

  const fetchChildren = useCallback(
    async (n: TreeNode): Promise<Fetched> => {
      switch (n.kind) {
        case 'server': {
          const dbs: TreeNode = { id: DATABASES_ID, parent: n.id, kind: 'databases', label: t('common.databases') };
          const roles: TreeNode = { id: ROLES_ID, parent: n.id, kind: 'roles', label: my ? t('db.accounts') : ora ? t('db.users_and_roles') : t('db.roles') };
          return { nodes: [dbs, roles], children: { [n.id]: [DATABASES_ID, ROLES_ID] } };
        }
        case 'databases': {
          const dbs = list(await dbapi.databases(tabId)).sort((a, b) => a.name.localeCompare(b.name));
          propsRef.current.onDatabases(dbs);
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
          if (my) return objectsOf({ id: n.id, db: n.db, schema: n.db });
          const id = schemasId(n.db);
          const node: TreeNode = { id, parent: n.id, kind: 'schemas', db: n.db, label: t('db.schemas') };
          return { nodes: [node], children: { [n.id]: [id] }, expand: [id] };
        }
        case 'schemas': {
          const schemas = list(await dbapi.schemas(tabId, n.db)).sort((a, b) => Number(a.system) - Number(b.system) || a.name.localeCompare(b.name));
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
          return objectsOf(n);
        case 'relation': {
          const d = await dbapi.tableDetails(tabId, n.db, n.schema, n.data.name);
          details.current[n.id] = d;
          const pk = new Set(list(d.primaryKey));
          const cons = list(d.constraints);
          const fkCols = new Set(cons.filter((c) => c.kind === 'foreign').flatMap((c) => list(c.columns)));
          const base = { db: n.db, schema: n.schema, table: n.data.name };
          const nodes: TreeNode[] = [];
          const children: Record<string, string[]> = { [n.id]: [] };
          const group = (g: GroupKind, always: boolean, make: (gid: string) => TreeNode[]) => {
            const gid = groupId(n.id, g);
            const kids = make(gid);
            if (!kids.length && !always) return;
            nodes.push({ id: gid, parent: n.id, kind: 'group', group: g, ...base, relKind: n.data.kind, label: groupLabel(g), count: kids.length }, ...kids);
            children[n.id].push(gid);
            children[gid] = kids.map((k) => k.id);
          };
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
          return { nodes, children };
        }
        case 'roles': {
          const roles = list(await dbapi.roles(tabId)).sort((a, b) => Number(a.system) - Number(b.system) || a.name.localeCompare(b.name));
          const nodes: TreeNode[] = roles.map((r) => ({
            id: childId(n.id, `role:${roleKey(r)}`),
            parent: n.id,
            kind: 'role',
            data: r,
            label: roleKey(r),
            hint: [
              r.superuser ? t('db.superuser') : '',
              my || ora ? (r.isRole ? t('db.mysql_role') : r.login ? '' : t('db.locked')) : r.login ? '' : t('db.group'),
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
    },
    [tabId, my, ora],
  );

  const load = useCallback(
    async (id: string) => {
      const n = treeRef.current.nodes[id];
      if (!n || !loadable(n)) return;
      const req = (requests.current[id] || 0) + 1;
      requests.current[id] = req;
      setLoading((l) => ({ ...l, [id]: true }));
      setErrors((e) => {
        if (!e[id]) return e;
        const c = { ...e };
        delete c[id];
        return c;
      });
      let fetched: Fetched;
      try {
        fetched = await fetchChildren(n);
      } catch (e) {
        if (requests.current[id] !== req) return;
        setLoading((l) => ({ ...l, [id]: false }));
        setErrors((x) => ({ ...x, [id]: errorMessage(e) }));
        return;
      }
      if (requests.current[id] !== req) return;
      // Replace the subtree: descendants are dropped, expansion is kept.
      const cur = treeRef.current;
      const nodes = { ...cur.nodes };
      const children = { ...cur.children };
      const drop = (pid: string) => {
        for (const c of children[pid] || []) {
          drop(c);
          delete nodes[c];
        }
        delete children[pid];
      };
      drop(id);
      for (const x of fetched.nodes) nodes[x.id] = x;
      Object.assign(children, fetched.children);
      const next = { nodes, children };
      treeRef.current = next;
      setTree(next);
      setLoading((l) => ({ ...l, [id]: false }));
      let exp = expandedRef.current;
      if (fetched.expand?.length) {
        exp = new Set(exp);
        fetched.expand.forEach((x) => exp.add(x));
        expandedRef.current = exp;
        setExpanded(exp);
      }
      // Reload the expanded descendants (refresh keeps the tree open).
      for (const x of fetched.nodes) {
        if (exp.has(x.id) && loadable(x) && !children[x.id]) load(x.id);
      }
    },
    [fetchChildren],
  );

  const refreshAll = useCallback(() => {
    details.current = {};
    load(ROOT_ID);
  }, [load]);

  /** Refreshes the nearest node whose children come from the server. */
  const refreshNode = useCallback(
    (id: string) => {
      let cur: TreeNode | undefined = treeRef.current.nodes[id];
      while (cur && !loadable(cur)) cur = cur.parent ? treeRef.current.nodes[cur.parent] : undefined;
      if (cur) load(cur.id);
    },
    [load],
  );

  // Assigned once committed (a render may be discarded).
  const handleRef = p.handleRef;
  useLayoutEffect(() => {
    handleRef.current = {
      refreshAll,
      refreshRoles: () => load(ROLES_ID),
      state: () => ({ expanded: [...expandedRef.current], selected, filter, showSystemSchemas, showSystemRoles }),
    };
  });

  // Connection: (re)build the tree.
  useEffect(() => {
    // The answers still expected belong to the former connection: dropped.
    for (const id of Object.keys(requests.current)) requests.current[id] += 1;
    details.current = {};
    const root = serverNode(server);
    const next: Tree = { nodes: { [ROOT_ID]: root }, children: {} };
    treeRef.current = next;
    setTree(next);
    setErrors({});
    setLoading({});
    if (server) load(ROOT_ID);
  }, [server, load]);

  // ------------------------------------------------------------ expansion, selection

  const toggle = (id: string, open?: boolean) => {
    const isOpen = expandedRef.current.has(id);
    const want = open ?? !isOpen;
    if (want === isOpen) return;
    const exp = new Set(expandedRef.current);
    if (want) exp.add(id);
    else exp.delete(id);
    expandedRef.current = exp;
    setExpanded(exp);
    const n = treeRef.current.nodes[id];
    if (want && n && loadable(n) && !treeRef.current.children[id] && !loading[id]) load(id);
  };

  const collapseAll = () => {
    const exp = new Set([ROOT_ID]);
    expandedRef.current = exp;
    setExpanded(exp);
  };

  const select = (id: string | null) => {
    setSelected(id);
    const n = id ? treeRef.current.nodes[id] : undefined;
    propsRef.current.onSelectDb(n && 'db' in n ? n.db : null);
  };

  // ------------------------------------------------------------ visible rows

  const visibleChildren = useCallback(
    (id: string): string[] =>
      (tree.children[id] || []).filter((cid) => {
        const n = tree.nodes[cid];
        if (!n) return false;
        if (n.kind === 'schema' && n.data.system && !showSystemSchemas) return false;
        if (n.kind === 'role' && n.data.system && !showSystemRoles) return false;
        return true;
      }),
    [tree, showSystemSchemas, showSystemRoles],
  );

  const needle = filter.trim().toLowerCase();

  /** Nodes having a matching descendant (when filtering). */
  const matchInside = useMemo(() => {
    const set = new Set<string>();
    if (!needle) return set;
    const visit = (id: string): boolean => {
      let found = false;
      for (const c of visibleChildren(id)) {
        const self = (tree.nodes[c]?.label || '').toLowerCase().includes(needle);
        if (visit(c) || self) found = true;
      }
      if (found) set.add(id);
      return found;
    };
    visit(ROOT_ID);
    return set;
  }, [needle, tree, visibleChildren]);

  const rows = useMemo(() => {
    const out: Row[] = [];
    const matches = (id: string) => (tree.nodes[id]?.label || '').toLowerCase().includes(needle);
    const walk = (id: string, depth: number, showAll: boolean) => {
      out.push({ type: 'node', id, depth });
      const n = tree.nodes[id];
      if (!n || n.leaf) return;
      let open: boolean;
      let kids: string[];
      const all = visibleChildren(id);
      if (!needle || showAll) {
        open = expanded.has(id);
        kids = all;
      } else {
        const self = matches(id);
        open = matchInside.has(id) || (self && expanded.has(id));
        const userOpen = self && expanded.has(id);
        kids = userOpen ? all : all.filter((c) => matches(c) || matchInside.has(c));
        showAll = userOpen;
      }
      if (!open) return;
      if (errors[id]) out.push({ type: 'error', id, depth: depth + 1, message: errors[id] });
      if (tree.children[id] && !kids.length && !errors[id] && !needle) out.push({ type: 'empty', id, depth: depth + 1 });
      for (const c of kids) walk(c, depth + 1, showAll);
    };
    walk(ROOT_ID, 0, false);
    return out;
  }, [tree, expanded, errors, needle, matchInside, visibleChildren]);

  const nodeRows = useMemo(() => rows.filter((r): r is Extract<Row, { type: 'node' }> => r.type === 'node'), [rows]);

  // Keep the selection visible.
  useEffect(() => {
    if (!selected) return;
    const el = listRef.current?.querySelector<HTMLElement>(`[data-row="${CSS.escape(selected)}"]`);
    el?.scrollIntoView({ block: 'nearest' });
  }, [selected]);

  // ------------------------------------------------------------ actions

  /** Database where server-level statements run (not the one being dropped). */
  const serverDb = (exclude?: string) => {
    // MySQL: server-level statements need no database.
    if (my) return server?.defaultDatabase && server.defaultDatabase !== exclude ? server.defaultDatabase : '';
    // Oracle: the only database, the service.
    if (ora) return server?.defaultDatabase || '';
    const def = server?.defaultDatabase || 'postgres';
    if (def !== exclude) return def;
    const other = (treeRef.current.children[DATABASES_ID] || []).map((id) => treeRef.current.nodes[id]).find((n) => n?.kind === 'database' && n.db !== exclude);
    return other && other.kind === 'database' ? other.db : 'postgres';
  };

  const admin = (req: AdminRequest, ...refresh: string[]) => setDialog({ req, refresh });

  const renameFlow = async (title: string, current: string, req: (newName: string) => { db: string; op: Operation }, refresh: string) => {
    const name = await ask.prompt({ title, label: t('common.new_name'), initial: current, confirmLabel: t('db.sql_preview') });
    if (!name || name === current) return;
    const r = req(name);
    admin({ kind: 'preview', db: r.db, op: r.op, title }, refresh);
  };

  const columnsOf = async (n: Extract<TreeNode, { kind: 'relation' }>): Promise<string[]> => {
    const d = details.current[n.id] || (await dbapi.tableDetails(tabId, n.db, n.schema, n.data.name));
    details.current[n.id] = d;
    return list(d.columns).map((c) => c.name);
  };

  const relationNodeOf = (n: TreeNode): Extract<TreeNode, { kind: 'relation' }> | null => {
    let cur: TreeNode | undefined = n;
    while (cur && cur.kind !== 'relation') cur = cur.parent ? treeRef.current.nodes[cur.parent] : undefined;
    return cur && cur.kind === 'relation' ? cur : null;
  };

  const openDdl = (n: TreeNode) => {
    const d = ddlTarget(n, dialect);
    if (d) p.onOpenDdl({ ...d, db: d.db || serverDb() });
  };

  const selectSql = (schema: string, table: string) => `SELECT *\nFROM ${qualified(schema, table)};`;
  const sequenceSql = (schema: string, name: string, qn: string) =>
    ora
      ? `SELECT last_number, increment_by, cache_size\nFROM all_sequences\nWHERE sequence_owner = '${schema.replace(/'/g, "''")}' AND sequence_name = '${name.replace(/'/g, "''")}';`
      : `SELECT last_value, is_called\nFROM ${qn};`;

  /** Double-click / Enter. */
  const defaultAction = (n: TreeNode) => {
    switch (n.kind) {
      case 'relation':
        if (hasData(n.data.kind)) p.onOpenData(n.db, n.schema, n.data.name, n.data.kind);
        else openDdl(n);
        return;
      case 'routine':
      case 'index':
        openDdl(n);
        return;
      case 'role':
        p.onOpenRole(roleKey(n.data));
        return;
      case 'column':
      case 'constraint':
      case 'trigger':
        p.onOpenProperties(n.db, n.schema, n.table);
        return;
      default:
        if (!n.leaf) toggle(n.id);
    }
  };

  const actions: ExplorerActions = {
    dialect,
    my,
    ora,
    quoteIdent,
    qualified,
    objectsNodeId,
    serverDb,
    admin,
    renameFlow,
    refreshNode,
    openDdl,
    relationNodeOf,
    columnsOf,
    selectSql,
    sequenceSql,
    props: p,
  };

  const openMenu = (e: ReactMouseEvent | { clientX: number; clientY: number }, id: string) => {
    if ('preventDefault' in e) {
      e.preventDefault();
      e.stopPropagation();
    }
    select(id);
    const n = treeRef.current.nodes[id];
    if (!n) return;
    const items = menuFor(actions, n).filter((x, i, a) => !(x.separator && (i === 0 || a[i - 1].separator || i === a.length - 1)));
    setMenu({ x: e.clientX, y: e.clientY, items });
  };

  // ------------------------------------------------------------ keyboard

  const onKeyDown = useExplorerKeys({
    rows: nodeRows,
    selected,
    nodes: tree.nodes,
    expanded,
    listRef,
    filterRef,
    select,
    toggle,
    defaultAction,
    openDdl,
    openMenu,
    refreshAll,
    refreshNode,
    rename: (n) => renameRequest(actions, n),
    drop: (n) => dropRequest(actions, n),
    consoleFor: (n) => consoleFor(actions, n),
    copyTextFor: (n) => copyTextFor(actions, n),
    props: p,
  });

  // ------------------------------------------------------------ render

  const countOf = (n: TreeNode): number | undefined => {
    switch (n.kind) {
      case 'group':
        return n.count;
      case 'databases':
      case 'schemas':
      case 'roles':
        return tree.children[n.id] ? visibleChildren(n.id).length : undefined;
      default:
        return undefined;
    }
  };

  const highlight = (label: string): ReactNode => {
    if (!needle) return label;
    const i = label.toLowerCase().indexOf(needle);
    if (i < 0) return label;
    return (
      <>
        {label.slice(0, i)}
        <mark>{label.slice(i, i + needle.length)}</mark>
        {label.slice(i + needle.length)}
      </>
    );
  };

  return (
    <div className="db-explorer">
      <div className="db-explorer-head">
        <div className="db-search">
          <Search size={13} />
          <input
            ref={filterRef}
            value={filter}
            placeholder={t('db.filter_loaded_items')}
            onChange={(e) => setFilter(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Escape') setFilter('');
              if (e.key === 'ArrowDown' || e.key === 'Enter') {
                e.preventDefault();
                listRef.current?.focus();
                if (!selected && nodeRows[0]) select(nodeRows[0].id);
              }
            }}
            spellCheck={false}
          />
          {filter && (
            <button className="icon-btn small" onClick={() => setFilter('')} title={t('db.clear')} aria-label={t('db.clear')}>
              <X size={12} />
            </button>
          )}
        </div>
        <button className="icon-btn small" title={t('db.collapse_all')} onClick={collapseAll}>
          <ChevronsDownUp size={14} />
        </button>
        <button
          className="icon-btn small"
          title={t('db.view_options')}
          onClick={(e) => {
            const r = e.currentTarget.getBoundingClientRect();
            setMenu({
              x: r.left,
              y: r.bottom + 4,
              items: [
                { label: t('db.show_system_schemas'), icon: showSystemSchemas ? <Check size={15} /> : null, onClick: () => setShowSystemSchemas((v) => !v) },
                { label: t('db.show_system_roles'), icon: showSystemRoles ? <Check size={15} /> : null, onClick: () => setShowSystemRoles((v) => !v) },
              ],
            });
          }}
        >
          <Settings2 size={14} />
        </button>
      </div>
      <div className="db-tree" tabIndex={0} ref={listRef} role="tree" onKeyDown={onKeyDown} onContextMenu={(e) => e.preventDefault()}>
        {!server && <div className="db-tree-empty muted">{t('db.not_connected')}</div>}
        {server &&
          rows.map((r) => {
            if (r.type === 'error')
              return (
                <div key={`err:${r.id}`} className="db-row db-row-error" style={{ paddingLeft: 8 + r.depth * 14 }} title={r.message}>
                  <AlertCircle size={13} />
                  <span className="db-row-label">{r.message}</span>
                  <button className="btn small ghost" onClick={() => load(r.id)}>{t('common.retry')}</button>
                </div>
              );
            if (r.type === 'empty')
              return (
                <div key={`empty:${r.id}`} className="db-row db-row-empty" style={{ paddingLeft: 8 + r.depth * 14 + 18 }}>
                  {t('db.no_items')}
                </div>
              );
            const n = tree.nodes[r.id];
            if (!n) return null;
            const open = !n.leaf && (expanded.has(n.id) || (!!needle && matchInside.has(n.id)));
            const count = countOf(n);
            return (
              <div
                key={n.id}
                data-row={n.id}
                role="treeitem"
                aria-level={r.depth + 1}
                aria-selected={selected === n.id}
                aria-expanded={n.leaf ? undefined : open}
                className={`db-row ${selected === n.id ? 'selected' : ''}`}
                style={{ paddingLeft: 4 + r.depth * 14 }}
                title={n.title || undefined}
                onMouseDown={() => select(n.id)}
                onDoubleClick={() => defaultAction(n)}
                onContextMenu={(e) => openMenu(e, n.id)}
              >
                <span
                  className="db-chevron"
                  onMouseDown={(e) => {
                    e.stopPropagation();
                    select(n.id);
                    if (!n.leaf) toggle(n.id);
                  }}
                  onDoubleClick={(e) => e.stopPropagation()}
                >
                  {!n.leaf && (open ? <ChevronDown size={13} /> : <ChevronRight size={13} />)}
                </span>
                <NodeIcon n={n} />
                <span className="db-row-label">{highlight(n.label)}</span>
                {count !== undefined && <span className="db-count">{count}</span>}
                {n.hint && <span className="db-row-hint">{n.hint}</span>}
                {loading[n.id] && <Loader2 size={12} className="spin db-row-spin" />}
              </div>
            );
          })}
      </div>
      {menu && <ContextMenu {...menu} onClose={() => setMenu(null)} />}
      {dialog && (
        <AdminDialog
          tabId={tabId}
          req={dialog.req}
          onClose={() => setDialog(null)}
          onDone={() => {
            dialog.refresh.forEach(refreshNode);
            details.current = {};
          }}
          onOpenConsole={(db, sql) => p.onOpenConsole(db, sql)}
        />
      )}
    </div>
  );
}

// ---------------------------------------------------------------- icons

function NodeIcon({ n }: { n: TreeNode }) {
  const s = 14;
  switch (n.kind) {
    case 'server':
      return <Server size={s} className="db-ico db-ico-server" />;
    case 'databases':
    case 'schemas':
      return <Folder size={s} className="db-ico db-ico-folder" />;
    case 'database':
      return <DatabaseIcon size={s} className={`db-ico db-ico-db ${n.data.allowConn ? '' : 'off'}`} />;
    case 'schema':
      return <Layers size={s} className={`db-ico db-ico-schema ${n.data.system ? 'off' : ''}`} />;
    case 'group':
      return <Folder size={s} className="db-ico db-ico-folder" />;
    case 'relation':
      switch (n.data.kind) {
        case 'view':
          return <Eye size={s} className="db-ico db-ico-view" />;
        case 'matview':
          return <Rows3 size={s} className="db-ico db-ico-matview" />;
        case 'sequence':
          return <ListOrdered size={s} className="db-ico db-ico-seq" />;
        case 'partitioned':
          return <TableProperties size={s} className="db-ico db-ico-table" />;
        case 'foreign':
          return <Table2 size={s} className="db-ico db-ico-table off" />;
        default:
          return <Table2 size={s} className="db-ico db-ico-table" />;
      }
    case 'routine':
      return <SquareFunction size={s} className="db-ico db-ico-func" />;
    case 'type':
      return <Shapes size={s} className="db-ico db-ico-type" />;
    case 'column':
      if (n.pk) return <KeyRound size={s} className="db-ico db-ico-pk" />;
      if (n.fk) return <Link2 size={s} className="db-ico db-ico-fk" />;
      return <Columns3 size={s} className={`db-ico db-ico-col ${n.data.nullable ? 'nullable' : ''}`} />;
    case 'constraint':
      switch (n.data.kind) {
        case 'primary':
          return <KeyRound size={s} className="db-ico db-ico-pk" />;
        case 'foreign':
          return <Link2 size={s} className="db-ico db-ico-fk" />;
        case 'check':
          return <CircleCheck size={s} className="db-ico db-ico-check" />;
        default:
          return <Key size={s} className="db-ico db-ico-uq" />;
      }
    case 'index':
      return <Hash size={s} className="db-ico db-ico-index" />;
    case 'trigger':
      return <Zap size={s} className={`db-ico db-ico-trigger ${n.data.enabled ? '' : 'off'}`} />;
    case 'roles':
      return <Users size={s} className="db-ico db-ico-folder" />;
    case 'role':
      return n.data.login ? <User size={s} className={`db-ico db-ico-role ${n.data.system ? 'off' : ''}`} /> : <Users size={s} className={`db-ico db-ico-group ${n.data.system ? 'off' : ''}`} />;
  }
}
