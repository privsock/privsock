import { DependencyList, useCallback, useEffect, useRef, useState } from 'react';
import { errorMessage } from '../api';

export interface AsyncState<T> {
  data?: T;
  loading: boolean;
  /** Message of the last failure ("" when none). */
  error: string;
  /** Asks again (the answer of an older request is dropped). */
  reload: () => void;
}

/**
 * Data read once per change of deps, without the hand-written "alive" flag:
 * only the latest request's answer is kept (deps changed or unmounted
 * meanwhile: dropped). Data and error are cleared when a new request starts.
 */
export function useAsync<T>(fn: () => Promise<T>, deps: DependencyList): AsyncState<T> {
  const [state, setState] = useState<{ data?: T; loading: boolean; error: string }>({ loading: true, error: '' });
  const [attempt, setAttempt] = useState(0);
  const latest = useLatestRequest();
  useEffect(() => {
    const req = latest.begin();
    setState({ loading: true, error: '' });
    fn().then(
      (data) => req.current() && setState({ data, loading: false, error: '' }),
      (e) => req.current() && setState({ loading: false, error: errorMessage(e) }),
    );
    return latest.cancel;
  }, [...deps, attempt]); // eslint-disable-line react-hooks/exhaustive-deps
  const reload = useCallback(() => setAttempt((a) => a + 1), []);
  return { ...state, reload };
}

/**
 * Generation counter for requests whose answers may come out of order:
 * begin() starts one and its current() tells whether it is still the latest
 * (none started since, not cancelled — cancel on unmount).
 */
export function useLatestRequest() {
  const gen = useRef(0);
  useEffect(() => () => void ++gen.current, []);
  return useRef({
    begin: () => {
      const mine = ++gen.current;
      return { current: () => mine === gen.current };
    },
    cancel: () => void ++gen.current,
  }).current;
}
