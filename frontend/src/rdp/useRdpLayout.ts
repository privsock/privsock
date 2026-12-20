import { RefObject, useCallback, useEffect, useRef } from 'react';
import type { ResolutionMode } from './resolution';

/**
 * Size of an embedded remote desktop: its canvas fitted in the container, and
 * the resolution asked of the server — physical pixels (drawn 1:1 on device
 * pixels) or logical points, from the setting and what is known of the
 * server, at any time: the server simply follows the size requested (display
 * control channel). The container's size changes re-fit at once and ask a
 * matching resolution 600 ms later.
 */
export function useRdpLayout({
  canvas,
  container,
  active,
  resolution,
  initialGraphics,
  send,
}: {
  canvas: RefObject<HTMLCanvasElement | null>;
  container: RefObject<HTMLDivElement | null>;
  active: boolean;
  resolution: ResolutionMode;
  initialGraphics?: 'gfx' | 'legacy';
  send: (msg: object) => void;
}) {
  const remote = useRef({ w: 0, h: 0 });
  const scale = useRef(1);
  const resolutionRef = useRef(resolution);
  resolutionRef.current = resolution;
  const graphics = useRef<'gfx' | 'legacy' | undefined>(initialGraphics);
  const wantHiDPI = useCallback(() => resolutionRef.current === 'hidpi' || (resolutionRef.current === 'auto' && graphics.current !== 'legacy'), []);
  const pixelRatio = useCallback(() => (wantHiDPI() ? window.devicePixelRatio || 1 : 1), [wantHiDPI]);

  // Asks the server for the resolution of the container (physical pixels in
  // HiDPI); force: even if the desktop already has that size.
  const requestSizeNow = (force = false) => {
    const box = container.current;
    if (!box || !active) return;
    const dpr = pixelRatio();
    const w = Math.floor(box.clientWidth * dpr) & ~1;
    const h = Math.floor(box.clientHeight * dpr) & ~1;
    if (w < 200 || h < 200) return;
    if (force || w !== remote.current.w || h !== remote.current.h) send({ t: 'resize', w, h, sc: Math.round(dpr * 100) });
  };
  const requestSizeRef = useRef(requestSizeNow);
  requestSizeRef.current = requestSizeNow;
  const requestSize = useCallback((force = false) => requestSizeRef.current(force), []);

  // Fit the remote desktop in the container, one remote pixel per device pixel
  // at most (never upscale: keep it crisp), aligned on the device pixel grid.
  const layout = useCallback(() => {
    const c = canvas.current;
    const box = container.current;
    if (!c || !box || !remote.current.w) return;
    const dpr = pixelRatio();
    const s = Math.min(1 / dpr, box.clientWidth / remote.current.w, box.clientHeight / remote.current.h);
    scale.current = s;
    const w = remote.current.w * s;
    const h = remote.current.h * s;
    const snap = (v: number) => Math.round(v * dpr) / dpr;
    c.style.width = `${snap(w)}px`;
    c.style.height = `${snap(h)}px`;
    c.style.left = `${snap((box.clientWidth - w) / 2)}px`;
    c.style.top = `${snap((box.clientHeight - h) / 2)}px`;
  }, [canvas, container, pixelRatio]);

  /** New size of the remote desktop (from the stream). */
  const applySize = useCallback(
    (w: number, h: number) => {
      remote.current = { w, h };
      canvas.current!.width = w;
      canvas.current!.height = h;
      layout();
    },
    [canvas, layout],
  );

  /**
   * What the server uses (caps message): in automatic mode, a server without
   * graphics pipeline gets logical points. Returns whether it left HiDPI.
   */
  const setGraphics = useCallback(
    (g: 'gfx' | 'legacy') => {
      const before = wantHiDPI();
      graphics.current = g;
      if (before === wantHiDPI()) return false;
      layout();
      requestSizeRef.current();
      return before;
    },
    [wantHiDPI, layout],
  );

  // Resolution setting changed (settings, or a detached window): follow it.
  const firstResolution = useRef(true);
  useEffect(() => {
    if (firstResolution.current) {
      firstResolution.current = false;
      return;
    }
    layout();
    requestSizeRef.current();
  }, [resolution, layout]);

  // Container size: re-fit, and ask the server for a matching resolution.
  useEffect(() => {
    const box = container.current!;
    let timer: number | undefined;
    const ro = new ResizeObserver(() => {
      layout();
      window.clearTimeout(timer);
      timer = window.setTimeout(() => requestSizeRef.current(), 600);
    });
    ro.observe(box);
    return () => {
      ro.disconnect();
      window.clearTimeout(timer);
    };
  }, [active, container, layout]);

  return { remote, scale, graphics, pixelRatio, layout, requestSize, applySize, setGraphics };
}
