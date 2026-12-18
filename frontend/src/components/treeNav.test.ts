import { describe, expect, it, vi } from 'vitest';
import { PAGE, treeNavKey, TreeNavHandlers } from './treeNav';

// root ▸ a ▸ a1, a2 ; b (closed) ; c (leaf)
const rows = [
  { id: 'root', depth: 0 },
  { id: 'a', depth: 1 },
  { id: 'a1', depth: 2 },
  { id: 'a2', depth: 2 },
  { id: 'b', depth: 1 },
  { id: 'c', depth: 1 },
];
const open = new Set(['root', 'a']);

function handlers(extra: Pick<TreeNavHandlers, 'collapsible'> = {}) {
  return {
    select: vi.fn(),
    expandable: (id: string) => ['root', 'a', 'b'].includes(id),
    isOpen: (id: string) => open.has(id),
    toggle: vi.fn(),
    menu: vi.fn(),
    ...extra,
  };
}
const key = (k: string, shiftKey = false) => ({ key: k, shiftKey });

describe('treeNavKey', () => {
  it('moves with the arrows, Home / End and the page keys', () => {
    const h = handlers();
    expect(treeNavKey(key('ArrowDown'), rows, 'a', h)).toBe(true);
    expect(h.select).toHaveBeenLastCalledWith('a1');
    treeNavKey(key('ArrowUp'), rows, 'a', h);
    expect(h.select).toHaveBeenLastCalledWith('root');
    treeNavKey(key('ArrowDown'), rows, null, h);
    expect(h.select).toHaveBeenLastCalledWith('root');
    treeNavKey(key('End'), rows, 'a', h);
    expect(h.select).toHaveBeenLastCalledWith('c');
    treeNavKey(key('Home'), rows, 'c', h);
    expect(h.select).toHaveBeenLastCalledWith('root');
    expect(PAGE).toBeGreaterThan(rows.length);
    treeNavKey(key('PageDown'), rows, 'a', h);
    expect(h.select).toHaveBeenLastCalledWith('c');
    treeNavKey(key('PageUp'), rows, 'b', h);
    expect(h.select).toHaveBeenLastCalledWith('root');
  });

  it('opens with Right, then goes into the children', () => {
    const h = handlers();
    treeNavKey(key('ArrowRight'), rows, 'b', h);
    expect(h.toggle).toHaveBeenCalledWith('b', true);
    treeNavKey(key('ArrowRight'), rows, 'a', h);
    expect(h.select).toHaveBeenLastCalledWith('a1');
    h.select.mockClear();
    treeNavKey(key('ArrowRight'), rows, 'c', h); // leaf: nothing
    expect(h.select).not.toHaveBeenCalled();
  });

  it('closes with Left, then goes to the parent', () => {
    const h = handlers();
    treeNavKey(key('ArrowLeft'), rows, 'a', h);
    expect(h.toggle).toHaveBeenCalledWith('a', false);
    treeNavKey(key('ArrowLeft'), rows, 'a2', h);
    expect(h.select).toHaveBeenLastCalledWith('a');
    treeNavKey(key('ArrowLeft'), rows, 'c', h);
    expect(h.select).toHaveBeenLastCalledWith('root');
    // Rows forced open (filter): Left goes straight to the parent.
    const forced = handlers({ collapsible: () => false });
    treeNavKey(key('ArrowLeft'), rows, 'a', forced);
    expect(forced.toggle).not.toHaveBeenCalled();
    expect(forced.select).toHaveBeenLastCalledWith('root');
  });

  it('opens the context menu with Shift+F10 or the menu key, not F10 alone', () => {
    const h = handlers();
    expect(treeNavKey(key('F10'), rows, 'a', h)).toBe(false);
    expect(treeNavKey(key('F10', true), rows, 'a', h)).toBe(true);
    expect(treeNavKey(key('ContextMenu'), rows, 'b', h)).toBe(true);
    expect(h.menu.mock.calls).toEqual([['a'], ['b']]);
    expect(treeNavKey(key('ContextMenu'), rows, null, h)).toBe(false);
    expect(treeNavKey(key('Enter'), rows, 'a', h)).toBe(false);
  });

  it('starts at the first row with the page keys when nothing is selected', () => {
    const many = Array.from({ length: 40 }, (_, i) => ({ id: `r${i}`, depth: 0 }));
    const h = handlers();
    treeNavKey(key('PageDown'), many, null, h);
    expect(h.select).toHaveBeenLastCalledWith('r0');
    treeNavKey(key('PageUp'), many, null, h);
    expect(h.select).toHaveBeenLastCalledWith('r0');
  });
});
