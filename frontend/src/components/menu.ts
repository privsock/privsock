import type { MenuItem } from './ContextMenu';

/** Separator between groups of menu items. */
export const sep: MenuItem = { separator: true, label: '' };

/**
 * Builds a menu from items, dropping the falsy ones (`cond && item`), and
 * the separators left at the start, the end or next to another one: optional
 * groups need no `...(cond ? [x] : [])` nor separator bookkeeping.
 */
export function menu(...items: (MenuItem | false | null | undefined | '' | 0)[]): MenuItem[] {
  const out: MenuItem[] = [];
  for (const x of items) {
    if (!x) continue;
    if (x.separator && (out.length === 0 || out[out.length - 1].separator)) continue;
    out.push(x);
  }
  while (out.length && out[out.length - 1].separator) out.pop();
  return out;
}
