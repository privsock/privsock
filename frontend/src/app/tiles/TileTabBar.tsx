import { DragEvent, KeyboardEvent, useRef, useState } from 'react';
import { ExternalLink, Home, X } from 'lucide-react';
import { SessionIcon, statusLabel } from '../../components/icons';
import { t } from '../../i18n';
import type { SessionTab } from '../../sessions';
import { HOME, insertIndex } from './layout';

/** In-page drag of a session tab (tab bars and tiles). */
export const TAB_DRAG = 'application/x-pam-tab';

export const isTabDrag = (e: DragEvent) => Array.from(e.dataTransfer?.types ?? []).includes(TAB_DRAG);

export interface TileTabBarProps {
  tileId: string;
  /** Session tabs of the tile, in order. */
  tabs: SessionTab[];
  /** The tile holds the dashboard (shown first). */
  home: boolean;
  active: string;
  /** Accessible name of the tab list. */
  label: string;
  onActivate: (tabId: string) => void;
  onClose: (tabId: string) => void;
  /** Drop of a tab on the bar: index among the tile's tabs (dashboard included). */
  onMove: (tabId: string, index: number) => void;
  onMenu: (tabId: string, x: number, y: number) => void;
  onDragStart: (tabId: string) => void;
  onDragEnd: (tabId: string, e: DragEvent) => void;
  /** The tab being dragged (any tile), null when none. */
  dragging: string | null;
}

/**
 * Tab bar of one tile: the dashboard (home tile), then the sessions.
 * Keyboard: arrows / Home / End move between the tabs, Delete closes one,
 * the context-menu key or Shift+F10 opens the tab's menu (split, move,
 * detach, close). Tabs are dragged to reorder, to another tile's bar or
 * content, or out of the window (detach); the middle button closes.
 */
export default function TileTabBar(p: TileTabBarProps) {
  const [dropAt, setDropAt] = useState<number | null>(null);
  const bar = useRef<HTMLDivElement>(null);
  const ids = [...(p.home ? [HOME] : []), ...p.tabs.map((x) => x.tabId)];

  const focusTab = (id: string) => {
    p.onActivate(id);
    requestAnimationFrame(() => bar.current?.querySelector<HTMLElement>(`[data-tab="${CSS.escape(id)}"]`)?.focus());
  };

  const openMenu = (id: string, el: HTMLElement) => {
    const r = el.getBoundingClientRect();
    p.onMenu(id, r.left + 8, r.bottom);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLElement>, id: string) => {
    if (e.target !== e.currentTarget) return;
    const i = ids.indexOf(id);
    switch (e.key) {
      case 'ArrowRight':
        focusTab(ids[(i + 1) % ids.length]);
        break;
      case 'ArrowLeft':
        focusTab(ids[(i - 1 + ids.length) % ids.length]);
        break;
      case 'Home':
        focusTab(ids[0]);
        break;
      case 'End':
        focusTab(ids[ids.length - 1]);
        break;
      case 'Enter':
      case ' ':
        p.onActivate(id);
        break;
      case 'Delete':
        if (id === HOME) return;
        p.onClose(id);
        break;
      case 'ContextMenu':
        if (id === HOME) return;
        openMenu(id, e.currentTarget);
        break;
      case 'F10':
        if (!e.shiftKey || id === HOME) return;
        openMenu(id, e.currentTarget);
        break;
      default:
        return;
    }
    e.preventDefault();
  };

  // Drop position: before the first tab whose middle is right of the pointer.
  const indexAt = (x: number) => {
    const els = Array.from(bar.current?.querySelectorAll<HTMLElement>('[role="tab"]') ?? []);
    const at = insertIndex(
      els.map((el) => {
        const r = el.getBoundingClientRect();
        return r.left + r.width / 2;
      }),
      x,
    );
    return p.home ? Math.max(1, at) : at;
  };

  const onDragOver = (e: DragEvent) => {
    if (!isTabDrag(e)) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    const at = indexAt(e.clientX);
    if (at !== dropAt) setDropAt(at);
  };

  const onDrop = (e: DragEvent) => {
    const moved = e.dataTransfer.getData(TAB_DRAG) || p.dragging;
    e.preventDefault();
    if (moved) p.onMove(moved, dropAt ?? indexAt(e.clientX));
    setDropAt(null);
  };

  // Drop indicator: a line before the tab at the index, or after the last one.
  const dropClass = (i: number) => {
    if (dropAt === null) return '';
    if (dropAt === i) return 'drop-before';
    if (dropAt === ids.length && i === ids.length - 1) return 'drop-after';
    return '';
  };

  return (
    <div
      className="tabbar"
      role="tablist"
      aria-label={p.label}
      ref={bar}
      data-tile-bar={p.tileId}
      onDragOver={onDragOver}
      onDragLeave={(e) => {
        if (!bar.current?.contains(e.relatedTarget as Node | null)) setDropAt(null);
      }}
      onDrop={onDrop}
    >
      {p.home && (
        <button
          role="tab"
          data-tab={HOME}
          aria-selected={p.active === HOME}
          tabIndex={p.active === HOME ? 0 : -1}
          className={`tab ${p.active === HOME ? 'active' : ''} ${dropClass(0)}`}
          onClick={() => p.onActivate(HOME)}
          onKeyDown={(e) => onKeyDown(e, HOME)}
        >
          <Home size={14} /> {t('app.dashboard')}
        </button>
      )}
      {p.tabs.map((tab, k) => {
        const i = k + (p.home ? 1 : 0);
        const on = p.active === tab.tabId;
        return (
          <div
            key={tab.tabId}
            role="tab"
            data-tab={tab.tabId}
            aria-selected={on}
            aria-haspopup="menu"
            tabIndex={on ? 0 : -1}
            title={`${tab.detached ? t('app.tray_detached', { name: tab.title }) : tab.title} — ${statusLabel(tab.status)}`}
            className={`tab ${on ? 'active' : ''} ${dropClass(i)} ${p.dragging === tab.tabId ? 'dragging' : ''}`}
            onClick={() => p.onActivate(tab.tabId)}
            onKeyDown={(e) => onKeyDown(e, tab.tabId)}
            onMouseDown={(e) => e.button === 1 && e.preventDefault()}
            onAuxClick={(e) => e.button === 1 && p.onClose(tab.tabId)}
            onContextMenu={(e) => {
              e.preventDefault();
              p.onMenu(tab.tabId, e.clientX, e.clientY);
            }}
            draggable
            onDragStart={(e) => {
              e.dataTransfer.setData(TAB_DRAG, tab.tabId);
              e.dataTransfer.effectAllowed = 'move';
              setDragImage(e);
              p.onDragStart(tab.tabId);
            }}
            onDragEnd={(e) => {
              setDropAt(null);
              p.onDragEnd(tab.tabId, e);
            }}
          >
            <SessionIcon kind={tab.kind} status={tab.status} protocol={tab.protocol} />
            <span className="tab-title">{tab.title}</span>
            {/* Shown in its own window. */}
            {tab.detached && <ExternalLink size={12} className="tab-detached" aria-label={t('rdp.session_displayed_in_separate')} />}
            <button
              className="tab-close"
              tabIndex={-1}
              aria-label={t('common.close')}
              title={t('common.close')}
              onClick={(e) => {
                e.stopPropagation();
                p.onClose(tab.tabId);
              }}
            >
              <X size={14} />
            </button>
          </div>
        );
      })}
    </div>
  );
}

/** Drag image: a copy of the tab as a floating chip (without its close button). */
function setDragImage(e: DragEvent<HTMLElement>) {
  if (typeof e.dataTransfer.setDragImage !== 'function') return;
  const ghost = e.currentTarget.cloneNode(true) as HTMLElement;
  ghost.querySelector('.tab-close')?.remove();
  ghost.classList.remove('active', 'drop-before', 'drop-after');
  ghost.classList.add('tab-ghost');
  ghost.removeAttribute('role');
  document.body.appendChild(ghost);
  e.dataTransfer.setDragImage(ghost, 16, 14);
  // The image is taken now; the copy can go.
  setTimeout(() => ghost.remove(), 0);
}
