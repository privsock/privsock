import { FormEvent, ReactNode, useCallback, useId, useRef, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { errorMessage } from '../api';
import { t } from '../i18n';
import { Modal, ModalSize } from './Modal';

/**
 * Submit handler of a form dialog: busy while it runs, the failure's message
 * kept, and one run at a time (a ref, not the busy state: a double Enter
 * comes before the re-render). A run that succeeds leaves busy set: the
 * dialog usually closes.
 */
export function useSubmit(fn: () => Promise<unknown>) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const running = useRef(false);
  const fnRef = useRef(fn);
  fnRef.current = fn;
  const submit = useCallback(async (ev?: FormEvent) => {
    ev?.preventDefault();
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setError('');
    try {
      await fnRef.current();
    } catch (e) {
      setError(errorMessage(e) || t('common.error'));
      running.current = false;
      setBusy(false);
    }
  }, []);
  return { submit, busy, error, setError };
}

/**
 * Dialog holding a form: Cancel and the submit button (spinner while busy,
 * or its icon) in the footer, the form in the body. Enter in a text field
 * submits it (submitOnEnter: implicit submission does not reach a footer
 * button in every engine).
 */
export function FormModal({
  title,
  onClose,
  onSubmit,
  submitLabel,
  submitIcon,
  busy,
  disabled,
  size,
  formClassName,
  submitOnEnter,
  footerStart,
  children,
}: {
  title: string;
  onClose: () => void;
  onSubmit: (ev?: FormEvent) => void;
  submitLabel: string;
  submitIcon?: ReactNode;
  busy?: boolean;
  disabled?: boolean;
  size?: ModalSize;
  formClassName?: string;
  submitOnEnter?: boolean;
  /** Left of the footer (before the spacer). */
  footerStart?: ReactNode;
  children: ReactNode;
}) {
  const formId = useId();
  return (
    <Modal
      size={size}
      title={title}
      onClose={onClose}
      footer={
        <>
          {footerStart}
          <span className="spacer" />
          <button type="button" className="btn" onClick={onClose}>
            {t('common.cancel')}
          </button>
          <button type="submit" form={formId} className="btn primary" disabled={busy || disabled}>
            {busy ? <Loader2 size={16} className="spin" /> : submitIcon} {submitLabel}
          </button>
        </>
      }
    >
      <form
        id={formId}
        className={formClassName}
        onSubmit={onSubmit}
        onKeyDown={
          submitOnEnter
            ? (ev) => {
                if (ev.key === 'Enter' && (ev.target as HTMLElement).tagName === 'INPUT' && !ev.nativeEvent.isComposing) {
                  ev.preventDefault();
                  onSubmit();
                }
              }
            : undefined
        }
      >
        {children}
      </form>
    </Modal>
  );
}
