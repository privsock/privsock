// Loading effect: runs a request when its inputs change and keeps only the
// answer of the latest one (an answer arriving after the inputs changed, or
// after the component went away, is dropped).
import { DependencyList, useCallback, useEffect, useRef, useState } from 'react';
import { errorMessage } from '../api';

export interface Load {
  /** The latest run is pending. */
  loading: boolean;
  /** Message of the latest run's failure (when no `onError` is given). */
  error: string;
  setError: (message: string) => void;
  /** Runs the request again with the same inputs. */
  reload: () => void;
}

/**
 * Runs `load` when `deps` change (or on `reload`) and hands its result to
 * `onDone`, unless a newer run or the unmount superseded it. A failure goes to
 * `onError` when given, otherwise to `error`.
 */
export function useLoad<T>(load: () => Promise<T>, deps: DependencyList, onDone: (value: T) => void, onError?: (e: unknown) => void): Load {
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [tick, setTick] = useState(0);
  // The callbacks of the latest render: the effect only follows `deps`.
  const latest = useRef({ load, onDone, onError });
  latest.current = { load, onDone, onError };
  useEffect(() => {
    let current = true;
    setLoading(true);
    setError('');
    latest.current
      .load()
      .then((v) => {
        if (!current) return;
        latest.current.onDone(v);
        setLoading(false);
      })
      .catch((e) => {
        if (!current) return;
        const fail = latest.current.onError;
        if (fail) fail(e);
        else setError(errorMessage(e));
        setLoading(false);
      });
    return () => {
      current = false;
    };
  }, [...deps, tick]); // eslint-disable-line react-hooks/exhaustive-deps
  const reload = useCallback(() => setTick((n) => n + 1), []);
  return { loading, error, setError, reload };
}
