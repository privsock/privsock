import { MouseEvent as ReactMouseEvent, useCallback, useEffect, useRef } from 'react';

/**
 * Mouse drag of a splitter or a column edge: returns start(event, move), to
 * call from onMouseDown; move gets the pointer events until the button is
 * released. The body gets a class meanwhile (cursor, no text selection); the
 * listeners are removed if the component goes away during a drag.
 */
export function useDragResize() {
  const stop = useRef<(() => void) | null>(null);
  useEffect(() => () => stop.current?.(), []);
  return useCallback((e: ReactMouseEvent, move: (ev: MouseEvent) => void, bodyClass = 'resizing') => {
    e.preventDefault();
    stop.current?.();
    const up = () => {
      window.removeEventListener('mousemove', move);
      window.removeEventListener('mouseup', up);
      document.body.classList.remove(bodyClass);
      stop.current = null;
    };
    document.body.classList.add(bodyClass);
    window.addEventListener('mousemove', move);
    window.addEventListener('mouseup', up);
    stop.current = up;
  }, []);
}
