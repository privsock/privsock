// Custom views of the sidebar: pure functions on a view (manual order of the
// connections, grouped in sections). Every function returns a new view and
// leaves its argument untouched; an impossible move returns the view as is.
import type { Connection, CustomView, ViewSection } from '../../api';
import { matches } from '../../tree';

let tempSeq = 0;

/** ID of a section created here; the backend replaces it when saving. */
export const tempSectionId = () => `new-${++tempSeq}`;

/** An empty view: one unnamed section (the backend gives the IDs). */
export const emptyView = (name: string): CustomView => ({ id: '', name, sections: [{ id: tempSectionId(), name: '', collapsed: false, items: [] }] });

/** Position of a connection in the view. */
export function findItem(v: CustomView, id: string): { section: number; index: number } | null {
  for (let s = 0; s < v.sections.length; s++) {
    const index = v.sections[s].items.indexOf(id);
    if (index >= 0) return { section: s, index };
  }
  return null;
}

/** Sections of the view whose section at index s is replaced by fn's result. */
const withSection = (v: CustomView, s: number, fn: (sec: ViewSection) => ViewSection): CustomView => ({
  ...v,
  sections: v.sections.map((sec, i) => (i === s ? fn(sec) : sec)),
});

/** The view without the connection. */
export function removeItem(v: CustomView, id: string): CustomView {
  const at = findItem(v, id);
  if (!at) return v;
  return withSection(v, at.section, (sec) => ({ ...sec, items: sec.items.filter((x) => x !== id) }));
}

/**
 * Moves a connection (or adds it, when it is not in the view) to a section,
 * at index (counted without the moved connection; past the end = last). The
 * target section opens so that the connection stays visible.
 */
export function moveItemTo(v: CustomView, id: string, sectionId: string, index: number): CustomView {
  const s = v.sections.findIndex((x) => x.id === sectionId);
  if (s < 0) return v;
  const before = findItem(v, id);
  const rest = removeItem(v, id);
  const items = [...rest.sections[s].items];
  const i = Math.max(0, Math.min(index, items.length));
  if (before && before.section === s && before.index === i && !v.sections[s].collapsed) return v;
  items.splice(i, 0, id);
  return withSection(rest, s, (sec) => ({ ...sec, items, collapsed: false }));
}

/**
 * Drop of a dragged connection: before the connection `before` of the
 * section, or at its end (before undefined or not in the section).
 */
export function dropItem(v: CustomView, id: string, sectionId: string, before?: string): CustomView {
  if (before === id) return v;
  const sec = v.sections.find((x) => x.id === sectionId);
  if (!sec) return v;
  const rest = sec.items.filter((x) => x !== id);
  const i = before ? rest.indexOf(before) : -1;
  return moveItemTo(v, id, sectionId, i < 0 ? rest.length : i);
}

/**
 * Moves a connection one place up (delta -1) or down (+1). Past the first or
 * last place of its section, it goes to the end of the previous section or
 * the start of the next one.
 */
export function moveItem(v: CustomView, id: string, delta: -1 | 1): CustomView {
  const at = findItem(v, id);
  if (!at) return v;
  const sec = v.sections[at.section];
  const i = at.index + delta;
  if (i >= 0 && i < sec.items.length) return moveItemTo(v, id, sec.id, i);
  const next = v.sections[at.section + delta];
  if (!next) return v;
  return moveItemTo(v, id, next.id, delta < 0 ? next.items.length : 0);
}

/** Can the connection move in that direction (menu entries)? */
export function canMoveItem(v: CustomView, id: string, delta: -1 | 1): boolean {
  return moveItem(v, id, delta) !== v;
}

/** Adds a connection at the end of a section (the first one by default); no change when it is already in the view. */
export function addItem(v: CustomView, id: string, sectionId?: string): CustomView {
  if (findItem(v, id)) return v;
  const sec = (sectionId && v.sections.find((x) => x.id === sectionId)) || v.sections[0];
  if (!sec) return { ...v, sections: [{ id: tempSectionId(), name: '', collapsed: false, items: [id] }] };
  return moveItemTo(v, id, sec.id, sec.items.length);
}

/** Moves a section one place up (-1) or down (+1). */
export function moveSection(v: CustomView, sectionId: string, delta: -1 | 1): CustomView {
  const s = v.sections.findIndex((x) => x.id === sectionId);
  const t = s + delta;
  if (s < 0 || t < 0 || t >= v.sections.length) return v;
  const sections = [...v.sections];
  [sections[s], sections[t]] = [sections[t], sections[s]];
  return { ...v, sections };
}

/** Drop of a dragged section before another one (or at the end: before undefined). */
export function dropSection(v: CustomView, sectionId: string, before?: string): CustomView {
  if (before === sectionId) return v;
  const moved = v.sections.find((x) => x.id === sectionId);
  if (!moved) return v;
  const rest = v.sections.filter((x) => x.id !== sectionId);
  const i = before ? rest.findIndex((x) => x.id === before) : -1;
  rest.splice(i < 0 ? rest.length : i, 0, moved);
  if (rest.every((x, k) => x === v.sections[k])) return v;
  return { ...v, sections: rest };
}

/** Adds a section at the end (or after the section `after`). */
export function addSection(v: CustomView, name: string, after?: string): { view: CustomView; id: string } {
  const sec: ViewSection = { id: tempSectionId(), name, collapsed: false, items: [] };
  const sections = [...v.sections];
  const i = after ? sections.findIndex((x) => x.id === after) : -1;
  sections.splice(i < 0 ? sections.length : i + 1, 0, sec);
  return { view: { ...v, sections }, id: sec.id };
}

export function renameSection(v: CustomView, sectionId: string, name: string): CustomView {
  const s = v.sections.findIndex((x) => x.id === sectionId);
  return s < 0 ? v : withSection(v, s, (sec) => ({ ...sec, name }));
}

export function toggleSection(v: CustomView, sectionId: string, collapsed?: boolean): CustomView {
  const s = v.sections.findIndex((x) => x.id === sectionId);
  if (s < 0) return v;
  const next = collapsed ?? !v.sections[s].collapsed;
  return next === v.sections[s].collapsed ? v : withSection(v, s, (sec) => ({ ...sec, collapsed: next }));
}

/**
 * Removes a section; its connections join the previous section (the next
 * one for the first). The last section cannot be removed.
 */
export function removeSection(v: CustomView, sectionId: string): CustomView {
  const s = v.sections.findIndex((x) => x.id === sectionId);
  if (s < 0 || v.sections.length < 2) return v;
  const items = v.sections[s].items;
  const sections = v.sections.filter((_, i) => i !== s);
  const target = s > 0 ? s - 1 : 0;
  sections[target] = { ...sections[target], items: s > 0 ? [...sections[target].items, ...items] : [...items, ...sections[target].items] };
  return { ...v, sections };
}

/** Connections of the view that no longer exist (asset removed, tenant signed out…). */
export function missingItems(v: CustomView, known: ReadonlySet<string>): string[] {
  return v.sections.flatMap((s) => s.items.filter((id) => !known.has(id)));
}

/** The view without its missing connections. */
export function removeMissing(v: CustomView, known: ReadonlySet<string>): CustomView {
  if (missingItems(v, known).length === 0) return v;
  return { ...v, sections: v.sections.map((s) => ({ ...s, items: s.items.filter((id) => known.has(id)) })) };
}

/** Copy of a view under another name, to be created (IDs given by the backend). */
export function duplicateView(v: CustomView, name: string): CustomView {
  return { id: '', name, sections: v.sections.map((s) => ({ ...s, id: tempSectionId(), items: [...s.items] })) };
}

export type ViewRow =
  | { kind: 'section'; id: string; section: ViewSection; open: boolean; count: number }
  | { kind: 'item'; id: string; sectionId: string; conn: Connection | null; depth: number };

/** Row ID of a section header (connection IDs are the item rows' IDs). */
export const sectionRowId = (sectionId: string) => `view-section:${sectionId}`;

/**
 * Does the section show a header? Not the first one when it has no name
 * (the default section of a view), unless it is empty while others exist
 * (it must stay reachable as a drop target).
 */
export function hasHeader(v: CustomView, index: number): boolean {
  const s = v.sections[index];
  if (index > 0 || s.name) return true;
  return s.items.length === 0 && v.sections.length > 1;
}

/**
 * Visible rows of a view, in order: section headers and connections. A
 * search keeps the matching connections (missing ones never match) and the
 * sections that have some, opened.
 */
export function viewRows(v: CustomView, byId: ReadonlyMap<string, Connection>, query: string): ViewRow[] {
  const q = query.trim();
  const rows: ViewRow[] = [];
  v.sections.forEach((s, index) => {
    const items = s.items.filter((id) => {
      if (!q) return true;
      const c = byId.get(id);
      return !!c && matches(c, q);
    });
    if (q && items.length === 0) return;
    const header = hasHeader(v, index);
    const open = !!q || !s.collapsed || !header;
    if (header) rows.push({ kind: 'section', id: sectionRowId(s.id), section: s, open, count: items.length });
    if (open) for (const id of items) rows.push({ kind: 'item', id, sectionId: s.id, conn: byId.get(id) ?? null, depth: header ? 1 : 0 });
  });
  return rows;
}

/** Number of connections of the view. */
export const itemCount = (v: CustomView) => v.sections.reduce((n, s) => n + s.items.length, 0);

/** Short label of a missing connection: its asset or entry ID. */
export function missingLabel(id: string): string {
  const m = /^pam:([^:]*):(.+)$/.exec(id);
  return m ? m[2] : id;
}
