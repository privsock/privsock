import { createContext, ReactNode, useCallback, useContext, useEffect, useRef, useState } from 'react';
import { Modal } from './Dialogs';
import { t } from '../i18n';

// Confirmation and text input dialogs. window.confirm / window.prompt are not
// available in the application's web view (they return immediately).

interface ConfirmOptions {
  title: string;
  message: ReactNode;
  confirmLabel?: string;
  danger?: boolean;
}

interface PromptOptions {
  title: string;
  label: string;
  initial?: string;
  confirmLabel?: string;
}

interface Ask {
  confirm: (o: ConfirmOptions) => Promise<boolean>;
  prompt: (o: PromptOptions) => Promise<string | null>;
}

type Pending =
  | { kind: 'confirm'; o: ConfirmOptions; resolve: (v: boolean) => void }
  | { kind: 'prompt'; o: PromptOptions; resolve: (v: string | null) => void };

const AskContext = createContext<Ask>({ confirm: async () => false, prompt: async () => null });

export const useAsk = () => useContext(AskContext);

export function AskProvider({ children }: { children: ReactNode }) {
  const [pending, setPending] = useState<Pending | null>(null);
  const confirm = useCallback((o: ConfirmOptions) => new Promise<boolean>((resolve) => setPending({ kind: 'confirm', o, resolve })), []);
  const prompt = useCallback((o: PromptOptions) => new Promise<string | null>((resolve) => setPending({ kind: 'prompt', o, resolve })), []);
  const api = useRef<Ask>({ confirm, prompt }).current;

  const close = (value: boolean | string | null) => {
    if (!pending) return;
    if (pending.kind === 'confirm') pending.resolve(value === true);
    else pending.resolve(typeof value === 'string' ? value : null);
    setPending(null);
  };

  return (
    <AskContext.Provider value={api}>
      {children}
      {pending?.kind === 'confirm' && (
        <Modal
          title={pending.o.title}
          onClose={() => close(false)}
          footer={
            <>
              <button className="btn" onClick={() => close(false)}>{t('common.cancel')}</button>
              <button className={`btn ${pending.o.danger ? 'danger' : 'primary'}`} autoFocus onClick={() => close(true)}>
                {pending.o.confirmLabel || t('ask.confirm')}
              </button>
            </>
          }
        >
          <div className="ask-message">{pending.o.message}</div>
        </Modal>
      )}
      {pending?.kind === 'prompt' && <PromptBody o={pending.o} onClose={close} />}
    </AskContext.Provider>
  );
}

function PromptBody({ o, onClose }: { o: PromptOptions; onClose: (v: string | null) => void }) {
  const [value, setValue] = useState(o.initial || '');
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    // Select the name without its extension, like file managers do.
    const el = input.current;
    if (!el) return;
    el.focus();
    const dot = value.lastIndexOf('.');
    el.setSelectionRange(0, dot > 0 ? dot : value.length);
  }, []);
  const submit = () => value.trim() && onClose(value.trim());
  return (
    <Modal
      title={o.title}
      onClose={() => onClose(null)}
      footer={
        <>
          <button className="btn" onClick={() => onClose(null)}>{t('common.cancel')}</button>
          <button className="btn primary" disabled={!value.trim()} onClick={submit}>{o.confirmLabel || t('common.submit')}</button>
        </>
      }
    >
      <label className="field">
        <span>{o.label}</span>
        <input ref={input} value={value} onChange={(e) => setValue(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && submit()} spellCheck={false} />
      </label>
    </Modal>
  );
}
