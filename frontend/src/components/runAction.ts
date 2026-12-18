// User actions whose failure must be told: an error toast instead of an
// unhandled promise rejection.
import { useCallback } from 'react';
import { errorMessage } from '../api';
import { t } from '../i18n';
import { type Push, useToast } from './Toasts';

/**
 * Runs an action (sync or async); a failure becomes an error toast titled
 * `title` with the error's message. Returns once the action is done (never
 * rejects).
 */
export async function runAction(toast: Push, title: string, fn: () => unknown): Promise<void> {
  try {
    await fn();
  } catch (e) {
    toast('error', title, errorMessage(e) || t('common.error'));
  }
}

/** runAction bound to the toasts of the component (and their source). */
export function useRunAction() {
  const toast = useToast();
  return useCallback((title: string, fn: () => unknown) => runAction(toast, title, fn), [toast]);
}
