import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  activateTab,
  applyDrop,
  Direction,
  equalizeSplit,
  focusedTile,
  focusTile,
  HOME,
  homeTile,
  initialLayout,
  isShown,
  Layout,
  moveTab,
  neighbour,
  renameTab,
  setSplitRatios,
  Side,
  splitTile,
  syncTabs,
  tileOfTab,
  Zone,
} from './layout';

export interface Tiles {
  layout: Layout;
  /** Tab shown in the focused tile (the "current" tab of the window). */
  activeTab: string;
  focusedTile: string;
  /** Shows a tab in its tile and focuses that tile (unknown tab: added to the focused tile). */
  activate: (tabId: string) => void;
  /** Shows the dashboard in its tile without moving the focus (a selection in the sidebar). */
  showHome: () => void;
  focusTile: (tileId: string) => void;
  /** Focuses the neighbour tile in a direction; false when there is none. */
  focusNeighbour: (dir: Direction) => boolean;
  move: (tabId: string, tileId: string, index?: number) => void;
  split: (tabId: string, side: Side, tileId?: string) => void;
  drop: (tabId: string, tileId: string, zone: Zone) => void;
  rename: (from: string, to: string) => void;
  setRatios: (splitId: string, ratios: number[]) => void;
  equalize: (splitId: string) => void;
  /** Back to a single tile (sign-out). */
  reset: () => void;
  /** The tab is the one shown in its tile. */
  isShown: (tabId: string) => boolean;
}

/**
 * Tiled layout of the tab area for the open tabs: kept in memory for the
 * application session. The tabs closed elsewhere leave their tile (empty
 * tiles collapse), new tabs join the focused tile.
 */
export function useTiles(tabIds: string[]): Tiles {
  const [raw, setRaw] = useState(initialLayout);
  const key = tabIds.join('\n');
  const ids = useRef(tabIds);
  ids.current = tabIds;
  // Derived at render, so that a tab added or closed is placed at once.
  const layout = useMemo(() => syncTabs(raw, tabIds), [raw, key]);
  useEffect(() => {
    if (layout !== raw) setRaw((l) => syncTabs(l, ids.current));
  }, [layout, raw]);

  const update = useCallback((fn: (l: Layout) => Layout) => setRaw(fn), []);
  const layoutRef = useRef(layout);
  layoutRef.current = layout;

  const focused = focusedTile(layout);
  return {
    layout,
    activeTab: focused.active || HOME,
    focusedTile: focused.id,
    activate: useCallback((id: string) => update((l) => activateTab(l, id)), [update]),
    showHome: useCallback(() => update((l) => activateTab(l, HOME, false)), [update]),
    focusTile: useCallback((id: string) => update((l) => focusTile(l, id)), [update]),
    focusNeighbour: useCallback(
      (dir: Direction) => {
        const n = neighbour(layoutRef.current, layoutRef.current.focused, dir);
        if (n) update((l) => focusTile(l, n));
        return !!n;
      },
      [update],
    ),
    move: useCallback((id: string, tileId: string, index?: number) => update((l) => moveTab(l, id, tileId, index)), [update]),
    split: useCallback(
      (id: string, side: Side, tileId?: string) =>
        update((l) => {
          const target = tileId ?? tileOfTab(l, id)?.id;
          return target ? splitTile(l, target, side, id) : l;
        }),
      [update],
    ),
    drop: useCallback((id: string, tileId: string, zone: Zone) => update((l) => applyDrop(l, id, tileId, zone)), [update]),
    rename: useCallback((from: string, to: string) => update((l) => renameTab(l, from, to)), [update]),
    setRatios: useCallback((id: string, ratios: number[]) => update((l) => setSplitRatios(l, id, ratios)), [update]),
    equalize: useCallback((id: string) => update((l) => equalizeSplit(l, id)), [update]),
    reset: useCallback(() => update(() => initialLayout()), [update]),
    isShown: (id: string) => isShown(layout, id),
  };
}

export { HOME, homeTile };
