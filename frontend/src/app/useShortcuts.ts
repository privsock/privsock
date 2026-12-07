import { useEffect, useRef } from 'react';
import { hasOpenLayer } from '../components/layers';

export interface ShortcutActions {
  /** A dialog or a menu of the window is open: the shortcuts stay quiet. */
  blocked: boolean;
  activeTab: string;
  refresh: () => void;
  focusSearch: () => void;
  newEntry: () => void;
  closeTab: (tabId: string) => void;
}

/**
 * Global shortcuts of the main window: F5 (inventory), ⌘F (search), ⌘N (new
 * entry), ⌘⇧W (close the tab). Subscribed once; the latest actions are used.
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
    window.addEventListener('keydown', key);
    return () => window.removeEventListener('keydown', key);
  }, []);
}
