// Keyboard of the database explorer: the tree movements (shared with the
// navigation tree), then the IntelliJ-like actions (F2, F4, F5, Delete, ⌘↵…).
import type { KeyboardEvent as ReactKeyboardEvent, RefObject } from 'react';
import { api } from '../api';
import { treeNavKey } from '../components/treeNav';
import type { ExplorerProps } from './Explorer';
import { hasData, TreeNode } from './explorer-model';

export interface ExplorerKeysContext {
  rows: { id: string; depth: number }[];
  selected: string | null;
  nodes: Record<string, TreeNode>;
  expanded: Set<string>;
  listRef: RefObject<HTMLDivElement | null>;
  filterRef: RefObject<HTMLInputElement | null>;
  select: (id: string | null) => void;
  toggle: (id: string, open?: boolean) => void;
  defaultAction: (n: TreeNode) => void;
  openDdl: (n: TreeNode) => void;
  openMenu: (at: { clientX: number; clientY: number }, id: string) => void;
  refreshAll: () => void;
  refreshNode: (id: string) => void;
  rename: (n: TreeNode) => (() => void) | null;
  drop: (n: TreeNode) => (() => void) | null;
  qualified: (schema: string, name: string) => string;
  serverDb: () => string;
  selectSql: (schema: string, table: string) => string;
  props: Pick<ExplorerProps, 'onOpenConsole' | 'onOpenData'>;
}

/** Returns the keydown handler of the explorer's tree. */
export function useExplorerKeys(c: ExplorerKeysContext) {
  return (e: ReactKeyboardEvent) => {
    if (e.target !== e.currentTarget && !(e.target as HTMLElement).closest?.('.db-row')) return;
    const n = c.selected ? c.nodes[c.selected] : undefined;
    const mod = e.metaKey || e.ctrlKey;
    const moved = treeNavKey(e, c.rows, c.selected, {
      select: (id) => c.select(id),
      expandable: (id) => !!c.nodes[id] && !c.nodes[id].leaf,
      isOpen: (id) => c.expanded.has(id),
      toggle: (id, open) => c.toggle(id, open),
      menu: (id) => {
        const el = c.listRef.current?.querySelector<HTMLElement>(`[data-row="${CSS.escape(id)}"]`);
        const r = el?.getBoundingClientRect();
        if (r) c.openMenu({ clientX: r.left + 40, clientY: r.bottom }, id);
      },
    });
    if (!moved) {
      switch (e.key) {
        case 'Enter':
          if (!n) break;
          if (mod) {
            if (n.kind === 'relation' && hasData(n.data.kind)) c.props.onOpenConsole(n.db, c.selectSql(n.schema, n.data.name));
            else c.props.onOpenConsole('db' in n ? n.db : c.serverDb());
          } else c.defaultAction(n);
          break;
        case 'F4':
          if (!n) break;
          if (n.kind === 'relation' && hasData(n.data.kind)) c.props.onOpenData(n.db, n.schema, n.data.name, n.data.kind);
          else c.openDdl(n);
          break;
        case 'F5':
          if (e.shiftKey || !n) c.refreshAll();
          else c.refreshNode(n.id);
          break;
        case 'F2':
          if (n) c.rename(n)?.();
          break;
        case 'Delete':
        case 'Backspace':
          if (n && (e.key === 'Delete' || mod)) c.drop(n)?.();
          break;
        case 'c':
        case 'C':
          if (!mod || !n) return;
          api.copy(n.kind === 'relation' ? c.qualified(n.schema, n.data.name) : n.kind === 'type' ? c.qualified(n.schema, n.name) : n.label);
          break;
        case 'f':
          if (!mod) return;
          c.filterRef.current?.focus();
          c.filterRef.current?.select();
          break;
        default:
          return;
      }
    }
    e.preventDefault();
    e.stopPropagation();
  };
}
