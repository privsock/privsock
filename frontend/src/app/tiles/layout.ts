// Tiled layout of the main window's tab area: a tree of splits (side by side
// or stacked, with ratios) whose leaves are tiles, each with its own ordered
// tabs and active tab. The layout only references tab IDs: the sessions live
// in App's state. Every function here is pure and returns the same object
// when nothing changes.

/** The dashboard ("home") tab: pinned first in one tile, never moved nor split. */
export const HOME = 'dashboard';

/** Split direction: "row" = children side by side, "column" = stacked. */
export type Dir = 'row' | 'column';
/** Side of a tile where a split puts the new tile. */
export type Side = 'left' | 'right' | 'top' | 'bottom';
/** Drop zone over a tile: its centre (move into it) or one of its halves (split). */
export type Zone = 'center' | Side;
/** Direction of a neighbour tile (keyboard focus, "Move to tile"). */
export type Direction = 'left' | 'right' | 'up' | 'down';

export interface Tile {
  kind: 'tile';
  id: string;
  tabs: string[];
  active: string;
}

export interface Split {
  kind: 'split';
  id: string;
  dir: Dir;
  children: LayoutNode[];
  /** Share of each child, summing to 1. */
  ratios: number[];
}

export type LayoutNode = Tile | Split;

export interface Layout {
  root: LayoutNode;
  /** The focused tile: keyboard shortcuts and new sessions go there. */
  focused: string;
}

/** Rectangle in fractions of the whole tab area (0..1). */
export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

let seq = 0;
const nextId = (prefix: string) => `${prefix}${(++seq).toString(36)}`;

export const initialLayout = (): Layout => ({ root: { kind: 'tile', id: 'home', tabs: [HOME], active: HOME }, focused: 'home' });

const EPS = 1e-6;

// ------------------------------------------------------------------ queries

/** The tiles in reading order (depth first). */
export function leaves(node: LayoutNode): Tile[] {
  return node.kind === 'tile' ? [node] : node.children.flatMap(leaves);
}

export const findTile = (layout: Layout, id: string): Tile | undefined => leaves(layout.root).find((x) => x.id === id);

export const tileOfTab = (layout: Layout, tabId: string): Tile | undefined => leaves(layout.root).find((x) => x.tabs.includes(tabId));

/** The tile holding the dashboard. */
export const homeTile = (layout: Layout): Tile => tileOfTab(layout, HOME) ?? leaves(layout.root)[0];

export const focusedTile = (layout: Layout): Tile => findTile(layout, layout.focused) ?? homeTile(layout);

/** Session tabs in display order (tiles in reading order, then each tile's order). */
export const orderedTabs = (layout: Layout): string[] => leaves(layout.root).flatMap((x) => x.tabs.filter((t) => t !== HOME));

/** Whether the tab is the one shown in its tile. */
export const isShown = (layout: Layout, tabId: string) => tileOfTab(layout, tabId)?.active === tabId;

// ------------------------------------------------------------------ tree editing helpers

/** Replaces the node with that ID (fn returns the new node, or null to remove it). */
function replaceNode(node: LayoutNode, id: string, fn: (n: LayoutNode) => LayoutNode | null): LayoutNode | null {
  if (node.id === id) return fn(node);
  if (node.kind === 'tile') return node;
  let changed = false;
  const children: LayoutNode[] = [];
  const ratios: number[] = [];
  node.children.forEach((c, i) => {
    const n = replaceNode(c, id, fn);
    if (n !== c) changed = true;
    if (n) {
      children.push(n);
      ratios.push(node.ratios[i]);
    }
  });
  return changed ? { ...node, children, ratios } : node;
}

const updateTile = (layout: Layout, id: string, fn: (t: Tile) => Tile): Layout => {
  const root = replaceNode(layout.root, id, (n) => (n.kind === 'tile' ? fn(n) : n));
  return root === layout.root || !root ? layout : { ...layout, root };
};

/** Ratios made valid: as many as the children, positive, summing to 1. */
export function normaliseRatios(ratios: number[], n = ratios.length): number[] {
  if (n <= 0) return [];
  const list = Array.from({ length: n }, (_, i) => ratios[i]);
  const valid = list.filter((r) => Number.isFinite(r) && r > 0);
  // Missing or invalid shares get the average of the valid ones (or an equal share).
  const fill = valid.length ? valid.reduce((a, b) => a + b, 0) / valid.length : 1;
  const fixed = list.map((r) => (Number.isFinite(r) && r > 0 ? r : fill));
  const sum = fixed.reduce((a, b) => a + b, 0);
  return fixed.map((r) => r / sum);
}

/**
 * Normal form of a tree: no empty split, a split of one child is that child,
 * a split nested in a split of the same direction is merged into it, ratios
 * normalised. Tiles keep their identity.
 */
export function collapse(node: LayoutNode): LayoutNode | null {
  if (node.kind === 'tile') return node;
  const children: LayoutNode[] = [];
  const ratios: number[] = [];
  const own = normaliseRatios(node.ratios, node.children.length);
  node.children.forEach((c, i) => {
    const n = collapse(c);
    if (!n) return;
    if (n.kind === 'split' && n.dir === node.dir) {
      n.children.forEach((cc, j) => {
        children.push(cc);
        ratios.push(own[i] * n.ratios[j]);
      });
    } else {
      children.push(n);
      ratios.push(own[i]);
    }
  });
  if (!children.length) return null;
  if (children.length === 1) return children[0];
  const next = normaliseRatios(ratios);
  const same =
    children.length === node.children.length && children.every((c, i) => c === node.children[i]) && next.every((r, i) => Math.abs(r - node.ratios[i]) < EPS);
  return same ? node : { ...node, children, ratios: next };
}

/** Focus on an existing tile (the home tile otherwise). */
function fixFocus(layout: Layout): Layout {
  return findTile(layout, layout.focused) ? layout : { ...layout, focused: homeTile(layout).id };
}

// ------------------------------------------------------------------ tabs

/**
 * Puts a tab in a tile (the focused one by default) at an index (the end by
 * default; never before the dashboard), activated and focused unless
 * activate is false. A tab already in another tile moves.
 */
export function insertTab(layout: Layout, tabId: string, tileId = layout.focused, index?: number, activate = true): Layout {
  if (tabId === HOME) return layout;
  const target = findTile(layout, tileId) ?? focusedTile(layout);
  const from = tileOfTab(layout, tabId);
  if (from) return moveTab(layout, tabId, target.id, index, activate);
  const tabs = [...target.tabs];
  const min = tabs[0] === HOME ? 1 : 0;
  const at = index === undefined ? tabs.length : Math.max(min, Math.min(index, tabs.length));
  tabs.splice(at, 0, tabId);
  const next = updateTile(layout, target.id, (t) => ({ ...t, tabs, active: activate ? tabId : t.active }));
  return activate ? { ...next, focused: target.id } : next;
}

/**
 * Shows a tab in its tile and focuses that tile (focus false: leaves the
 * focus where it is). An unknown tab is added to the focused tile.
 */
export function activateTab(layout: Layout, tabId: string, focus = true): Layout {
  const tile = tileOfTab(layout, tabId);
  if (!tile) return tabId === HOME ? layout : insertTab(layout, tabId);
  let next = tile.active === tabId ? layout : updateTile(layout, tile.id, (t) => ({ ...t, active: tabId }));
  if (focus && next.focused !== tile.id) next = { ...next, focused: tile.id };
  return next;
}

export function focusTile(layout: Layout, tileId: string): Layout {
  return layout.focused === tileId || !findTile(layout, tileId) ? layout : { ...layout, focused: tileId };
}

/** Tab shown when the active one leaves a tile: the dashboard in its tile, the previous tab otherwise. */
function fallbackActive(tabs: string[], removedIndex: number): string {
  if (tabs.includes(HOME)) return HOME;
  return tabs[Math.max(0, removedIndex - 1)] ?? '';
}

/** Removes a tile from the tree (collapsed), the focus going to the tile that takes its room. */
export function removeTile(layout: Layout, tileId: string): Layout {
  const tile = findTile(layout, tileId);
  if (!tile || tile.tabs.includes(HOME) || leaves(layout.root).length === 1) return layout;
  // The tile next to it in reading order gets the focus when it had it.
  const order = leaves(layout.root);
  const i = order.findIndex((x) => x.id === tileId);
  const heir = order[i - 1] ?? order[i + 1];
  const root = collapse(replaceNode(layout.root, tileId, () => null)!) ?? initialLayout().root;
  const next = { ...layout, root, focused: layout.focused === tileId ? heir.id : layout.focused };
  return fixFocus(next);
}

/**
 * Removes a tab from its tile; a tile left empty is removed and its split
 * collapsed. The dashboard cannot be removed.
 */
export function removeTab(layout: Layout, tabId: string): Layout {
  if (tabId === HOME) return layout;
  const tile = tileOfTab(layout, tabId);
  if (!tile) return layout;
  const i = tile.tabs.indexOf(tabId);
  const tabs = tile.tabs.filter((x) => x !== tabId);
  if (!tabs.length) return removeTile(updateTile(layout, tile.id, (t) => ({ ...t, tabs, active: '' })), tile.id);
  const active = tile.active === tabId ? fallbackActive(tabs, i) : tile.active;
  return updateTile(layout, tile.id, (t) => ({ ...t, tabs, active }));
}

/**
 * Moves a tab into a tile at an index (the end by default; the index counts
 * the tab where it is now, as a drop position does), activated there and
 * that tile focused. Moving the last tab out of a tile removes the tile.
 */
export function moveTab(layout: Layout, tabId: string, toTile: string, index?: number, activate = true): Layout {
  if (tabId === HOME) return layout;
  const from = tileOfTab(layout, tabId);
  const to = findTile(layout, toTile);
  if (!from || !to) return from ? layout : insertTab(layout, tabId, toTile, index, activate);
  if (from.id === to.id) {
    const cur = from.tabs.indexOf(tabId);
    const rest = from.tabs.filter((x) => x !== tabId);
    const min = rest[0] === HOME ? 1 : 0;
    let at = index === undefined ? rest.length : index > cur ? index - 1 : index;
    at = Math.max(min, Math.min(at, rest.length));
    rest.splice(at, 0, tabId);
    const same = rest.every((x, k) => x === from.tabs[k]);
    let next = same ? layout : updateTile(layout, from.id, (t) => ({ ...t, tabs: rest }));
    if (activate) next = activateTab(next, tabId);
    return next;
  }
  return insertTab(removeTab(layout, tabId), tabId, to.id, index, activate);
}

const sideDir = (side: Side): Dir => (side === 'left' || side === 'right' ? 'row' : 'column');
const sideFirst = (side: Side) => side === 'left' || side === 'top';

/**
 * Splits a tile: the tab leaves its tile for a new tile on that side of the
 * target (focused). Refused for the dashboard, and when the tab is the only
 * one of the target (nothing would be left there).
 */
export function splitTile(layout: Layout, tileId: string, side: Side, tabId: string, newId = nextId('t')): Layout {
  if (tabId === HOME) return layout;
  const target = findTile(layout, tileId);
  const from = tileOfTab(layout, tabId);
  if (!target || !from) return layout;
  if (from.id === target.id && from.tabs.length === 1) return layout;
  const base = removeTab(layout, tabId);
  const tile: Tile = { kind: 'tile', id: newId, tabs: [tabId], active: tabId };
  const dir = sideDir(side);
  const first = sideFirst(side);
  // Next to the target in its parent split when that one goes the same way.
  const parent = parentOf(base.root, tileId);
  let root: LayoutNode | null;
  if (parent && parent.dir === dir) {
    root = replaceNode(base.root, parent.id, (n) => {
      const p = n as Split;
      const i = p.children.findIndex((c) => c.id === tileId);
      const children = [...p.children];
      const ratios = [...p.ratios];
      const half = ratios[i] / 2;
      ratios[i] = half;
      children.splice(first ? i : i + 1, 0, tile);
      ratios.splice(first ? i : i + 1, 0, half);
      return { ...p, children, ratios };
    });
  } else {
    root = replaceNode(base.root, tileId, (n) => ({
      kind: 'split',
      id: nextId('s'),
      dir,
      children: first ? [tile, n] : [n, tile],
      ratios: [0.5, 0.5],
    }));
  }
  return { root: collapse(root!)!, focused: tile.id };
}

function parentOf(node: LayoutNode, id: string): Split | null {
  if (node.kind === 'tile') return null;
  for (const c of node.children) {
    if (c.id === id) return node;
    const p = parentOf(c, id);
    if (p) return p;
  }
  return null;
}

/** Drop of a tab on a tile: its centre moves the tab there, a half splits the tile. */
export function applyDrop(layout: Layout, tabId: string, tileId: string, zone: Zone): Layout {
  if (zone === 'center') {
    const from = tileOfTab(layout, tabId);
    return from?.id === tileId ? activateTab(layout, tabId) : moveTab(layout, tabId, tileId);
  }
  return splitTile(layout, tileId, zone, tabId);
}

/** A tab whose ID changed (an RDP tab opened before its session existed, a reconnection). */
export function renameTab(layout: Layout, from: string, to: string): Layout {
  if (from === to || from === HOME || to === HOME) return layout;
  const tile = tileOfTab(layout, from);
  if (!tile) return layout;
  const next = tileOfTab(layout, to) ? removeTab(layout, to) : layout;
  return updateTile(next, tile.id, (t) => ({ ...t, tabs: t.tabs.map((x) => (x === from ? to : x)), active: t.active === from ? to : t.active }));
}

/**
 * Brings the layout in line with the open tabs: closed tabs leave their tile
 * (empty tiles collapse), new ones join the focused tile (not activated).
 */
export function syncTabs(layout: Layout, tabIds: readonly string[]): Layout {
  const open = new Set(tabIds);
  let next = layout;
  if (!tileOfTab(next, HOME)) next = { root: initialLayout().root, focused: 'home' };
  for (const id of orderedTabs(next)) if (!open.has(id)) next = removeTab(next, id);
  const placed = new Set(orderedTabs(next));
  for (const id of tabIds) if (!placed.has(id) && id !== HOME) next = insertTab(next, id, next.focused, undefined, false);
  return fixFocus(next);
}

// ------------------------------------------------------------------ geometry

/** Position of each tile, in fractions of the tab area. */
export function leafRects(node: LayoutNode, rect: Rect = { x: 0, y: 0, w: 1, h: 1 }, out: Record<string, Rect> = {}): Record<string, Rect> {
  if (node.kind === 'tile') {
    out[node.id] = rect;
    return out;
  }
  let at = 0;
  node.children.forEach((c, i) => {
    const r = node.ratios[i];
    leafRects(c, node.dir === 'row' ? { x: rect.x + at * rect.w, y: rect.y, w: r * rect.w, h: rect.h } : { x: rect.x, y: rect.y + at * rect.h, w: rect.w, h: r * rect.h }, out);
    at += r;
  });
  return out;
}

/** A splitter: the boundary between children index and index + 1 of a split. */
export interface Handle {
  splitId: string;
  index: number;
  dir: Dir;
  /** Rectangle of the whole split. */
  rect: Rect;
  /** Position of the boundary (x for a row, y for a column), in fractions of the tab area. */
  at: number;
}

export function splitHandles(node: LayoutNode, rect: Rect = { x: 0, y: 0, w: 1, h: 1 }, out: Handle[] = []): Handle[] {
  if (node.kind === 'tile') return out;
  let at = 0;
  node.children.forEach((c, i) => {
    const r = node.ratios[i];
    const sub = node.dir === 'row' ? { x: rect.x + at * rect.w, y: rect.y, w: r * rect.w, h: rect.h } : { x: rect.x, y: rect.y + at * rect.h, w: rect.w, h: r * rect.h };
    splitHandles(c, sub, out);
    at += r;
    if (i < node.children.length - 1) out.push({ splitId: node.id, index: i, dir: node.dir, rect, at: node.dir === 'row' ? rect.x + at * rect.w : rect.y + at * rect.h });
  });
  return out;
}

/**
 * The neighbour tile in a direction: the adjacent tile that shares the most
 * of the edge with it (the first in reading order on a tie).
 */
export function neighbour(layout: Layout, tileId: string, dir: Direction): string | undefined {
  const rects = leafRects(layout.root);
  const from = rects[tileId];
  if (!from) return undefined;
  let best: { id: string; overlap: number } | undefined;
  for (const tile of leaves(layout.root)) {
    if (tile.id === tileId) continue;
    const r = rects[tile.id];
    const adjacent =
      dir === 'right'
        ? Math.abs(r.x - (from.x + from.w)) < EPS
        : dir === 'left'
          ? Math.abs(r.x + r.w - from.x) < EPS
          : dir === 'down'
            ? Math.abs(r.y - (from.y + from.h)) < EPS
            : Math.abs(r.y + r.h - from.y) < EPS;
    if (!adjacent) continue;
    const horizontal = dir === 'left' || dir === 'right';
    const overlap = horizontal ? Math.min(r.y + r.h, from.y + from.h) - Math.max(r.y, from.y) : Math.min(r.x + r.w, from.x + from.w) - Math.max(r.x, from.x);
    if (overlap > EPS && (!best || overlap > best.overlap + EPS)) best = { id: tile.id, overlap };
  }
  return best?.id;
}

/** The neighbours of a tile that exist, by direction. */
export function neighbours(layout: Layout, tileId: string): Partial<Record<Direction, string>> {
  const out: Partial<Record<Direction, string>> = {};
  for (const d of ['left', 'right', 'up', 'down'] as Direction[]) {
    const n = neighbour(layout, tileId, d);
    if (n) out[d] = n;
  }
  return out;
}

// ------------------------------------------------------------------ splitters

/**
 * Moves the boundary between children index and index + 1 by delta (in
 * fractions of the split), each keeping at least min (fraction of the split).
 */
export function resizeRatios(ratios: number[], index: number, delta: number, min = 0): number[] {
  if (index < 0 || index >= ratios.length - 1) return ratios;
  const a = ratios[index];
  const b = ratios[index + 1];
  const pair = a + b;
  const lo = Math.min(min, pair / 2);
  const na = Math.max(lo, Math.min(pair - lo, a + delta));
  if (Math.abs(na - a) < EPS) return ratios;
  const next = [...ratios];
  next[index] = na;
  next[index + 1] = pair - na;
  return next;
}

export function setSplitRatios(layout: Layout, splitId: string, ratios: number[]): Layout {
  const root = replaceNode(layout.root, splitId, (n) => (n.kind === 'split' ? { ...n, ratios: normaliseRatios(ratios, n.children.length) } : n));
  return !root || root === layout.root ? layout : { ...layout, root };
}

/** Double click on a splitter: equal sizes for the children of that split. */
export function equalizeSplit(layout: Layout, splitId: string): Layout {
  const root = replaceNode(layout.root, splitId, (n) => (n.kind === 'split' ? { ...n, ratios: n.children.map(() => 1 / n.children.length) } : n));
  return !root || root === layout.root ? layout : { ...layout, root };
}

/** Finds a split by ID. */
export function findSplit(node: LayoutNode, id: string): Split | undefined {
  if (node.kind === 'tile') return undefined;
  if (node.id === id) return node;
  for (const c of node.children) {
    const s = findSplit(c, id);
    if (s) return s;
  }
  return undefined;
}

// ------------------------------------------------------------------ drag and drop

/**
 * Drop zone under the pointer over a tile's content: the middle half (in both
 * directions) is the centre, otherwise the nearest edge.
 */
export function dropZone(box: { left: number; top: number; width: number; height: number }, x: number, y: number): Zone {
  if (box.width <= 0 || box.height <= 0) return 'center';
  const fx = (x - box.left) / box.width;
  const fy = (y - box.top) / box.height;
  if (fx >= 0.25 && fx <= 0.75 && fy >= 0.25 && fy <= 0.75) return 'center';
  const edges: [Zone, number][] = [
    ['left', fx],
    ['right', 1 - fx],
    ['top', fy],
    ['bottom', 1 - fy],
  ];
  return edges.reduce((a, b) => (b[1] < a[1] ? b : a))[0];
}

/** Preview of a drop zone, in fractions of the tile's content. */
export function zoneRect(zone: Zone): Rect {
  switch (zone) {
    case 'left':
      return { x: 0, y: 0, w: 0.5, h: 1 };
    case 'right':
      return { x: 0.5, y: 0, w: 0.5, h: 1 };
    case 'top':
      return { x: 0, y: 0, w: 1, h: 0.5 };
    case 'bottom':
      return { x: 0, y: 0.5, w: 1, h: 0.5 };
    default:
      return { x: 0, y: 0, w: 1, h: 1 };
  }
}

/** Insertion index in a tab bar: the number of tabs whose middle is left of the pointer. */
export function insertIndex(middles: number[], x: number): number {
  let i = 0;
  while (i < middles.length && middles[i] < x) i++;
  return i;
}

/** Whether dropping a tab on a zone of a tile changes something (its own tile: only a split, with another tab left). */
export function dropAllowed(layout: Layout, tabId: string, tileId: string, zone: Zone): boolean {
  if (tabId === HOME) return false;
  const from = tileOfTab(layout, tabId);
  if (!from || !findTile(layout, tileId)) return false;
  if (from.id !== tileId) return true;
  return zone !== 'center' && from.tabs.length > 1;
}

/**
 * End of a tab drag that no target took: outside the window when the end
 * point is out of it, or when no dragover came for a while (the pointer left
 * the page: engines that report no position at the end of such a drag).
 */
export function draggedOutside(end: { clientX: number; clientY: number }, size: { width: number; height: number }, msSinceLastOver: number): boolean {
  if (end.clientX < 0 || end.clientY < 0 || end.clientX >= size.width || end.clientY >= size.height) return true;
  return msSinceLastOver > 700;
}
