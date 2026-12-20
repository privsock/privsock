import { useEffect, useRef, useState } from 'react';
import { api, AuthStep, errorMessage } from '../../api';
import { t } from '../../i18n';

/**
 * The sign-in dialog with the identity service: the current step, busy while
 * a request runs, the last error. Each request and each cancel is a
 * generation: the answer of a request canceled meanwhile (Back, closed) is
 * dropped, error included, and does not end the busy state of a newer one.
 */
export function useAuthFlow(onLoggedIn: () => void) {
  const [step, setStep] = useState<AuthStep | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const apply = (s: AuthStep) => {
    if (s.kind === 'done') {
      setStep(null);
      onLoggedIn();
      return;
    }
    if (s.kind === 'error') {
      setError(s.message || t('login.unknown_error'));
      setStep(null);
      return;
    }
    setError('');
    setStep(s);
  };

  // Asynchronous transitions (push approved, IdP done, timeout...) come as
  // events; applied with the latest callbacks.
  const applyRef = useRef<(s: AuthStep) => void>(() => {});
  applyRef.current = apply;
  useEffect(() => {
    return api.on('auth:step', (s: AuthStep) => applyRef.current(s));
  }, []);

  const generation = useRef(0);
  const run = async (fn: () => Promise<AuthStep>) => {
    const gen = ++generation.current;
    setBusy(true);
    setError('');
    try {
      const s = await fn();
      if (gen === generation.current) apply(s);
    } catch (e) {
      if (gen !== generation.current) return;
      setError(errorMessage(e));
      setStep(null);
    } finally {
      if (gen === generation.current) setBusy(false);
    }
  };

  /** Drops the request in flight and cancels the dialog on the backend. */
  const abort = () => {
    generation.current++;
    // Canceling cannot fail in a way the user can act on: the dialog is reset anyway.
    void api.authCancel().catch(() => {});
  };

  /** Back to the credentials form. */
  const cancel = () => {
    abort();
    setStep(null);
    setBusy(false);
  };

  return { step, busy, error, run, cancel, abort };
}
