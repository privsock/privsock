import { CSSProperties, DragEvent, KeyboardEvent, MouseEvent as ReactMouseEvent, ReactNode, useEffect, useRef, useState } from 'react';
import { useDragResize } from '../../components/useDragResize';
import { t } from '../../i18n';
import type { SessionTab } from '../../sessions';
import {
  draggedOutside,
  dropAllowed,
  dropZone,
  findSplit,
  Handle,
  HOME,
  leafRects,
  leaves,
  Rect,
  resizeRatios,
  splitHandles,
  Tile,
  tileOfTab,
  Zone,
  zoneRect,
} from './layout';
import TileTabBar, { isTabDrag, TAB_DRAG } from './TileTabBar';
import type { Tiles } from './useTiles';

/** Smallest tile, in pixels (a splitter stops there). */
const MIN_W = 200;
const MIN_H = 120;

export interface TileAreaProps {
  tiles: Tiles;
  /** Every session tab (their order here is the order of their panes: kept stable). */
  tabs: SessionTab[];
  /** Content of a tab (HOME: the dashboard); shown: the active tab of its tile; focused: and that tile is focused. */
  renderPane: (tabId: string, shown: boolean, focused: boolean) => ReactNode;
  onActivate: (tabId: string) => void;
  onClose: (tabId: string) => void;
  onMenu: (tab: SessionTab, x: number, y: number) => void;
  /** A tab dragged out of the window: shown in a window of its own. */
  onDragOut: (tab: SessionTab) => void;
}

const pct = (v: number) => `${+(v * 100).toFixed(4)}%`;

/** Position of a rectangle of the area; a tile after a splitter leaves it 1 px. */
function place(r: Rect, bar = false): CSSProperties {
  const dx = r.x > 0 ? 1 : 0;
  const dy = r.y > 0 ? 1 : 0;
  const top = bar ? ` + var(--bar-h)` : '';
  return {
    left: `calc(${pct(r.x)} + ${dx}px)`,
    top: `calc(${pct(r.y)} + ${dy}px${top})`,
    width: `calc(${pct(r.w)} - ${dx}px)`,
    height: `calc(${pct(r.h)} - ${dy}px${bar ? ' - var(--bar-h)' : ''})`,
  };
}

function handleStyle(h: Handle): CSSProperties {
  const r = h.rect;
  return h.dir === 'row'
    ? { left: pct(h.at), top: `calc(${pct(r.y)} + ${r.y > 0 ? 1 : 0}px)`, height: `calc(${pct(r.h)} - ${r.y > 0 ? 1 : 0}px)` }
    : { top: pct(h.at), left: `calc(${pct(r.x)} + ${r.x > 0 ? 1 : 0}px)`, width: `calc(${pct(r.w)} - ${r.x > 0 ? 1 : 0}px)` };
}

/**
 * The tab area as tiles: each tile has its tab bar, the splitters between
 * them resize (double click: equal sizes). Every session is rendered once,
 * in a pane of a stable container placed over its tile's content, so that
 * moving a tab to another tile only moves its pane (no remount: the remote
 * desktop and the terminals keep their state). While a tab is dragged, each
 * tile shows its drop zones: the centre moves the tab there, a half splits
 * the tile; a tab dropped outside the window is detached.
 */
export default function TileArea({ tiles, tabs, renderPane, onActivate, onClose, onMenu, onDragOut }: TileAreaProps) {
  const { layout } = tiles;
  const root = useRef<HTMLDivElement>(null);
  const [drag, setDrag] = useState<string | null>(null);
  const [zone, setZone] = useState<{ tile: string; zone: Zone } | null>(null);
  const dropped = useRef(false);
  const dragging = useRef<string | null>(null);
  const lastOver = useRef(0);
  const resize = useDragResize();

  const list = leaves(layout.root);
  const rects = leafRects(layout.root);
  const handles = splitHandles(layout.root);
  const byId = new Map(tabs.map((x) => [x.tabId, x]));
  const several = list.length > 1;

  // Last dragover anywhere in the page: none for a while = the pointer left the window.
  useEffect(() => {
    if (!drag) return;
    const over = () => (lastOver.current = Date.now());
    document.addEventListener('dragover', over);
    return () => document.removeEventListener('dragover', over);
  }, [drag]);

  const startDrag = (id: string) => {
    dropped.current = false;
    dragging.current = id;
    lastOver.current = Date.now();
    // After the drag started: changing the page in dragstart can cancel it.
    setTimeout(() => dragging.current === id && setDrag(id), 0);
  };

  const endDrag = (id: string, e: DragEvent) => {
    dragging.current = null;
    setDrag(null);
    setZone(null);
    if (dropped.current) return;
    const tab = byId.get(id);
    if (tab && draggedOutside(e, { width: window.innerWidth, height: window.innerHeight }, Date.now() - lastOver.current)) onDragOut(tab);
  };

  const tileDragOver = (e: DragEvent<HTMLElement>, tile: Tile) => {
    if (!isTabDrag(e) || !drag) return;
    lastOver.current = Date.now();
    const z = dropZone(e.currentTarget.getBoundingClientRect(), e.clientX, e.clientY);
    if (!dropAllowed(layout, drag, tile.id, z)) {
      if (zone) setZone(null);
      return;
    }
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    if (zone?.tile !== tile.id || zone.zone !== z) setZone({ tile: tile.id, zone: z });
  };

  const tileDrop = (e: DragEvent, tile: Tile) => {
    const id = e.dataTransfer.getData(TAB_DRAG) || drag;
    e.preventDefault();
    dropped.current = true;
    if (id && zone?.tile === tile.id) tiles.drop(id, tile.id, zone.zone);
    setZone(null);
    setDrag(null);
  };

  // ------------------------------------------------------------ splitters
  const startResize = (e: ReactMouseEvent, h: Handle) => {
    const split = findSplit(layout.root, h.splitId);
    const box = root.current?.getBoundingClientRect();
    if (!split || !box) return;
    const row = h.dir === 'row';
    const size = row ? h.rect.w * box.width : h.rect.h * box.height;
    if (size <= 0) return;
    const start = row ? e.clientX : e.clientY;
    const ratios = split.ratios;
    const min = (row ? MIN_W : MIN_H) / size;
    resize(
      e,
      (ev) => tiles.setRatios(h.splitId, resizeRatios(ratios, h.index, ((row ? ev.clientX : ev.clientY) - start) / size, min)),
      row ? 'resizing' : 'resizing-row',
    );
  };

  const keyResize = (e: KeyboardEvent, h: Handle) => {
    const split = findSplit(layout.root, h.splitId);
    if (!split) return;
    const back = h.dir === 'row' ? 'ArrowLeft' : 'ArrowUp';
    const fwd = h.dir === 'row' ? 'ArrowRight' : 'ArrowDown';
    if (e.key === 'Enter') tiles.equalize(h.splitId);
    else if (e.key === back || e.key === fwd) tiles.setRatios(h.splitId, resizeRatios(split.ratios, h.index, e.key === fwd ? 0.05 : -0.05, 0.1));
    else return;
    e.preventDefault();
  };

  // ------------------------------------------------------------ render
  const paneIds = [HOME, ...tabs.map((x) => x.tabId)];
  return (
    <div className={`tiles ${several ? 'split' : ''} ${drag ? 'dragging' : ''}`} ref={root}>
      {list.map((tile, n) => {
        const focused = tile.id === layout.focused;
        return (
          <section
            key={tile.id}
            className={`tile ${focused ? 'focused' : ''}`}
            style={place(rects[tile.id])}
            data-tile={tile.id}
            aria-label={several ? t('tiles.tile_n', { n: n + 1 }) : undefined}
            onMouseDownCapture={() => tiles.focusTile(tile.id)}
          >
            <TileTabBar
              tileId={tile.id}
              home={tile.tabs.includes(HOME)}
              tabs={tile.tabs.flatMap((id) => (byId.has(id) ? [byId.get(id)!] : []))}
              active={tile.active}
              label={several ? t('tiles.tabs_of_tile', { n: n + 1 }) : t('tiles.tabs')}
              onActivate={onActivate}
              onClose={onClose}
              onMove={(id, index) => {
                dropped.current = true;
                tiles.move(id, tile.id, index);
              }}
              onMenu={(id, x, y) => {
                const tab = byId.get(id);
                if (tab) onMenu(tab, x, y);
              }}
              onDragStart={startDrag}
              onDragEnd={endDrag}
              dragging={drag}
            />
            <div className="tile-body" data-tile-body={tile.id} />
          </section>
        );
      })}
      {paneIds.map((id) => {
        const tile = tileOfTab(layout, id);
        if (!tile) return null;
        const shown = tile.active === id;
        const focused = shown && tile.id === layout.focused;
        return (
          <div
            key={id}
            className="tile-pane"
            data-pane={id}
            style={{ ...place(rects[tile.id], true), display: shown ? undefined : 'none' }}
            onMouseDownCapture={() => tiles.focusTile(tile.id)}
            onFocusCapture={() => tiles.focusTile(tile.id)}
          >
            {renderPane(id, shown, focused)}
          </div>
        );
      })}
      {handles.map((h) => (
        <div
          key={`${h.splitId}-${h.index}`}
          className={`tile-splitter ${h.dir}`}
          style={handleStyle(h)}
          role="separator"
          aria-orientation={h.dir === 'row' ? 'vertical' : 'horizontal'}
          aria-label={t('tiles.resize_tiles')}
          // Position of the handle in its split, in percent.
          aria-valuenow={Math.round((findSplit(layout.root, h.splitId)?.ratios.slice(0, h.index + 1).reduce((a, b) => a + b, 0) ?? 0) * 100)}
          aria-valuemin={0}
          aria-valuemax={100}
          title={t('tiles.resize_tiles_hint')}
          tabIndex={0}
          onMouseDown={(e) => startResize(e, h)}
          onDoubleClick={() => tiles.equalize(h.splitId)}
          onKeyDown={(e) => keyResize(e, h)}
        />
      ))}
      {drag &&
        list.map((tile) => (
          <div
            key={tile.id}
            className="tile-drop"
            data-drop-tile={tile.id}
            style={place(rects[tile.id], true)}
            onDragOver={(e) => tileDragOver(e, tile)}
            onDragLeave={(e) => {
              if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setZone((z) => (z?.tile === tile.id ? null : z));
            }}
            onDrop={(e) => tileDrop(e, tile)}
          >
            {zone?.tile === tile.id && <div className={`tile-drop-preview ${zone.zone}`} style={place(zoneRect(zone.zone))} />}
          </div>
        ))}
    </div>
  );
}
