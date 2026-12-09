// Windowing of long lists (the navigation tree, a folder's connections: up to
// tens of thousands of accounts): only the rows in view, plus a margin, are
// rendered, between two spacers keeping the list's full height. Row heights
// are known in advance (fixed per kind of row), given as prefix offsets.
import { RefObject, useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';

/** offsets[i] = top of row i, offsets[n] = height of the whole list. */
export function rowOffsets(n: number, height: (i: number) => number): number[] {
  const out = new Array<number>(n + 1);
  out[0] = 0;
  for (let i = 0; i < n; i++) out[i + 1] = out[i] + height(i);
  return out;
}

/** Index of the row at y (the last row whose top is at or above y), within [0, n - 1]. */
export function rowAt(offsets: number[], y: number): number {
  const n = offsets.length - 1;
  if (n <= 0) return 0;
  let lo = 0;
  let hi = n - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (offsets[mid] <= y) lo = mid;
    else hi = mid - 1;
  }
  return lo;
}

/** Rows to render for a view [top, top + height) of the list. */
export function visibleRange(offsets: number[], top: number, height: number, overscan: number): { from: number; to: number } {
  const n = offsets.length - 1;
  if (n <= 0) return { from: 0, to: 0 };
  return { from: Math.max(0, rowAt(offsets, top) - overscan), to: Math.min(n, rowAt(offsets, top + height) + 1 + overscan) };
}

/** The nearest scrolling ancestor of an element (null: the window). */
export function scrollParent(el: HTMLElement | null): HTMLElement | null {
  for (let p = el?.parentElement ?? null; p; p = p.parentElement) {
    const o = getComputedStyle(p).overflowY;
    if (o === 'auto' || o === 'scroll') return p;
  }
  return null;
}

/**
 * The rows of a list to render: those in view of its scrolling ancestor
 * (listRef: the element holding the rows, the spacers included), with
 * overscan rows around. Follows scrolling and resizing. Without layout (the
 * view measures 0: tests), the window's height is used.
 */
export function useVirtualRows(listRef: RefObject<HTMLElement | null>, offsets: number[], overscan = 10): { from: number; to: number } {
  const offsetsRef = useRef(offsets);
  offsetsRef.current = offsets;
  const [range, setRange] = useState(() => visibleRange(offsets, 0, window.innerHeight, overscan));
  const measure = useCallback(() => {
    const el = listRef.current;
    if (!el) return;
    const sc = scrollParent(el);
    const lr = el.getBoundingClientRect();
    const top = sc ? sc.getBoundingClientRect().top - lr.top : -lr.top;
    const height = (sc ? sc.clientHeight : window.innerHeight) || window.innerHeight;
    const next = visibleRange(offsetsRef.current, top, height, overscan);
    setRange((r) => (r.from === next.from && r.to === next.to ? r : next));
  }, [listRef, overscan]);
  // Again whenever the rows change (count, heights).
  useLayoutEffect(measure, [measure, offsets]);
  useEffect(() => {
    const sc = scrollParent(listRef.current);
    const target: HTMLElement | Window = sc ?? window;
    target.addEventListener('scroll', measure, { passive: true });
    window.addEventListener('resize', measure);
    const ro = typeof ResizeObserver !== 'undefined' && sc ? new ResizeObserver(measure) : null;
    if (ro && sc) ro.observe(sc);
    return () => {
      target.removeEventListener('scroll', measure);
      window.removeEventListener('resize', measure);
      ro?.disconnect();
    };
  }, [listRef, measure]);
  const n = offsets.length - 1;
  return { from: Math.min(range.from, n), to: Math.min(range.to, n) };
}
