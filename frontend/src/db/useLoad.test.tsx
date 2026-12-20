import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useLoad } from './useLoad';

afterEach(cleanup);

/** A promise settled by the test. */
function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

describe('useLoad', () => {
  it('hands the result over and ends loading', async () => {
    const done = vi.fn();
    const { result } = renderHook(() => useLoad(() => Promise.resolve(42), [], done));
    expect(result.current.loading).toBe(true);
    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(done).toHaveBeenCalledWith(42);
    expect(result.current.error).toBe('');
  });

  it('keeps only the answer of the latest inputs', async () => {
    const first = deferred<string>();
    const second = deferred<string>();
    const done = vi.fn();
    const { result, rerender } = renderHook(({ k }) => useLoad(() => (k === 1 ? first.promise : second.promise), [k], done), { initialProps: { k: 1 } });
    rerender({ k: 2 });
    await act(async () => second.resolve('b'));
    await act(async () => first.resolve('a'));
    expect(done.mock.calls).toEqual([['b']]);
    expect(result.current.loading).toBe(false);
  });

  it('reports a failure as error, or to onError when given', async () => {
    const { result } = renderHook(() => useLoad(() => Promise.reject(new Error('boom')), [], () => {}));
    await waitFor(() => expect(result.current.error).toBe('boom'));
    expect(result.current.loading).toBe(false);

    const onError = vi.fn();
    const { result: r2 } = renderHook(() => useLoad(() => Promise.reject(new Error('x')), [], () => {}, onError));
    await waitFor(() => expect(onError).toHaveBeenCalled());
    expect(r2.current.error).toBe('');
  });

  it('reloads with the same inputs, clearing the error', async () => {
    let n = 0;
    const load = vi.fn(() => (++n === 1 ? Promise.reject(new Error('first')) : Promise.resolve(n)));
    const done = vi.fn();
    const { result } = renderHook(() => useLoad(load, [], done));
    await waitFor(() => expect(result.current.error).toBe('first'));
    act(() => result.current.reload());
    await waitFor(() => expect(done).toHaveBeenCalledWith(2));
    expect(result.current.error).toBe('');
  });

  it('drops an answer arriving after unmount', async () => {
    const d = deferred<number>();
    const done = vi.fn();
    const { unmount } = renderHook(() => useLoad(() => d.promise, [], done));
    unmount();
    await act(async () => d.resolve(1));
    expect(done).not.toHaveBeenCalled();
  });
});
