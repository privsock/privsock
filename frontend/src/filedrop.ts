import { useEffect, useRef } from 'react';
import { Events, Window } from '@wailsio/runtime';

// Files dropped from the system file manager. The web view does not give
// their paths: Wails does, for drops on an element marked
// data-file-drop-target, and the Go side forwards them to the window they were
// dropped on ("files:dropped"). They are dispatched to the zone carrying a
// data-drop="<key>" attribute.

type Handler = (paths: string[], target: HTMLElement) => void;

interface Drop {
  paths: string[];
  target?: string; // data-drop of the zone
  x?: number;
  y?: number;
}

const handlers = new Map<string, Handler>();
let installed = false;

function install() {
  if (installed) return;
  installed = true;
  const own = Window.Name().catch(() => '');
  Events.On('files:dropped', async (ev) => {
    // Sent by the window that received the drop: not for the other windows.
    if (ev.sender && ev.sender !== (await own)) return;
    const [drop] = (ev.data as Drop[]) ?? [];
    const list = (drop?.paths || []).filter(Boolean);
    if (!list.length) return;
    const el = (drop.x !== undefined && drop.y !== undefined ? document.elementFromPoint(drop.x, drop.y) : null) as HTMLElement | null;
    const key = el?.closest<HTMLElement>('[data-drop]')?.dataset.drop || drop.target || '';
    const zone = document.querySelector<HTMLElement>(`[data-drop="${CSS.escape(key)}"]`);
    const handler = handlers.get(key);
    if (handler && zone) handler(list, el && zone.contains(el) ? el : zone);
  });
}

/** Calls handler with the paths of files dropped on the element marked data-drop={key} (and data-file-drop-target). */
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
