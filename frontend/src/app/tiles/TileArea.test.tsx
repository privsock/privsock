import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { useEffect, useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { SessionTab } from '../../sessions';
import { HOME, leaves, Layout } from './layout';
import TileArea from './TileArea';
import { TAB_DRAG } from './TileTabBar';
import { Tiles, useTiles } from './useTiles';

afterEach(cleanup);

// jsdom has no DragEvent: a mouse event (pointer position) carrying a DataTransfer.
if (typeof window.DragEvent !== 'function') {
  (window as unknown as { DragEvent: typeof MouseEvent }).DragEvent = class extends MouseEvent {};
}

const tab = (id: string, extra: Partial<SessionTab> = {}): SessionTab => ({ kind: 'ssh', tabId: id, connectionId: id, title: `Session ${id}`, status: 'connected', tenant: '', ...extra });

let mounts: Record<string, number>;
let renders: Record<string, number>;
beforeEach(() => {
  mounts = {};
  renders = {};
});

/** Stands for a session component: counts its mounts and renders. */
function Probe({ id, shown, focused }: { id: string; shown: boolean; focused: boolean }) {
  renders[id] = (renders[id] ?? 0) + 1;
  useEffect(() => {
    mounts[id] = (mounts[id] ?? 0) + 1;
  }, []);
  return <div data-testid={`probe-${id}`} data-shown={shown} data-focused={focused} />;
}

interface Handle {
  tiles: Tiles;
  setTabs: (fn: (l: SessionTab[]) => SessionTab[]) => void;
}

function setup(initial: SessionTab[] = [tab('a'), tab('b'), tab('c')]) {
  const h = {} as Handle;
  const onMenu = vi.fn();
  const onDragOut = vi.fn();
  function Harness() {
    const [tabs, setTabs] = useState(initial);
    const tiles = useTiles(tabs.map((x) => x.tabId));
    h.tiles = tiles;
    h.setTabs = setTabs;
    return (
      <TileArea
        tiles={tiles}
        tabs={tabs}
        renderPane={(id, shown, focused) => <Probe id={id} shown={shown} focused={focused} />}
        onActivate={tiles.activate}
        onClose={(id) => setTabs((l) => l.filter((x) => x.tabId !== id))}
        onMenu={onMenu}
        onDragOut={onDragOut}
      />
    );
  }
  const view = render(<Harness />);
  return { h, onMenu, onDragOut, view, layout: (): Layout => h.tiles.layout };
}

/** A DataTransfer for jsdom (which has none). */
function transfer() {
  const data: Record<string, string> = {};
  return {
    types: [] as string[],
    effectAllowed: 'all',
    dropEffect: 'none',
    setData(k: string, v: string) {
      data[k] = v;
      if (!this.types.includes(k)) this.types.push(k);
    },
    getData: (k: string) => data[k] ?? '',
    setDragImage: vi.fn(),
  };
}

const pane = (id: string) => document.querySelector<HTMLElement>(`[data-pane="${id}"]`)!;
const tabEl = (id: string) => document.querySelector<HTMLElement>(`[role="tab"][data-tab="${id}"]`)!;

/** Starts dragging a tab: the drop zones appear after the drag started. */
function startDrag(id: string) {
  const dt = transfer();
  vi.useFakeTimers();
  fireEvent.dragStart(tabEl(id), { dataTransfer: dt });
  act(() => vi.runAllTimers());
  vi.useRealTimers();
  return dt;
}

/** Gives a drop zone a size, so that the pointer position picks a zone. */
function sized(el: HTMLElement, box = { left: 0, top: 0, width: 400, height: 300 }) {
  el.getBoundingClientRect = () => ({ ...box, right: box.left + box.width, bottom: box.top + box.height, x: box.left, y: box.top, toJSON: () => ({}) }) as DOMRect;
  return el;
}

describe('TileArea', () => {
  it('starts as one tab bar with the dashboard and the sessions', () => {
    setup();
    const lists = screen.getAllByRole('tablist');
    expect(lists).toHaveLength(1);
    expect(within(lists[0]).getAllByRole('tab').map((x) => x.dataset.tab)).toEqual([HOME, 'a', 'b', 'c']);
    expect(screen.getByTestId(`probe-${HOME}`).dataset.shown).toBe('true');
    expect(screen.getByTestId('probe-a').dataset.shown).toBe('false');
  });

  it('moves a session to another tile without remounting it', () => {
    const { h } = setup();
    const before = pane('b').style.left;
    act(() => h.tiles.split('b', 'right'));
    expect(screen.getAllByRole('tablist')).toHaveLength(2);
    expect(pane('b').style.left).not.toBe(before);
    act(() => h.tiles.move('a', h.tiles.layout.focused));
    act(() => h.tiles.move('b', 'home'));
    expect(mounts).toEqual({ [HOME]: 1, a: 1, b: 1, c: 1 });
  });

  it('never takes a pane out of the page when tabs move (a frame would reload)', async () => {
    const { h } = setup();
    const removed: Node[] = [];
    const watch = new MutationObserver((records) => records.forEach((r) => removed.push(...Array.from(r.removedNodes))));
    watch.observe(document.querySelector('.tiles')!, { childList: true, subtree: true });
    const node = pane('b');
    act(() => h.tiles.split('b', 'right'));
    act(() => h.tiles.move('a', h.tiles.layout.focused));
    act(() => h.tiles.move('b', 'home', 0));
    await Promise.resolve();
    watch.disconnect();
    expect(pane('b')).toBe(node);
    expect(removed.filter((n) => n instanceof HTMLElement && (n.classList.contains('tile-pane') || n.querySelector('.tile-pane')))).toEqual([]);
  });

  it('shows the active tab of each tile, the focused one marked', () => {
    const { h } = setup();
    act(() => h.tiles.split('b', 'right'));
    expect(screen.getByTestId('probe-b').dataset.focused).toBe('true');
    expect(screen.getByTestId(`probe-${HOME}`).dataset.shown).toBe('true');
    expect(screen.getByTestId(`probe-${HOME}`).dataset.focused).toBe('false');
    // A click in a tile's content focuses it.
    fireEvent.mouseDown(pane(HOME));
    expect(screen.getByTestId(`probe-${HOME}`).dataset.focused).toBe('true');
    expect(document.querySelector('.tile.focused')!.getAttribute('data-tile')).toBe('home');
  });

  it('collapses a tile when its last session closes', () => {
    const { h, layout } = setup();
    act(() => h.tiles.split('c', 'bottom'));
    expect(leaves(layout().root)).toHaveLength(2);
    act(() => h.setTabs((l) => l.filter((x) => x.tabId !== 'c')));
    expect(screen.getAllByRole('tablist')).toHaveLength(1);
    expect(layout().root.kind).toBe('tile');
    expect(mounts.a).toBe(1);
  });

  it('splits a tile by dropping a tab on its right half', () => {
    const { layout } = setup();
    const dt = startDrag('b');
    const zone = sized(document.querySelector<HTMLElement>('[data-drop-tile="home"]')!);
    fireEvent.dragOver(zone, { dataTransfer: dt, clientX: 390, clientY: 150 });
    expect(zone.querySelector('.tile-drop-preview.right')).toBeTruthy();
    fireEvent.drop(zone, { dataTransfer: dt, clientX: 390, clientY: 150 });
    fireEvent.dragEnd(tabEl('b'), { dataTransfer: dt, clientX: 390, clientY: 150 });
    const root = layout().root;
    expect(root.kind === 'split' && root.dir).toBe('row');
    expect(leaves(root).map((x) => x.tabs)).toEqual([[HOME, 'a', 'c'], ['b']]);
    expect(document.querySelector('.tile-drop')).toBeNull();
    expect(mounts.b).toBe(1);
  });

  it('moves a tab into another tile by dropping it on its centre', () => {
    const { h, layout } = setup();
    act(() => h.tiles.split('c', 'right'));
    const other = h.tiles.layout.focused;
    const dt = startDrag('a');
    const zone = sized(document.querySelector<HTMLElement>(`[data-drop-tile="${other}"]`)!);
    fireEvent.dragOver(zone, { dataTransfer: dt, clientX: 200, clientY: 150 });
    expect(zone.querySelector('.tile-drop-preview.center')).toBeTruthy();
    fireEvent.drop(zone, { dataTransfer: dt, clientX: 200, clientY: 150 });
    expect(leaves(layout().root).map((x) => x.tabs)).toEqual([[HOME, 'b'], ['c', 'a']]);
  });

  it('offers no drop on the centre of the tab own tile', () => {
    setup();
    const dt = startDrag('a');
    const zone = sized(document.querySelector<HTMLElement>('[data-drop-tile="home"]')!);
    fireEvent.dragOver(zone, { dataTransfer: dt, clientX: 200, clientY: 150 });
    expect(zone.querySelector('.tile-drop-preview')).toBeNull();
  });

  it('reorders by dropping on a tab bar, and moves to another tile bar', () => {
    const { h, layout } = setup();
    let dt = startDrag('a');
    const bar = screen.getAllByRole('tablist')[0];
    fireEvent.dragOver(bar, { dataTransfer: dt, clientX: 5000 });
    fireEvent.drop(bar, { dataTransfer: dt, clientX: 5000 });
    expect(leaves(layout().root)[0].tabs).toEqual([HOME, 'b', 'c', 'a']);
    act(() => h.tiles.split('c', 'right'));
    dt = startDrag('b');
    const right = screen.getAllByRole('tablist')[1];
    fireEvent.dragOver(right, { dataTransfer: dt, clientX: 5000 });
    fireEvent.drop(right, { dataTransfer: dt, clientX: 5000 });
    expect(leaves(layout().root).map((x) => x.tabs)).toEqual([[HOME, 'a'], ['c', 'b']]);
  });

  it('detaches a tab dragged out of the window, not one dropped inside', () => {
    const { onDragOut } = setup();
    let dt = startDrag('b');
    fireEvent.dragEnd(tabEl('b'), { dataTransfer: dt, clientX: 300, clientY: 200 });
    expect(onDragOut).not.toHaveBeenCalled();
    dt = startDrag('b');
    fireEvent.dragEnd(tabEl('b'), { dataTransfer: dt, clientX: -20, clientY: 200 });
    expect(onDragOut).toHaveBeenCalledWith(expect.objectContaining({ tabId: 'b' }));
  });

  it('sets a drag image and the tab data', () => {
    setup();
    const dt = startDrag('a');
    expect(dt.getData(TAB_DRAG)).toBe('a');
    expect(dt.setDragImage).toHaveBeenCalled();
  });

  it('opens the tab menu on a right click and from the keyboard', () => {
    const { onMenu } = setup();
    fireEvent.contextMenu(tabEl('b'), { clientX: 10, clientY: 20 });
    expect(onMenu).toHaveBeenCalledWith(expect.objectContaining({ tabId: 'b' }), 10, 20);
    fireEvent.keyDown(tabEl('c'), { key: 'F10', shiftKey: true });
    expect(onMenu).toHaveBeenLastCalledWith(expect.objectContaining({ tabId: 'c' }), expect.any(Number), expect.any(Number));
    onMenu.mockClear();
    fireEvent.contextMenu(tabEl(HOME));
    expect(onMenu).not.toHaveBeenCalled();
  });

  it('resizes with the splitters: keyboard steps, double click for equal sizes', () => {
    const { h, layout } = setup();
    act(() => h.tiles.split('b', 'right'));
    const sep = screen.getByRole('separator');
    expect(sep.getAttribute('aria-orientation')).toBe('vertical');
    fireEvent.keyDown(sep, { key: 'ArrowRight' });
    const root = () => layout().root as { ratios: number[] };
    expect(root().ratios[0]).toBeCloseTo(0.55);
    fireEvent.doubleClick(sep);
    expect(root().ratios).toEqual([0.5, 0.5]);
  });

  it('keeps the tabs closing, activating and the dashboard in their tile', () => {
    const { h, layout } = setup();
    act(() => h.tiles.split('b', 'right'));
    fireEvent.click(tabEl('a'));
    expect(layout().focused).toBe('home');
    expect(screen.getByTestId('probe-a').dataset.shown).toBe('true');
    fireEvent.click(within(tabEl('a')).getByRole('button'));
    expect(screen.queryByTestId('probe-a')).toBeNull();
    expect(screen.getByTestId(`probe-${HOME}`).dataset.shown).toBe('true');
    expect(screen.getAllByRole('tablist')).toHaveLength(2);
  });

  it('opens new sessions in the focused tile, a renamed tab keeping its place', () => {
    const { h, layout } = setup();
    act(() => h.tiles.split('b', 'right'));
    const right = layout().focused;
    act(() => {
      h.setTabs((l) => [...l, tab('pending-1', { kind: 'rdp', status: 'connecting' })]);
      h.tiles.activate('pending-1');
    });
    expect(leaves(layout().root).find((x) => x.id === right)!.tabs).toEqual(['b', 'pending-1']);
    act(() => {
      h.setTabs((l) => l.map((x) => (x.tabId === 'pending-1' ? tab('rdp-9', { kind: 'rdp' }) : x)));
      h.tiles.rename('pending-1', 'rdp-9');
    });
    const tile = leaves(layout().root).find((x) => x.id === right)!;
    expect(tile.tabs).toEqual(['b', 'rdp-9']);
    expect(tile.active).toBe('rdp-9');
    // Without explicit activation, a new tab joins the focused tile in the background.
    act(() => h.setTabs((l) => [...l, tab('e')]));
    expect(leaves(layout().root).find((x) => x.id === right)!.tabs).toEqual(['b', 'rdp-9', 'e']);
    expect(screen.getByTestId('probe-rdp-9').dataset.shown).toBe('true');
  });

  it('shows the dashboard without moving the focus', () => {
    const { h, layout } = setup();
    act(() => h.tiles.activate('a'));
    act(() => h.tiles.split('b', 'right'));
    const right = layout().focused;
    act(() => h.tiles.showHome());
    expect(layout().focused).toBe(right);
    expect(screen.getByTestId(`probe-${HOME}`).dataset.shown).toBe('true');
  });
});
