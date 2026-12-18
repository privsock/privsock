import type { Connection, Settings } from './api';
import { accessLabel } from './components/icons';
import { locale, t } from './i18n';

export type FolderIcon = 'pam' | 'local' | 'folder' | 'star' | 'clock';

export interface FolderNode {
  kind: 'folder';
  id: string;
  name: string;
  icon: FolderIcon;
  children: TreeNode[];
  count: number;
}

export interface ConnNode {
  kind: 'conn';
  id: string;
  conn: Connection;
}

export type TreeNode = FolderNode | ConnNode;

export type View = 'all' | 'favorites' | 'recent';

export const ROOT_PAM = 'folder:pam';
export const ROOT_LOCAL = 'folder:local';

/** Root of a tenant's machines, when several tenants are signed in. */
export const tenantRoot = (tenant: string) => `${ROOT_PAM}@${tenant}`;

export function matches(c: Connection, q: string): boolean {
  if (!q) return true;
  const hay = `${c.name} ${c.address} ${c.targetUser} ${c.domain} ${c.platformId} ${c.networkName} ${c.folder}`.toLowerCase();
  return q
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
    .every((w) => hay.includes(w));
}

function groupKey(c: Connection, groupBy: Settings['groupBy']): string {
  switch (groupBy) {
    case 'domain':
      return c.domain || t('tree.no_domain');
    case 'platform':
      return c.platformType || c.osType || (c.protocol === 'rdp' ? t('tree.platform_windows') : t('tree.platform_linux_unix'));
    case 'access':
      return accessLabel(c);
    case 'network':
      return c.networkName || t('tree.default_network');
    default:
      return '';
  }
}

const byName = (a: TreeNode, b: TreeNode) => {
  if (a.kind !== b.kind) return a.kind === 'folder' ? -1 : 1;
  const an = a.kind === 'folder' ? a.name : a.conn.name;
  const bn = b.kind === 'folder' ? b.name : b.conn.name;
  return an.localeCompare(bn, locale(), { sensitivity: 'base', numeric: true });
};

function finalize(node: FolderNode): FolderNode {
  node.children.sort(byName);
  node.count = 0;
  for (const ch of node.children) {
    if (ch.kind === 'folder') {
      finalize(ch);
      node.count += ch.count;
    } else node.count += 1;
  }
  return node;
}

function folder(id: string, name: string, icon: FolderIcon): FolderNode {
  return { kind: 'folder', id, name, icon, children: [], count: 0 };
}

export function buildTree(conns: Connection[], groupBy: Settings['groupBy'], view: View, query: string): FolderNode[] {
  const list = conns.filter((c) => matches(c, query));

  if (view === 'favorites') {
    const root = folder('folder:favorites', t('common.favourites'), 'star');
    root.children = list.filter((c) => c.favorite).map((c) => ({ kind: 'conn', id: c.id, conn: c }));
    return [finalize(root)];
  }
  if (view === 'recent') {
    // Most recent first: built without finalize() which would sort by name.
    const root = folder('folder:recent', t('common.recent'), 'clock');
    root.children = list
      .filter((c) => c.lastUsed)
      .sort((a, b) => b.lastUsed.localeCompare(a.lastUsed))
      .slice(0, 30)
      .map((c) => ({ kind: 'conn', id: c.id, conn: c }));
    root.count = root.children.length;
    return [root];
  }

  // One root per tenant when the machines come from several (in the order of
  // the list: sign-in order), a single "PAM" root otherwise.
  const pamConns = list.filter((x) => x.source === 'pam');
  const tenants = [...new Set(conns.filter((x) => x.source === 'pam').map((x) => x.tenant))];
  const roots = new Map<string, FolderNode>();
  if (tenants.length > 1) {
    for (const tn of tenants) roots.set(tn, folder(tenantRoot(tn), t('tree.pam_root_tenant', { tenant: tn }), 'pam'));
  } else {
    roots.set(tenants[0] ?? '', folder(ROOT_PAM, t('tree.pam_root'), 'pam'));
  }
  const groups = new Map<string, FolderNode>();
  for (const c of pamConns) {
    const root = roots.get(tenants.length > 1 ? c.tenant : (tenants[0] ?? ''))!;
    const key = groupKey(c, groupBy);
    if (!key) {
      root.children.push({ kind: 'conn', id: c.id, conn: c });
      continue;
    }
    const gid = `${root.id}/${key}`;
    let g = groups.get(gid);
    if (!g) {
      g = folder(gid, key, 'folder');
      groups.set(gid, g);
      root.children.push(g);
    }
    g.children.push({ kind: 'conn', id: c.id, conn: c });
  }

  const local = folder(ROOT_LOCAL, t('tree.local_entries'), 'local');
  const localFolders = new Map<string, FolderNode>();
  for (const c of list.filter((x) => x.source === 'local')) {
    let parent = local;
    const parts = (c.folder || '').split('/').map((p) => p.trim()).filter(Boolean);
    let path = ROOT_LOCAL;
    for (const p of parts) {
      path += '/' + p;
      let f = localFolders.get(path);
      if (!f) {
        f = folder(path, p, 'folder');
        localFolders.set(path, f);
        parent.children.push(f);
      }
      parent = f;
    }
    parent.children.push({ kind: 'conn', id: c.id, conn: c });
  }

  return [...[...roots.values()].map(finalize), finalize(local)];
}

/** Flattens the visible rows (for keyboard navigation). */
/**
 * Rows shown: the expanded folders' children; with forceOpen (a search) every
 * folder is open except those collapsed during it (collapsed).
 */
export function visibleRows(
  nodes: TreeNode[],
  expanded: Set<string>,
  forceOpen: boolean,
  collapsed: Set<string> = new Set(),
  depth = 0,
  out: { node: TreeNode; depth: number }[] = [],
) {
  for (const n of nodes) {
    out.push({ node: n, depth });
    if (n.kind === 'folder' && (forceOpen ? !collapsed.has(n.id) : expanded.has(n.id))) visibleRows(n.children, expanded, forceOpen, collapsed, depth + 1, out);
  }
  return out;
}

export function findFolder(nodes: TreeNode[], id: string): FolderNode | null {
  for (const n of nodes) {
    if (n.kind !== 'folder') continue;
    if (n.id === id) return n;
    const f = findFolder(n.children, id);
    if (f) return f;
  }
  return null;
}

export function folderConnections(f: FolderNode): Connection[] {
  const out: Connection[] = [];
  const walk = (n: TreeNode) => {
    if (n.kind === 'conn') out.push(n.conn);
    else n.children.forEach(walk);
  };
  walk(f);
  return out;
}
