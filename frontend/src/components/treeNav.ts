// Keyboard model of the tree views (navigation tree, database explorer),
// after the WAI-ARIA tree pattern: arrows, Home / End, PageUp / PageDown,
// Left to the parent, Right into the children, Shift+F10 / menu key for the
// context menu.

export interface NavRow {
  id: string;
  depth: number;
}

export interface TreeNavHandlers {
  select: (id: string) => void;
  /** The row has children (can be opened). */
  expandable: (id: string) => boolean;
  isOpen: (id: string) => boolean;
  toggle: (id: string, open: boolean) => void;
  /** Opens the context menu of the row. */
  menu: (id: string) => void;
  /** An open row can be closed (false while a filter forces every row open). */
  collapsible?: (id: string) => boolean;
}

/** Rows moved by PageUp / PageDown. */
export const PAGE = 15;

/**
 * Handles a movement key on the visible rows; returns true when the key was
 * used (the caller then prevents its default action).
 */
export function treeNavKey(e: { key: string; shiftKey: boolean }, rows: NavRow[], selected: string | null, h: TreeNavHandlers): boolean {
  const idx = rows.findIndex((r) => r.id === selected);
  const cur = idx >= 0 ? rows[idx] : null;
  const go = (i: number) => {
    const r = rows[Math.max(0, Math.min(rows.length - 1, i))];
    if (r) h.select(r.id);
  };
  switch (e.key) {
    case 'ArrowDown':
      go(idx < 0 ? 0 : idx + 1);
      return true;
    case 'ArrowUp':
      go(idx < 0 ? 0 : idx - 1);
      return true;
    case 'Home':
      go(0);
      return true;
    case 'End':
      go(rows.length - 1);
      return true;
    case 'PageDown':
      go(idx < 0 ? 0 : idx + PAGE);
      return true;
    case 'PageUp':
      go(idx < 0 ? 0 : idx - PAGE);
      return true;
    case 'ArrowRight':
      if (!cur || !h.expandable(cur.id)) return true;
      if (!h.isOpen(cur.id)) h.toggle(cur.id, true);
      else if (rows[idx + 1] && rows[idx + 1].depth > cur.depth) go(idx + 1);
      return true;
    case 'ArrowLeft': {
      if (!cur) return true;
      if (h.expandable(cur.id) && h.isOpen(cur.id) && (h.collapsible?.(cur.id) ?? true)) {
        h.toggle(cur.id, false);
        return true;
      }
      for (let i = idx - 1; i >= 0; i--) {
        if (rows[i].depth < cur.depth) {
          h.select(rows[i].id);
          break;
        }
      }
      return true;
    }
    case 'ContextMenu':
    case 'F10':
      if (!cur || (e.key === 'F10' && !e.shiftKey)) return false;
      h.menu(cur.id);
      return true;
    default:
      return false;
  }
}
