import { useEffect, useRef } from 'react';
import { OnFileDrop } from '../wailsjs/runtime/runtime';

// Files dropped from the system file manager. Wails gives their paths (the web
// view does not) with a single global callback; it is dispatched to the
// element under the pointer carrying a data-drop="<key>" attribute.

type Handler = (paths: string[], target: HTMLElement) => void;

const handlers = new Map<string, Handler>();
let installed = false;

function install() {
  if (installed) return;
  installed = true;
  OnFileDrop((x, y, paths) => {
    // Drags inside the page also end here, without paths.
    const list = (paths || []).filter(Boolean);
    if (!list.length) return;
    const el = document.elementFromPoint(x, y) as HTMLElement | null;
    const zone = el?.closest<HTMLElement>('[data-drop]');
    const handler = zone && handlers.get(zone.dataset.drop || '');
    if (handler) handler(list, el!);
  }, false);
}

/** Calls handler with the paths of files dropped on the element marked data-drop={key}. */
export function useFileDrop(key: string, handler: Handler | undefined) {
  const ref = useRef(handler);
  ref.current = handler;
  useEffect(() => {
    if (!handler) return;
    install();
    handlers.set(key, (paths, target) => ref.current?.(paths, target));
    return () => {
      handlers.delete(key);
    };
  }, [key, !!handler]);
}

/** True when a drag carries files from the system (not an in-page drag). */
export const isFileDrag = (e: React.DragEvent) => e.dataTransfer.types.includes('Files');
