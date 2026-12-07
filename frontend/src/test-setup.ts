// Vitest setup, run before each test file (vite.config.ts → test.setupFiles).
//
// When imported, the Wails runtime (@wailsio/runtime, drag.js) polls the page
// with window.setInterval (every 50 ms). A test file that ends sooner leaves
// that interval running after jsdom is torn down, and its next tick throws
// "window is not defined", an unhandled error that fails the run (seen on the
// slower CI machines). The intervals created through window are tracked and
// cleared once the file's tests are done.
import { afterAll } from 'vitest';

type IntervalID = ReturnType<typeof window.setInterval>;

export const trackedIntervals = new Set<IntervalID>();

if (typeof window !== 'undefined') {
  const setInterval = window.setInterval.bind(window);
  const clearInterval = window.clearInterval.bind(window);
  window.setInterval = ((handler: TimerHandler, timeout?: number, ...args: unknown[]) => {
    const id = setInterval(handler, timeout, ...args);
    trackedIntervals.add(id);
    return id;
  }) as typeof window.setInterval;
  window.clearInterval = ((id?: IntervalID) => {
    if (id !== undefined) trackedIntervals.delete(id);
    clearInterval(id);
  }) as typeof window.clearInterval;
  afterAll(() => {
    for (const id of trackedIntervals) clearInterval(id);
    trackedIntervals.clear();
  });
}
