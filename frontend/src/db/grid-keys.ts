import type { KeyboardEvent as ReactKeyboardEvent } from 'react';

/** Keeps the shortcuts typed in the console and grids away from the
 *  application (search, new entry, F5…). Shift+Cmd/Ctrl+W (close the tab)
 *  and Escape (dialogs) still go through. */
export function isolateKeys(e: ReactKeyboardEvent) {
  const mod = e.metaKey || e.ctrlKey;
  if (e.key === 'Escape') return;
  if (mod && e.shiftKey && e.key.toLowerCase() === 'w') return;
  if (mod || /^F\d{1,2}$/.test(e.key)) e.stopPropagation();
}
