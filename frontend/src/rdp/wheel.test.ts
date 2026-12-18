import { describe, expect, it } from 'vitest';
import { PTR_FLAGS_HWHEEL, WHEEL_IDLE_MS, WheelAccumulator } from './keymap';

const rot = (f: number) => {
  const r = f & 0x1ff;
  return r & 0x100 ? r - 0x200 : r;
};
/** Total rotation (in notches) of a list of flags. */
const notches = (flags: number[]) => flags.reduce((n, f) => n + rot(f) / 120, 0);

describe('WheelAccumulator', () => {
  it('scrolls a trackpad gesture by its distance, not by its number of events', () => {
    const w = new WheelAccumulator();
    // 100 events of 2 px, 8 ms apart: 200 px down.
    let total = 0;
    for (let i = 0; i < 100; i++) total += notches(w.push(2, 0, false, i * 8));
    expect(total).toBe(-4);
  });

  it('moves at least one notch at the start of a gesture (slow mouse wheel)', () => {
    const w = new WheelAccumulator();
    expect(notches(w.push(4, 0, false, 0))).toBe(-1);
    // The same gesture: that notch was taken in advance.
    expect(notches(w.push(4, 0, false, 10))).toBe(0);
    // A tick after a pause: a new gesture.
    expect(notches(w.push(-4, 0, false, 10 + WHEEL_IDLE_MS + 1))).toBe(1);
  });

  it('keeps the speed of a 100 px wheel notch (two notches)', () => {
    const w = new WheelAccumulator();
    expect(notches(w.push(100, 0, false, 0))).toBe(-2);
    expect(notches(w.push(100, 0, false, 50))).toBe(-2);
  });

  it('converts lines and pages (deltaMode)', () => {
    expect(notches(new WheelAccumulator().push(3, 1, false, 0))).toBe(-2); // 3 lines = 100 px
    const page = new WheelAccumulator().push(1, 2, false, 0);
    expect(page.length).toBeGreaterThan(1); // several messages of at most 2 notches
    expect(page.every((f) => Math.abs(rot(f)) <= 240)).toBe(true);
    expect(notches(page)).toBe(-10); // capped
  });

  it('starts over when the direction changes', () => {
    const w = new WheelAccumulator();
    w.push(40, 0, false, 0); // one notch down, 10 px left over (borrowed: -10)
    expect(notches(w.push(-10, 0, false, 10))).toBe(1);
  });

  it('counts the horizontal wheel apart', () => {
    const w = new WheelAccumulator();
    const h = w.push(60, 0, true, 0);
    expect(h.every((f) => (f & PTR_FLAGS_HWHEEL) !== 0)).toBe(true);
    expect(notches(h)).toBe(-1);
    expect(notches(w.push(60, 0, false, 5))).toBe(-1);
  });

  it('sends nothing for an empty delta', () => {
    expect(new WheelAccumulator().push(0, 0, false, 0)).toEqual([]);
  });
});
