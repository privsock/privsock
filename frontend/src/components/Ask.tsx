import { createContext, ReactNode, useCallback, useContext, useEffect, useRef, useState } from 'react';
import { Modal } from './Modal';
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
  placeholder?: string;
  confirmLabel?: string;
}

interface Ask {
  confirm: (o: ConfirmOptions) => Promise<boolean>;
  prompt: (o: PromptOptions) => Promise<string | null>;
}

type Pending =
  | { id: number; kind: 'confirm'; o: ConfirmOptions; resolve: (v: boolean) => void }
  | { id: number; kind: 'prompt'; o: PromptOptions; resolve: (v: string | null) => void };

const AskContext = createContext<Ask>({ confirm: async () => false, prompt: async () => null });

export const useAsk = () => useContext(AskContext);

let nextId = 1;

export function AskProvider({ children }: { children: ReactNode }) {
  // Questions asked while another one is shown wait their turn (each promise
  // is resolved, in order).
  const [queue, setQueue] = useState<Pending[]>([]);
  const confirm = useCallback(
    (o: ConfirmOptions) => new Promise<boolean>((resolve) => setQueue((q) => [...q, { id: nextId++, kind: 'confirm', o, resolve }])),
    [],
  );
  const prompt = useCallback(
    (o: PromptOptions) => new Promise<string | null>((resolve) => setQueue((q) => [...q, { id: nextId++, kind: 'prompt', o, resolve }])),
    [],
  );
  const api = useRef<Ask>({ confirm, prompt }).current;
  const pending = queue[0] ?? null;

  const close = (value: boolean | string | null) => {
    if (!pending) return;
    if (pending.kind === 'confirm') pending.resolve(value === true);
    else pending.resolve(typeof value === 'string' ? value : null);
    setQueue((q) => q.filter((x) => x.id !== pending.id));
  };

  return (
    <AskContext.Provider value={api}>
      {children}
      {pending?.kind === 'confirm' && (
        <Modal
          key={pending.id}
          size="sm"
          title={pending.o.title}
          onClose={() => close(false)}
          closeOnBackdrop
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
      {pending?.kind === 'prompt' && <PromptBody key={pending.id} o={pending.o} onClose={close} />}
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
      size="sm"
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
        <input ref={input} value={value} onChange={(e) => setValue(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && submit()} placeholder={o.placeholder} spellCheck={false} />
      </label>
    </Modal>
  );
}
