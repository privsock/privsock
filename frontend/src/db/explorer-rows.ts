// Rows the explorer shows: the expanded part of the loaded tree, the system
// schemas / roles hidden unless asked, narrowed by the filter.
import { ROOT_ID, Tree } from './explorer-model';

export type Row =
  | { type: 'node'; id: string; depth: number }
  | { type: 'error'; id: string; depth: number; message: string }
  | { type: 'empty'; id: string; depth: number };

export interface RowOptions {
  expanded: Set<string>;
  /** Load errors by node. */
  errors: Record<string, string>;
  /** Filter text, trimmed and lower case ('' = none). */
  needle: string;
  showSystemSchemas: boolean;
  showSystemRoles: boolean;
}

/** Loaded children of a node, without the hidden system schemas and roles. */
export function visibleChildren(tree: Tree, id: string, o: Pick<RowOptions, 'showSystemSchemas' | 'showSystemRoles'>): string[] {
  return (tree.children[id] || []).filter((cid) => {
    const n = tree.nodes[cid];
    if (!n) return false;
    if (n.kind === 'schema' && n.data.system && !o.showSystemSchemas) return false;
    if (n.kind === 'role' && n.data.system && !o.showSystemRoles) return false;
    return true;
  });
}

/**
 * Rows of the tree in display order, and the nodes having a matching descendant
 * (shown open while filtering). Filtering keeps the matching nodes and their
 * ancestors; a matching node the user opened shows all its children.
 */
export function visibleRows(tree: Tree, o: RowOptions): { rows: Row[]; matchInside: Set<string> } {
  const { expanded, errors, needle } = o;
  const kidsOf = (id: string) => visibleChildren(tree, id, o);
  const matchInside = new Set<string>();
  if (needle) {
    const visit = (id: string): boolean => {
      let found = false;
      for (const c of kidsOf(id)) {
        const self = (tree.nodes[c]?.label || '').toLowerCase().includes(needle);
        if (visit(c) || self) found = true;
      }
      if (found) matchInside.add(id);
      return found;
    };
    visit(ROOT_ID);
  }

  const rows: Row[] = [];
  const matches = (id: string) => (tree.nodes[id]?.label || '').toLowerCase().includes(needle);
  const walk = (id: string, depth: number, showAll: boolean) => {
    rows.push({ type: 'node', id, depth });
    const n = tree.nodes[id];
    if (!n || n.leaf) return;
    let open: boolean;
    let kids: string[];
    const all = kidsOf(id);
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
    if (errors[id]) rows.push({ type: 'error', id, depth: depth + 1, message: errors[id] });
    if (tree.children[id] && !kids.length && !errors[id] && !needle) rows.push({ type: 'empty', id, depth: depth + 1 });
    for (const c of kids) walk(c, depth + 1, showAll);
  };
  walk(ROOT_ID, 0, false);
  return { rows, matchInside };
}
