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
  /** Text above the field. */
  message?: ReactNode;
  label: string;
  initial?: string;
  placeholder?: string;
  confirmLabel?: string;
  /** Values offered under the field: a click fills it in, a double click submits. */
  suggestions?: string[];
  /** Heading of the suggestions. */
  suggestionsLabel?: string;
  /** Problem with a value ('' when valid), shown under the field once typed. */
  validate?: (value: string) => string;
}

/** One choice of a list (radio buttons). */
export interface Choice {
  value: string;
  label: string;
  /** Secondary text after the label (an identifier, monospace). */
  detail?: string;
  /** Small tag after it (e.g. "default"). */
  badge?: string;
}

interface ChooseOptions {
  title: string;
  message?: ReactNode;
  choices: Choice[];
  /** Selected at first (the first choice otherwise). */
  initial?: string;
  confirmLabel?: string;
}

interface CheckboxConfirmOptions extends ConfirmOptions {
  /** Label of a checkbox under the message (e.g. "Don't ask again"). */
  checkbox: string;
}

/** Answer of a confirmation with a checkbox: confirmed, and the checkbox state. */
export interface CheckboxAnswer {
  ok: boolean;
  checked: boolean;
}

export interface Ask {
  confirm: (o: ConfirmOptions) => Promise<boolean>;
  /** A confirmation with a checkbox under the message. */
  confirmWithCheckbox: (o: CheckboxConfirmOptions) => Promise<CheckboxAnswer>;
  prompt: (o: PromptOptions) => Promise<string | null>;
  /** One value among choices (radio buttons); null when canceled. */
  choose: (o: ChooseOptions) => Promise<string | null>;
}

type Pending =
  | { id: number; kind: 'confirm'; o: ConfirmOptions & { checkbox?: string }; resolve: (v: CheckboxAnswer) => void }
  | { id: number; kind: 'prompt'; o: PromptOptions; resolve: (v: string | null) => void }
  | { id: number; kind: 'choose'; o: ChooseOptions; resolve: (v: string | null) => void };

const AskContext = createContext<Ask>({
  confirm: async () => false,
  confirmWithCheckbox: async () => ({ ok: false, checked: false }),
  prompt: async () => null,
  choose: async () => null,
});

export const useAsk = () => useContext(AskContext);

let nextId = 1;

export function AskProvider({ children }: { children: ReactNode }) {
  // Questions asked while another one is shown wait their turn (each promise
  // is resolved, in order).
  const [queue, setQueue] = useState<Pending[]>([]);
  const confirmWithCheckbox = useCallback(
    (o: ConfirmOptions & { checkbox?: string }) => new Promise<CheckboxAnswer>((resolve) => setQueue((q) => [...q, { id: nextId++, kind: 'confirm', o, resolve }])),
    [],
  );
  const confirm = useCallback((o: ConfirmOptions) => confirmWithCheckbox(o).then((a) => a.ok), [confirmWithCheckbox]);
  const prompt = useCallback(
    (o: PromptOptions) => new Promise<string | null>((resolve) => setQueue((q) => [...q, { id: nextId++, kind: 'prompt', o, resolve }])),
    [],
  );
  const choose = useCallback(
    (o: ChooseOptions) => new Promise<string | null>((resolve) => setQueue((q) => [...q, { id: nextId++, kind: 'choose', o, resolve }])),
    [],
  );
  const api = useRef<Ask>({ confirm, confirmWithCheckbox, prompt, choose }).current;
  const pending = queue[0] ?? null;

  const close = (value: boolean | string | null, checked = false) => {
    if (!pending) return;
    if (pending.kind === 'confirm') pending.resolve({ ok: value === true, checked: value === true && checked });
    else pending.resolve(typeof value === 'string' ? value : null);
    setQueue((q) => q.filter((x) => x.id !== pending.id));
  };

  return (
    <AskContext.Provider value={api}>
      {children}
      {pending?.kind === 'confirm' && <ConfirmBody key={pending.id} o={pending.o} onClose={close} />}
      {pending?.kind === 'prompt' && <PromptBody key={pending.id} o={pending.o} onClose={close} />}
      {pending?.kind === 'choose' && <ChooseBody key={pending.id} o={pending.o} onClose={close} />}
    </AskContext.Provider>
  );
}

function ConfirmBody({ o, onClose }: { o: ConfirmOptions & { checkbox?: string }; onClose: (v: boolean, checked?: boolean) => void }) {
  const [checked, setChecked] = useState(false);
  return (
    <Modal
      size="sm"
      title={o.title}
      onClose={() => onClose(false)}
      closeOnBackdrop
      footer={
        <>
          <button className="btn" onClick={() => onClose(false)}>{t('common.cancel')}</button>
          <button className={`btn ${o.danger ? 'danger' : 'primary'}`} autoFocus onClick={() => onClose(true, checked)}>
            {o.confirmLabel || t('ask.confirm')}
          </button>
        </>
      }
    >
      <div className="ask-message">{o.message}</div>
      {o.checkbox && (
        <label className="check ask-check">
          <input type="checkbox" checked={checked} onChange={(e) => setChecked(e.target.checked)} />
          <span>{o.checkbox}</span>
        </label>
      )}
    </Modal>
  );
}

function PromptBody({ o, onClose }: { o: PromptOptions; onClose: (v: string | null) => void }) {
  const [value, setValue] = useState(o.initial || '');
  const [touched, setTouched] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    // Select the name without its extension, like file managers do (a value
    // among suggestions, a host name, is selected whole).
    const el = input.current;
    if (!el) return;
    el.focus();
    const dot = o.suggestions ? -1 : value.lastIndexOf('.');
    el.setSelectionRange(0, dot > 0 ? dot : value.length);
  }, []);
  const v = value.trim();
  const problem = v && o.validate ? o.validate(v) : '';
  const submit = (x = v) => {
    setTouched(true);
    if (x && !(o.validate && o.validate(x))) onClose(x);
  };
  const errorId = useRef(`ask-error-${nextId++}`).current;
  return (
    <Modal
      size="sm"
      title={o.title}
      onClose={() => onClose(null)}
      footer={
        <>
          <button className="btn" onClick={() => onClose(null)}>{t('common.cancel')}</button>
          <button className="btn primary" disabled={!v || !!problem} onClick={() => submit()}>{o.confirmLabel || t('common.submit')}</button>
        </>
      }
    >
      {o.message && <div className="ask-message ask-prompt-message">{o.message}</div>}
      <label className="field">
        <span>{o.label}</span>
        <input
          ref={input}
          value={value}
          onChange={(e) => setValue(e.target.value)}
          onBlur={() => setTouched(true)}
          onKeyDown={(e) => e.key === 'Enter' && submit()}
          placeholder={o.placeholder}
          spellCheck={false}
          autoCapitalize="off"
          autoCorrect="off"
          aria-invalid={!!problem && touched}
          aria-describedby={problem && touched ? errorId : undefined}
        />
      </label>
      {problem && touched && (
        <p className="hint db-hint-error" id={errorId} role="alert">
          {problem}
        </p>
      )}
      {!!o.suggestions?.length && (
        <div className="ask-suggestions" role="group" aria-label={o.suggestionsLabel || o.label}>
          {o.suggestionsLabel && <div className="ask-suggestions-label">{o.suggestionsLabel}</div>}
          {o.suggestions.map((sug) => (
            <button
              key={sug}
              type="button"
              className={`ask-suggestion ${sug.toLowerCase() === v.toLowerCase() ? 'selected' : ''}`}
              aria-pressed={sug.toLowerCase() === v.toLowerCase()}
              onClick={() => {
                setValue(sug);
                input.current?.focus();
              }}
              onDoubleClick={() => submit(sug)}
            >
              {sug}
            </button>
          ))}
        </div>
      )}
    </Modal>
  );
}

function ChooseBody({ o, onClose }: { o: ChooseOptions; onClose: (v: string | null) => void }) {
  const [value, setValue] = useState(o.choices.some((c) => c.value === o.initial) ? o.initial! : (o.choices[0]?.value ?? ''));
  const name = useRef(`ask-choice-${nextId++}`).current;
  const submit = () => value && onClose(value);
  return (
    <Modal
      size="sm"
      title={o.title}
      onClose={() => onClose(null)}
      footer={
        <>
          <button className="btn" onClick={() => onClose(null)}>{t('common.cancel')}</button>
          <button className="btn primary" disabled={!value} onClick={submit}>{o.confirmLabel || t('ask.confirm')}</button>
        </>
      }
    >
      {o.message && <div className="ask-message">{o.message}</div>}
      <form
        className="ask-choices"
        role="radiogroup"
        aria-label={o.title}
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        {o.choices.map((c) => (
          <label key={c.value} className="check ask-choice">
            <input
              type="radio"
              name={name}
              value={c.value}
              checked={value === c.value}
              autoFocus={value === c.value}
              onChange={() => setValue(c.value)}
              onKeyDown={(e) => e.key === 'Enter' && (e.preventDefault(), onClose(c.value))}
            />
            <span className="ask-choice-label">{c.label}</span>
            {c.detail && <span className="muted ask-choice-detail">{c.detail}</span>}
            {c.badge && <span className="ask-choice-badge">{c.badge}</span>}
          </label>
        ))}
      </form>
    </Modal>
  );
}
