import { describe, expect, it } from 'vitest';
import { rowAt, rowOffsets, visibleRange } from './useVirtualRows';

describe('virtual rows', () => {
  const offsets = rowOffsets(10000, (i) => (i % 100 === 0 ? 32 : 28));

  it('computes prefix offsets', () => {
    expect(offsets.slice(0, 4)).toEqual([0, 32, 60, 88]);
    expect(offsets[10000]).toBe(100 * 32 + 9900 * 28);
  });

  it('finds the row at a position', () => {
    expect(rowAt(offsets, 0)).toBe(0);
    expect(rowAt(offsets, 31)).toBe(0);
    expect(rowAt(offsets, 32)).toBe(1);
    expect(rowAt(offsets, 1e9)).toBe(9999);
    expect(rowAt(offsets, -5)).toBe(0);
    expect(rowAt([0], 10)).toBe(0);
  });

  it('keeps only the rows in view, with a margin', () => {
    const top = offsets[5000];
    const r = visibleRange(offsets, top, 600, 10);
    expect(r.from).toBe(4990);
    expect(r.to - r.from).toBeLessThan(60);
    expect(visibleRange(offsets, 0, 600, 10).from).toBe(0);
    expect(visibleRange(offsets, offsets[10000], 600, 10).to).toBe(10000);
    expect(visibleRange([0], 0, 600, 10)).toEqual({ from: 0, to: 0 });
  });
});
