// Typed fakes of the binding facades for component tests: a method a test did
// not set rejects with "not mocked: <name>", so an unexpected call fails
// loudly instead of returning undefined.
//
//   const fake = vi.hoisted(() => ({ db: undefined as unknown as Fake<DbApi> }));
//   vi.mock('../db/dbapi', async (orig) => {
//     const { makeFake } = await import('../test/fakeDbApi');
//     fake.db = makeFake<DbApi>('dbapi');
//     return { ...(await orig<typeof import('../db/dbapi')>()), dbapi: fake.db.api };
//   });
//   beforeEach(() => fake.db.reset({ roles: vi.fn().mockResolvedValue([]) }));
import type { dbapi } from '../db/dbapi';

export type DbApi = typeof dbapi;

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Methods<T> = { [K in keyof T]: T[K] extends (...args: any[]) => any ? T[K] : never };

export interface Fake<T> {
  /** The object handed to the code under test. */
  api: T;
  /** Replaces the implemented methods (the others reject again). */
  reset: (impl?: Partial<Methods<T>>) => void;
  /** Adds or replaces some methods. */
  set: (impl: Partial<Methods<T>>) => void;
}

export function makeFake<T extends object>(name: string): Fake<T> {
  let impl: Partial<Record<PropertyKey, unknown>> = {};
  const api = new Proxy({} as T, {
    get(_, key) {
      if (key in impl) return impl[key];
      if (typeof key === 'symbol' || key === 'then') return undefined; // not a promise
      return () => Promise.reject(new Error(`not mocked: ${name}.${String(key)}`));
    },
  });
  return {
    api,
    reset: (next = {}) => {
      impl = { ...next };
    },
    set: (more) => {
      impl = { ...impl, ...more };
    },
  };
}
