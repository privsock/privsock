// Pure model of a file pane: its listing, sort and selection (anchor for
// Shift ranges, ⌘/Ctrl toggles, arrows).
import type { FileEntry, Listing } from '../api';
import { locale } from '../i18n';

export interface PaneState {
  listing: Listing | null;
  loading: boolean;
  error: string;
  selected: Set<string>;
  anchor: string | null;
}

export const emptyPane = (): PaneState => ({ listing: null, loading: false, error: '', selected: new Set(), anchor: null });

export type SortKey = 'name' | 'size' | 'modTime';
export interface Sort {
  key: SortKey;
  asc: boolean;
}

/** Entries in display order: folders first, then by the sort key (names as a tie-break). */
export function sortEntries(entries: FileEntry[], sort: Sort): FileEntry[] {
  const list = entries.slice();
  const dir = sort.asc ? 1 : -1;
  list.sort((a, b) => {
    if (a.dir !== b.dir) return a.dir ? -1 : 1;
    if (sort.key === 'size' && a.size !== b.size) return (a.size - b.size) * dir;
    if (sort.key === 'modTime' && a.modTime !== b.modTime) return (a.modTime - b.modTime) * dir;
    return a.name.localeCompare(b.name, locale(), { numeric: true, sensitivity: 'base' }) * dir;
  });
  return list;
}

/**
 * A new listing of the pane: the selection is kept (minus the entries gone)
 * only when asked and for the same folder.
 */
export function withListing(p: PaneState, listing: Listing, keepSelection: boolean): PaneState {
  const names = new Set((listing.entries || []).map((e) => e.path));
  const selected = keepSelection && p.listing?.path === listing.path ? new Set([...p.selected].filter((x) => names.has(x))) : new Set<string>();
  return { listing, loading: false, error: '', selected, anchor: keepSelection ? p.anchor : null };
}

/** Only this entry selected (and the anchor). */
export const selectOne = (s: PaneState, path: string): PaneState => ({ ...s, selected: new Set([path]), anchor: path });

/** A click on an entry: Shift = range from the anchor, ⌘/Ctrl = toggle, else only it. */
export function clickSelection(s: PaneState, entries: FileEntry[], path: string, mods: { shift: boolean; toggle: boolean }): PaneState {
  // The anchor may be gone (deleted, renamed): a plain click then.
  const a = mods.shift && s.anchor ? entries.findIndex((x) => x.path === s.anchor) : -1;
  if (a >= 0) {
    const b = entries.findIndex((x) => x.path === path);
    const [lo, hi] = a < b ? [a, b] : [b, a];
    return { ...s, selected: new Set(entries.slice(lo, hi + 1).map((x) => x.path)) };
  }
  if (mods.toggle) {
    const n = new Set(s.selected);
    if (n.has(path)) n.delete(path);
    else n.add(path);
    return { ...s, selected: n, anchor: path };
  }
  return selectOne(s, path);
}

/** The entry after (delta 1) or before (-1) the first selected one, within the list. */
export function stepFrom(entries: FileEntry[], first: FileEntry | undefined, delta: 1 | -1): FileEntry | undefined {
  const i = first ? entries.findIndex((x) => x.path === first.path) : -1;
  return entries[Math.max(0, Math.min(entries.length - 1, i + delta))];
}

/** Paths an action on an entry applies to: the selection when the entry is in it, else the entry alone. */
export function targetPaths(selected: Set<string>, entry?: FileEntry): string[] {
  if (entry && !selected.has(entry.path)) return [entry.path];
  return [...selected];
}
