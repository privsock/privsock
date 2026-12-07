import { useEffect, useRef } from 'react';
import { hasOpenLayer } from '../components/layers';
import { isMacPlatform } from '../shortcuts';
import type { Direction } from './tiles/layout';

export interface ShortcutActions {
  /** A dialog or a menu of the window is open: the shortcuts stay quiet. */
  blocked: boolean;
  activeTab: string;
  refresh: () => void;
  focusSearch: () => void;
  newEntry: () => void;
  closeTab: (tabId: string) => void;
  /** ⌘\ / Ctrl+\: the current tab into a new tile on the right; false when it cannot. */
  splitRight?: () => boolean;
  /** ⌘⌥ / Ctrl+Alt + arrow: focuses the neighbour tile; false when there is none. */
  focusTile?: (dir: Direction) => boolean;
}

const ARROWS: Record<string, Direction> = { ArrowLeft: 'left', ArrowRight: 'right', ArrowUp: 'up', ArrowDown: 'down' };

/**
 * Global shortcuts of the main window: F5 (inventory), ⌘F (search), ⌘N (new
 * entry), ⌘⇧W (close the tab), and the tiles: ⌘\ (split right), ⌘⌥ + arrow
 * (focus the neighbour tile; Ctrl / Ctrl+Alt on Windows and Linux).
 * Subscribed once; the latest actions are used.
 */
export function useShortcuts(actions: ShortcutActions) {
  const ref = useRef(actions);
  ref.current = actions;
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const a = ref.current;
      // Not behind a dialog or a menu (Ask dialogs and the tabs' own included).
      if (a.blocked || hasOpenLayer()) return;
      const mod = e.metaKey || e.ctrlKey;
      const inTerminal = (e.target as HTMLElement)?.closest?.('.terminal-host');
      if (e.key === 'F5') {
        // Already handled by a pane, the explorer or a remote session.
        if (e.defaultPrevented) return;
        e.preventDefault();
        a.refresh();
      } else if (mod && e.key.toLowerCase() === 'f' && !inTerminal) {
        e.preventDefault();
        a.focusSearch();
      } else if (mod && e.key.toLowerCase() === 'n' && !inTerminal) {
        e.preventDefault();
        a.newEntry();
      } else if (mod && e.shiftKey && e.key.toLowerCase() === 'w' && a.activeTab !== 'dashboard') {
        e.preventDefault();
        a.closeTab(a.activeTab);
      }
    };
    // Tiles: taken before a remote desktop or a terminal gets the keys, when
    // they do something (Ctrl+\ stays with a terminal or a remote session
    // outside macOS: it is a terminal key there).
    const tiles = (e: KeyboardEvent) => {
      const a = ref.current;
      if (a.blocked || hasOpenLayer()) return;
      const mac = isMacPlatform();
      const mod = mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
      if (!mod) return;
      const dir = ARROWS[e.key];
      let done = false;
      if (dir && e.altKey && !e.shiftKey) done = !!a.focusTile?.(dir);
      else if ((e.key === '\\' || e.code === 'Backslash') && !e.altKey && !e.shiftKey) {
        const inSession = (e.target as HTMLElement)?.closest?.('.terminal-host, .rdp-view');
        if (mac || !inSession) done = !!a.splitRight?.();
      }
      if (!done) return;
      e.preventDefault();
      e.stopPropagation();
    };
    window.addEventListener('keydown', key);
    window.addEventListener('keydown', tiles, true);
    return () => {
      window.removeEventListener('keydown', key);
      window.removeEventListener('keydown', tiles, true);
    };
  }, []);
}
