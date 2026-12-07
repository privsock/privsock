import { describe, expect, it } from 'vitest';
import { trackedIntervals } from './test-setup';

describe('test setup', () => {
  it('tracks the polling interval the Wails runtime starts when imported', async () => {
    await import('@wailsio/runtime');
    // The runtime's drag handler polls until its first tick: still pending here,
    // and cleared by the setup after the file (no tick after jsdom teardown).
    expect(trackedIntervals.size).toBeGreaterThan(0);
  });
});
