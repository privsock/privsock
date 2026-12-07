import { describe, expect, it } from 'vitest';
import {
  activateTab,
  applyDrop,
  collapse,
  dropAllowed,
  draggedOutside,
  dropZone,
  equalizeSplit,
  findSplit,
  focusTile,
  focusedTile,
  HOME,
  initialLayout,
  insertIndex,
  insertTab,
  Layout,
  LayoutNode,
  leafRects,
  leaves,
  moveTab,
  neighbour,
  neighbours,
  normaliseRatios,
  orderedTabs,
  removeTab,
  removeTile,
  renameTab,
  resizeRatios,
  setSplitRatios,
  splitHandles,
  splitTile,
  Split,
  syncTabs,
  Tile,
  tileOfTab,
  zoneRect,
} from './layout';

const tile = (id: string, tabs: string[], active = tabs[0] ?? ''): Tile => ({ kind: 'tile', id, tabs, active });
const split = (id: string, dir: 'row' | 'column', children: LayoutNode[], ratios = children.map(() => 1 / children.length)): Split => ({ kind: 'split', id, dir, children, ratios });

/** Compact shape of a tree: tiles as their tabs, splits as dir(children). */
function shape(node: LayoutNode): string {
  return node.kind === 'tile' ? `[${node.tabs.join(',')}]` : `${node.dir}(${node.children.map(shape).join(' ')})`;
}

/** Home tile with a, b, c. */
const single = (): Layout => syncTabs(initialLayout(), ['a', 'b', 'c']);

/** Home [dashboard, a] left, [b, c] right. */
function twoColumns(): Layout {
  return { root: split('s1', 'row', [tile('home', [HOME, 'a']), tile('t2', ['b', 'c'])]), focused: 'home' };
}

/**
 * home | t2
 *      | --
 *      | t3
 */
function threeTiles(): Layout {
  return { root: split('s1', 'row', [tile('home', [HOME, 'a']), split('s2', 'column', [tile('t2', ['b']), tile('t3', ['c'])])]), focused: 'home' };
}

describe('initial layout and sync', () => {
  it('starts with one tile holding the dashboard', () => {
    const l = initialLayout();
    expect(shape(l.root)).toBe('[dashboard]');
    expect(focusedTile(l).active).toBe(HOME);
  });

  it('adds new tabs to the focused tile without showing them', () => {
    const l = single();
    expect(shape(l.root)).toBe('[dashboard,a,b,c]');
    expect(focusedTile(l).active).toBe(HOME);
    const two = syncTabs({ ...twoColumns(), focused: 't2' }, ['a', 'b', 'c', 'd']);
    expect(shape(two.root)).toBe('row([dashboard,a] [b,c,d])');
  });

  it('removes closed tabs and collapses the tiles left empty', () => {
    const l = syncTabs(twoColumns(), ['a']);
    expect(shape(l.root)).toBe('[dashboard,a]');
    expect(l.focused).toBe('home');
  });

  it('returns the same layout when nothing changes', () => {
    const l = twoColumns();
    expect(syncTabs(l, ['a', 'b', 'c'])).toBe(l);
  });

  it('brings the dashboard back when it is missing', () => {
    const l = syncTabs({ root: tile('x', ['a']), focused: 'x' }, ['a']);
    expect(tileOfTab(l, HOME)).toBeDefined();
    expect(orderedTabs(l)).toEqual(['a']);
  });

  it('lists the tabs in display order', () => {
    expect(orderedTabs(threeTiles())).toEqual(['a', 'b', 'c']);
  });
});

describe('insert, activate, remove', () => {
  it('inserts into the focused tile, activated and focused', () => {
    const l = insertTab(twoColumns(), 'd', 't2');
    expect(shape(l.root)).toBe('row([dashboard,a] [b,c,d])');
    expect(l.focused).toBe('t2');
    expect(tileOfTab(l, 'd')!.active).toBe('d');
  });

  it('never inserts before the dashboard', () => {
    const l = insertTab(single(), 'd', 'home', 0);
    expect(leaves(l.root)[0].tabs).toEqual([HOME, 'd', 'a', 'b', 'c']);
  });

  it('activates a tab and focuses its tile', () => {
    const l = activateTab(twoColumns(), 'c');
    expect(l.focused).toBe('t2');
    expect(tileOfTab(l, 'c')!.active).toBe('c');
  });

  it('activates without moving the focus', () => {
    const l = activateTab({ ...twoColumns(), focused: 't2' }, HOME, false);
    expect(l.focused).toBe('t2');
  });

  it('adds an unknown tab when activating it', () => {
    const l = activateTab({ ...twoColumns(), focused: 't2' }, 'z');
    expect(tileOfTab(l, 'z')!.id).toBe('t2');
    expect(tileOfTab(l, 'z')!.active).toBe('z');
  });

  it('returns the same layout for no-ops', () => {
    const l = twoColumns();
    expect(activateTab(l, HOME)).toBe(l);
    expect(focusTile(l, 'home')).toBe(l);
    expect(focusTile(l, 'nope')).toBe(l);
    expect(removeTab(l, HOME)).toBe(l);
    expect(removeTab(l, 'nope')).toBe(l);
  });

  it('shows the dashboard when the active tab of the home tile closes', () => {
    let l = activateTab(single(), 'b');
    l = removeTab(l, 'b');
    expect(focusedTile(l).active).toBe(HOME);
  });

  it('shows the previous tab when the active tab of another tile closes', () => {
    let l = activateTab(twoColumns(), 'c');
    l = removeTab(l, 'c');
    expect(tileOfTab(l, 'b')!.active).toBe('b');
    l = activateTab(insertTab(l, 'd', 't2'), 'b');
    l = removeTab(l, 'b');
    expect(tileOfTab(l, 'd')!.active).toBe('d');
  });

  it('keeps the active tab when another one closes', () => {
    let l = activateTab(single(), 'c');
    l = removeTab(l, 'a');
    expect(focusedTile(l).active).toBe('c');
  });

  it('removes the last tab of a tile with the tile, the focus going to its neighbour', () => {
    let l = { ...threeTiles(), focused: 't3' };
    l = removeTab(l, 'c');
    expect(shape(l.root)).toBe('row([dashboard,a] [b])');
    expect(l.focused).toBe('t2');
  });

  it('never removes the home tile', () => {
    const l = twoColumns();
    expect(removeTile(l, 'home')).toBe(l);
  });
});

describe('move', () => {
  it('reorders inside a tile (drop index counts the moved tab)', () => {
    const l = single();
    expect(leaves(moveTab(l, 'a', 'home', 4).root)[0].tabs).toEqual([HOME, 'b', 'c', 'a']);
    expect(leaves(moveTab(l, 'c', 'home', 1).root)[0].tabs).toEqual([HOME, 'c', 'a', 'b']);
    expect(leaves(moveTab(l, 'b', 'home', 0).root)[0].tabs).toEqual([HOME, 'b', 'a', 'c']);
  });

  it('keeps the same tree when the order does not change', () => {
    const l = activateTab(single(), 'a');
    expect(moveTab(l, 'a', 'home', 1).root).toBe(l.root);
  });

  it('moves a tab to another tile at a position, activated and focused', () => {
    const l = moveTab(twoColumns(), 'a', 't2', 1);
    expect(shape(l.root)).toBe('row([dashboard] [b,a,c])');
    expect(l.focused).toBe('t2');
    expect(tileOfTab(l, 'a')!.active).toBe('a');
  });

  it('collapses the split when the last tab leaves a tile', () => {
    let l = moveTab(twoColumns(), 'b', 'home');
    l = moveTab(l, 'c', 'home');
    expect(shape(l.root)).toBe('[dashboard,a,b,c]');
    expect(l.focused).toBe('home');
  });

  it('never moves the dashboard', () => {
    const l = twoColumns();
    expect(moveTab(l, HOME, 't2')).toBe(l);
  });

  it('collapses nested splits into their parent', () => {
    // b leaves t2: the column split has one child left and disappears.
    const l = moveTab(threeTiles(), 'b', 'home');
    expect(shape(l.root)).toBe('row([dashboard,a,b] [c])');
    expect((l.root as Split).ratios).toEqual([0.5, 0.5]);
  });
});

describe('split', () => {
  it('splits right with a tab of the tile', () => {
    const l = splitTile(single(), 'home', 'right', 'b', 'n');
    expect(shape(l.root)).toBe('row([dashboard,a,c] [b])');
    expect(l.focused).toBe('n');
    expect((l.root as Split).ratios).toEqual([0.5, 0.5]);
  });

  it('splits down and left', () => {
    expect(shape(splitTile(single(), 'home', 'bottom', 'a', 'n').root)).toBe('column([dashboard,b,c] [a])');
    expect(shape(splitTile(single(), 'home', 'left', 'a', 'n').root)).toBe('row([a] [dashboard,b,c])');
    expect(shape(splitTile(single(), 'home', 'top', 'a', 'n').root)).toBe('column([a] [dashboard,b,c])');
  });

  it('adds a sibling in a split going the same way, sharing the target room', () => {
    const l = splitTile(twoColumns(), 't2', 'right', 'c', 'n');
    expect(shape(l.root)).toBe('row([dashboard,a] [b] [c])');
    expect((l.root as Split).ratios).toEqual([0.5, 0.25, 0.25]);
  });

  it('nests a split going the other way', () => {
    const l = splitTile(twoColumns(), 't2', 'bottom', 'c', 'n');
    expect(shape(l.root)).toBe('row([dashboard,a] column([b] [c]))');
  });

  it('refuses to split a tile with its only tab, or the dashboard', () => {
    const l = threeTiles();
    expect(splitTile(l, 't2', 'right', 'b')).toBe(l);
    expect(splitTile(l, 'home', 'right', HOME)).toBe(l);
    expect(splitTile(l, 'nope', 'right', 'a')).toBe(l);
  });

  it('splits another tile with a tab that empties its own tile', () => {
    // c (alone in t3) goes left of home: t3 disappears.
    const l = splitTile(threeTiles(), 'home', 'left', 'c', 'n');
    expect(shape(l.root)).toBe('row([c] [dashboard,a] [b])');
  });

  it('applies drops: centre moves, halves split, own centre only activates', () => {
    const l = twoColumns();
    expect(shape(applyDrop(l, 'a', 't2', 'center').root)).toBe('row([dashboard] [b,c,a])');
    expect(shape(applyDrop(l, 'a', 't2', 'bottom').root)).toBe('row([dashboard] column([b,c] [a]))');
    const own = applyDrop(l, 'c', 't2', 'center');
    expect(own.root).not.toBe(l.root);
    expect(shape(own.root)).toBe(shape(l.root));
    expect(tileOfTab(own, 'c')!.active).toBe('c');
  });
});

describe('rename', () => {
  it('keeps the place and the active state of a renamed tab', () => {
    let l = activateTab(twoColumns(), 'b');
    l = renameTab(l, 'b', 'b2');
    expect(shape(l.root)).toBe('row([dashboard,a] [b2,c])');
    expect(tileOfTab(l, 'b2')!.active).toBe('b2');
  });

  it('ignores unknown tabs and the dashboard', () => {
    const l = twoColumns();
    expect(renameTab(l, 'zz', 'x')).toBe(l);
    expect(renameTab(l, HOME, 'x')).toBe(l);
  });
});

describe('collapse and ratios', () => {
  it('normalises ratios', () => {
    expect(normaliseRatios([1, 1])).toEqual([0.5, 0.5]);
    expect(normaliseRatios([2, NaN, -1, 2])).toEqual([0.25, 0.25, 0.25, 0.25]);
    expect(normaliseRatios([1], 2)).toEqual([0.5, 0.5]);
    expect(normaliseRatios([], 0)).toEqual([]);
    expect(normaliseRatios([0, 0])).toEqual([0.5, 0.5]);
  });

  it('flattens nested splits of the same direction, multiplying their ratios', () => {
    const n = collapse(split('a', 'row', [tile('x', ['1']), split('b', 'row', [tile('y', ['2']), tile('z', ['3'])], [0.5, 0.5])], [0.5, 0.5]))!;
    expect(shape(n)).toBe('row([1] [2] [3])');
    expect((n as Split).ratios).toEqual([0.5, 0.25, 0.25]);
  });

  it('drops empty splits and unwraps single children', () => {
    expect(collapse(split('a', 'row', []))).toBeNull();
    expect(shape(collapse(split('a', 'row', [split('b', 'column', [tile('x', ['1'])])]))!)).toBe('[1]');
  });

  it('keeps a normal tree as it is', () => {
    const n = threeTiles().root;
    expect(collapse(n)).toBe(n);
  });

  it('moves a boundary within the minimum sizes', () => {
    expect(resizeRatios([0.5, 0.5], 0, 0.1)).toEqual([0.6, 0.4]);
    expect(resizeRatios([0.5, 0.5], 0, 0.6, 0.1)[0]).toBeCloseTo(0.9);
    expect(resizeRatios([0.5, 0.5], 0, -0.6, 0.2)[0]).toBeCloseTo(0.2);
    // Three children: only the two around the boundary change.
    const r = resizeRatios([0.25, 0.5, 0.25], 1, 0.1);
    expect(r[0]).toBe(0.25);
    expect(r[1]).toBeCloseTo(0.6);
    expect(r[2]).toBeCloseTo(0.15);
    const same = [0.5, 0.5];
    expect(resizeRatios(same, 1, 0.1)).toBe(same);
  });

  it('sets and equalises the ratios of a split', () => {
    let l = setSplitRatios(twoColumns(), 's1', [3, 1]);
    expect(findSplit(l.root, 's1')!.ratios).toEqual([0.75, 0.25]);
    l = equalizeSplit(l, 's1');
    expect(findSplit(l.root, 's1')!.ratios).toEqual([0.5, 0.5]);
    const same = twoColumns();
    expect(setSplitRatios(same, 'nope', [1, 2])).toBe(same);
  });
});

describe('geometry and neighbours', () => {
  it('computes the tile rectangles', () => {
    const r = leafRects(threeTiles().root);
    expect(r.home).toEqual({ x: 0, y: 0, w: 0.5, h: 1 });
    expect(r.t2).toEqual({ x: 0.5, y: 0, w: 0.5, h: 0.5 });
    expect(r.t3).toEqual({ x: 0.5, y: 0.5, w: 0.5, h: 0.5 });
  });

  it('places the splitters', () => {
    const h = splitHandles(threeTiles().root);
    expect(h).toHaveLength(2);
    expect(h.find((x) => x.splitId === 's1')).toMatchObject({ dir: 'row', index: 0, at: 0.5 });
    expect(h.find((x) => x.splitId === 's2')).toMatchObject({ dir: 'column', index: 0, at: 0.5, rect: { x: 0.5, y: 0, w: 0.5, h: 1 } });
  });

  it('finds the neighbour in each direction', () => {
    const l = threeTiles();
    expect(neighbour(l, 'home', 'right')).toBe('t2'); // first on a tie
    expect(neighbour(l, 't3', 'left')).toBe('home');
    expect(neighbour(l, 't2', 'down')).toBe('t3');
    expect(neighbour(l, 't3', 'up')).toBe('t2');
    expect(neighbour(l, 'home', 'left')).toBeUndefined();
    expect(neighbour(l, 'nope', 'left')).toBeUndefined();
    expect(neighbours(l, 't2')).toEqual({ left: 'home', down: 't3' });
  });

  it('prefers the neighbour sharing the most of the edge', () => {
    const l: Layout = { root: split('s', 'row', [split('c', 'column', [tile('home', [HOME]), tile('b', ['b'])], [0.7, 0.3]), tile('r', ['r'])]), focused: 'home' };
    expect(neighbour(l, 'r', 'left')).toBe('home');
    const l2 = setSplitRatios(l, 'c', [0.3, 0.7]);
    expect(neighbour(l2, 'r', 'left')).toBe('b');
  });
});

describe('drop zones', () => {
  const box = { left: 100, top: 50, width: 400, height: 200 };
  it('centre in the middle half, nearest edge otherwise', () => {
    expect(dropZone(box, 300, 150)).toBe('center');
    expect(dropZone(box, 110, 150)).toBe('left');
    expect(dropZone(box, 490, 150)).toBe('right');
    expect(dropZone(box, 300, 55)).toBe('top');
    expect(dropZone(box, 300, 245)).toBe('bottom');
    // A corner: the nearest edge (relative to the size).
    expect(dropZone(box, 130, 245)).toBe('bottom');
    expect(dropZone({ left: 0, top: 0, width: 0, height: 0 }, 1, 1)).toBe('center');
  });

  it('previews the half that the new tile takes', () => {
    expect(zoneRect('center')).toEqual({ x: 0, y: 0, w: 1, h: 1 });
    expect(zoneRect('right')).toEqual({ x: 0.5, y: 0, w: 0.5, h: 1 });
    expect(zoneRect('bottom')).toEqual({ x: 0, y: 0.5, w: 1, h: 0.5 });
  });

  it('finds the insertion index in a tab bar', () => {
    expect(insertIndex([10, 50, 90], 0)).toBe(0);
    expect(insertIndex([10, 50, 90], 60)).toBe(2);
    expect(insertIndex([10, 50, 90], 100)).toBe(3);
    expect(insertIndex([], 5)).toBe(0);
  });
});

describe('drop rules and dragging out', () => {
  it('allows the drops that change something', () => {
    const l = twoColumns();
    expect(dropAllowed(l, 'a', 't2', 'center')).toBe(true);
    expect(dropAllowed(l, 'b', 't2', 'center')).toBe(false);
    expect(dropAllowed(l, 'b', 't2', 'left')).toBe(true);
    expect(dropAllowed(l, 'a', 'home', 'right')).toBe(true); // the dashboard stays
    expect(dropAllowed(syncTabs(l, ['a', 'b']), 'b', 't2', 'left')).toBe(false); // its only tab
    expect(dropAllowed(l, HOME, 't2', 'center')).toBe(false);
    expect(dropAllowed(l, 'zz', 't2', 'center')).toBe(false);
    expect(dropAllowed(l, 'a', 'nope', 'center')).toBe(false);
  });

  it('tells a drag that ended outside the window', () => {
    const size = { width: 1000, height: 700 };
    expect(draggedOutside({ clientX: 500, clientY: 300 }, size, 50)).toBe(false);
    expect(draggedOutside({ clientX: -5, clientY: 300 }, size, 50)).toBe(true);
    expect(draggedOutside({ clientX: 500, clientY: 720 }, size, 50)).toBe(true);
    expect(draggedOutside({ clientX: 1000, clientY: 10 }, size, 50)).toBe(true);
    // No dragover for a while: the pointer left the page.
    expect(draggedOutside({ clientX: 0, clientY: 0 }, size, 2000)).toBe(true);
  });
});
