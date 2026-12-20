// Database explorer: lazy-loaded tree of a PostgreSQL server (databases,
// schemas, objects, columns…, roles) or of a MySQL / MariaDB server
// (databases, objects…, accounts: no schema level), with IntelliJ-like
// context menus and administration actions (form → SQL preview → execution).
import { MouseEvent as ReactMouseEvent, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Check, ChevronsDownUp, Search, Settings2, X } from 'lucide-react';
import ContextMenu, { MenuItem } from '../components/ContextMenu';
import { useAsk } from '../components/Ask';
import { t } from '../i18n';
import { Database, RelationKind, roleKey, ServerInfo } from './dbapi';
import { Dialect, dialectOf } from './dialect';
import { AdminDialog, AdminRequest } from './AdminDialogs';
import { makeExplorerActions } from './explorer-actions';
import { consoleFor, copyTextFor, dropRequest, menuFor, renameRequest } from './explorer-menu';
import { hasData, ROLES_ID, TreeNode } from './explorer-model';
import { Row, visibleChildren, visibleRows } from './explorer-rows';
import { EmptyRow, ErrorRow, ExplorerRow } from './ExplorerRow';
import { useExplorerKeys } from './useExplorerKeys';
import { useExplorerTree } from './useExplorerTree';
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

export default function Explorer(p: ExplorerProps) {
  const { tabId, server } = p;
  const dialect: Dialect = dialectOf(server?.dialect);
  const ask = useAsk();
  const init = p.initialState;
  const { tree, treeRef, loading, errors, expanded, expandedRef, details, load, refreshAll, refreshNode, toggle, collapseAll } = useExplorerTree({
    tabId,
    server,
    dialect,
    initialExpanded: init?.expanded,
    onDatabases: (dbs) => p.onDatabases(dbs),
  });
  const [selected, setSelected] = useState<string | null>(init?.selected ?? null);
  const [filter, setFilter] = useState(init?.filter ?? '');
  const [showSystemSchemas, setShowSystemSchemas] = useState(init?.showSystemSchemas ?? false);
  const [showSystemRoles, setShowSystemRoles] = useState(init?.showSystemRoles ?? false);
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null);
  const [dialog, setDialog] = useState<{ req: AdminRequest; refresh: string[] } | null>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const filterRef = useRef<HTMLInputElement>(null);
  const propsRef = useRef(p);
  propsRef.current = p;

  // Assigned once committed (a render may be discarded).
  const handleRef = p.handleRef;
  useLayoutEffect(() => {
    handleRef.current = {
      refreshAll,
      refreshRoles: () => load(ROLES_ID),
      state: () => ({ expanded: [...expandedRef.current], selected, filter, showSystemSchemas, showSystemRoles }),
    };
  });

  // ------------------------------------------------------------ selection

  const select = (id: string | null) => {
    setSelected(id);
    const n = id ? treeRef.current.nodes[id] : undefined;
    propsRef.current.onSelectDb(n && 'db' in n ? n.db : null);
  };

  // ------------------------------------------------------------ visible rows

  const needle = filter.trim().toLowerCase();
  const { rows, matchInside } = useMemo(
    () => visibleRows(tree, { expanded, errors, needle, showSystemSchemas, showSystemRoles }),
    [tree, expanded, errors, needle, showSystemSchemas, showSystemRoles],
  );
  const nodeRows = useMemo(() => rows.filter((r): r is Extract<Row, { type: 'node' }> => r.type === 'node'), [rows]);

  // Keep the selection visible.
  useEffect(() => {
    if (!selected) return;
    const el = listRef.current?.querySelector<HTMLElement>(`[data-row="${CSS.escape(selected)}"]`);
    el?.scrollIntoView({ block: 'nearest' });
  }, [selected]);

  // ------------------------------------------------------------ actions

  const actions = makeExplorerActions({
    tabId,
    dialect,
    server,
    tree: () => treeRef.current,
    details,
    ask,
    admin: (req, ...refresh) => setDialog({ req, refresh }),
    refreshNode,
    props: p,
  });
  const { openDdl } = actions;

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
        return tree.children[n.id] ? visibleChildren(tree, n.id, { showSystemSchemas, showSystemRoles }).length : undefined;
      default:
        return undefined;
    }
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
            if (r.type === 'error') return <ErrorRow key={`err:${r.id}`} depth={r.depth} message={r.message} onRetry={() => load(r.id)} />;
            if (r.type === 'empty') return <EmptyRow key={`empty:${r.id}`} depth={r.depth} />;
            const n = tree.nodes[r.id];
            if (!n) return null;
            return (
              <ExplorerRow
                key={n.id}
                n={n}
                depth={r.depth}
                open={!n.leaf && (expanded.has(n.id) || (!!needle && matchInside.has(n.id)))}
                selected={selected === n.id}
                count={countOf(n)}
                loading={!!loading[n.id]}
                needle={needle}
                onSelect={() => select(n.id)}
                onToggle={() => toggle(n.id)}
                onDefault={() => defaultAction(n)}
                onMenu={(e) => openMenu(e, n.id)}
              />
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
