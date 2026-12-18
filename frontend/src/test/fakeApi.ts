// Fake of the api facade (src/api.ts) for the tests: every method is a vi.fn
// that rejects "not mocked: <name>" until the test gives it a behaviour, so
// a call the test did not expect fails loudly instead of returning undefined.
// api.on is wired to an in-memory event bus ($bus) by default.
//
//   vi.mock('../api', async (orig) => {
//     const actual = await orig<typeof import('../api')>();
//     const { createFakeApi } = await import('../test/fakeApi');
//     return { ...actual, api: createFakeApi(actual.api) };
//   });
//   import { api } from '../api';
//   const fake = asFake(api);
//   fake.sshStart.mockResolvedValue(undefined);
//   fake.$bus.emit('ssh:closed', 'tab-1', 'bye');
//
// The defaults come back before each test (restoreMocks in vite.config.ts
// restores the implementation given to vi.fn).
import { vi, type Mock } from 'vitest';
import type { api } from '../api';
import { createEventBus, type EventBus } from './eventBus';

export type Api = typeof api;

/** The bindings return cancellable promises: a plain promise is enough for a fake. */
type Plain<R> = R extends PromiseLike<infer T> ? Promise<T> : R;
type FakeFn<F> = F extends (...args: infer A) => infer R ? Mock<(...args: A) => Plain<R>> : never;

export type FakeApi = { [K in keyof Api]: FakeFn<Api[K]> } & {
  /** Events of the fake backend: api.on subscribes here. */
  readonly $bus: EventBus;
};

/** Builds the fake from the real facade (its method names only: nothing of it is called). */
export function createFakeApi(real: Api): FakeApi {
  const bus = createEventBus();
  const fake: Record<string, unknown> = { $bus: bus };
  for (const key of Object.keys(real)) {
    fake[key] = key === 'on' ? vi.fn(bus.on) : vi.fn(() => Promise.reject(new Error(`not mocked: ${key}`)));
  }
  return fake as FakeApi;
}

/** The mocked api of a test file, typed as the fake. */
export const asFake = (a: Api) => a as unknown as FakeApi;

/** A promise settled by the test (requests answered out of order, late answers). */
export function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}
