import { createContext, ReactNode, useCallback, useContext, useMemo, useState } from 'react';
import { AlertTriangle, CheckCircle2, Info, X, XCircle } from 'lucide-react';
import { t } from '../i18n';
import { notices } from './notifications';

type Kind = 'success' | 'error' | 'info' | 'warning';

interface Toast {
  id: number;
  kind: Kind;
  title: string;
  message?: string;
}

/** source: the connection or tab the toast is about, kept in the history. */
export type Push = (kind: Kind, title: string, message?: string, opts?: { source?: string }) => void;

const ToastContext = createContext<Push>(() => {});

/**
 * Connection or tab the toasts of a subtree are about (a session tab and its
 * contents): the default source of their history entries.
 */
export const ToastSource = createContext<string | undefined>(undefined);

export const useToast = (): Push => {
  const push = useContext(ToastContext);
  const source = useContext(ToastSource);
  return useMemo<Push>(() => (source ? (kind, title, message, opts) => push(kind, title, message, { source: opts?.source || source }) : push), [push, source]);
};

const icons = {
  success: CheckCircle2,
  error: XCircle,
  info: Info,
  warning: AlertTriangle,
};

let nextId = 1;

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([]);

  const dismiss = (id: number) => setToasts((list) => list.filter((x) => x.id !== id));

  const push = useCallback<Push>((kind, title, message, opts) => {
    // Every toast also goes to the history (notifications panel).
    notices.add({ kind, title, detail: message || undefined, source: opts?.source || undefined });
    const id = nextId++;
    setToasts((list) => [...list.slice(-4), { id, kind, title, message }]);
    setTimeout(() => dismiss(id), kind === 'error' ? 9000 : 4500);
  }, []);

  return (
    <ToastContext.Provider value={push}>
      {children}
      <div className="toasts">
        {toasts.map((toast) => {
          const Icon = icons[toast.kind];
          return (
            <div key={toast.id} className={`toast toast-${toast.kind}`} role={toast.kind === 'error' ? 'alert' : 'status'}>
              <Icon size={16} className="toast-icon" />
              <div className="toast-body">
                <div className="toast-title">{toast.title}</div>
                {toast.message && <div className="toast-message">{toast.message}</div>}
              </div>
              <button className="icon-btn small" onClick={() => dismiss(toast.id)} aria-label={t('common.close')} title={t('common.close')}>
                <X size={14} />
              </button>
            </div>
          );
        })}
      </div>
    </ToastContext.Provider>
  );
}
