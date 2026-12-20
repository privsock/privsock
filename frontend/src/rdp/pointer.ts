// Mouse of an embedded remote desktop: positions on the remote desktop,
// buttons, wheel, and the server's pointer image.
import { MouseEvent as ReactMouseEvent, RefObject, WheelEvent as ReactWheelEvent, useEffect, useRef } from 'react';
import { buttonFlags, PTR_FLAGS_DOWN, PTR_FLAGS_MOVE, WheelAccumulator } from './keymap';

/**
 * CSS cursor for a server pointer image. On a HiDPI session Windows draws it
 * at its display scale: declared as a high density image so it keeps its
 * normal size (hotspot in CSS pixels), plain image as a fallback.
 */
export function cursorStyle(png: string, x: number, y: number, dpr: number): string {
  const url = `url(data:image/png;base64,${png})`;
  const plain = `${url} ${x} ${y}, auto`;
  if (dpr <= 1) return plain;
  const hd = `-webkit-image-set(${url} ${dpr}x) ${Math.round(x / dpr)} ${Math.round(y / dpr)}, auto`;
  return CSS.supports('cursor', hd) ? hd : plain;
}

/**
 * Mouse handlers of the canvas. Positions are kept inside the remote desktop
 * (a button may be released outside the view); buttons pressed on the view
 * are released on the server even when the pointer is released outside it (a
 * drag leaving the view), or when the window loses the focus; trackpads send
 * many small wheel events, added up into notches.
 */
export function usePointer({
  canvas,
  remote,
  scale,
  send,
}: {
  canvas: RefObject<HTMLCanvasElement | null>;
  remote: RefObject<{ w: number; h: number }>;
  scale: RefObject<number>;
  send: (msg: object) => void;
}) {
  const position = (e: { clientX: number; clientY: number }) => {
    const r = canvas.current!.getBoundingClientRect();
    const clamp = (v: number, max: number) => (max > 0 ? Math.max(0, Math.min(max - 1, v)) : v);
    return {
      x: clamp(Math.round((e.clientX - r.left) / scale.current), remote.current.w),
      y: clamp(Math.round((e.clientY - r.top) / scale.current), remote.current.h),
    };
  };
  const positionRef = useRef(position);
  positionRef.current = position;

  const held = useRef(new Set<number>());
  const onMouseButton = (e: ReactMouseEvent, down: boolean) => {
    const flag = buttonFlags[e.button];
    if (flag === undefined) return;
    e.preventDefault();
    if (down) {
      canvas.current?.focus();
      held.current.add(e.button);
    } else held.current.delete(e.button);
    send({ t: 'm', f: flag | (down ? PTR_FLAGS_DOWN : 0), ...position(e) });
  };
  useEffect(() => {
    const up = (e: MouseEvent) => {
      // Released on the view: already sent by its own handler.
      if (!held.current.delete(e.button)) return;
      send({ t: 'm', f: buttonFlags[e.button], ...positionRef.current(e) });
    };
    const blur = () => {
      const r = canvas.current?.getBoundingClientRect();
      const at = { clientX: r?.left ?? 0, clientY: r?.top ?? 0 };
      for (const b of held.current) send({ t: 'm', f: buttonFlags[b], ...positionRef.current(at) });
      held.current.clear();
    };
    window.addEventListener('mouseup', up);
    window.addEventListener('blur', blur);
    return () => {
      window.removeEventListener('mouseup', up);
      window.removeEventListener('blur', blur);
    };
  }, [canvas, send]);

  const wheel = useRef(new WheelAccumulator());

  return {
    // Sent right away: the engine merges moves queued between two iterations of the session loop.
    onMouseMove: (e: ReactMouseEvent) => send({ t: 'm', f: PTR_FLAGS_MOVE, ...position(e) }),
    onMouseDown: (e: ReactMouseEvent) => onMouseButton(e, true),
    onMouseUp: (e: ReactMouseEvent) => onMouseButton(e, false),
    onWheel: (e: ReactWheelEvent) => {
      const horizontal = Math.abs(e.deltaX) > Math.abs(e.deltaY);
      const at = position(e);
      for (const f of wheel.current.push(horizontal ? -e.deltaX : e.deltaY, e.deltaMode, horizontal, e.timeStamp)) send({ t: 'm', f, ...at });
    },
  };
}
