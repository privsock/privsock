// SQL preview of an administration action: shows the SQL the engine generates
// for an Operation and runs it (or opens it in a console).
import { ReactNode, useState } from 'react';
import { AlertTriangle, Loader2, Play, SquareTerminal } from 'lucide-react';
import { errorMessage } from '../api';
import { Modal } from '../components/Modal';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import { dbapi, Operation, QueryError } from './dbapi';
import { list, queryErrorText } from './explorer-model';
import { useLoad } from './useLoad';
import './explorer.css';

const noop = () => {};

export interface SqlPreviewProps {
  tabId: string;
  /** Database the SQL runs in. */
  db: string;
  op: Operation;
  title: string;
  /** Destructive action: red confirm button and warning. */
  danger?: boolean;
  confirmLabel?: string;
  /** Text above the SQL (what the action does). */
  message?: ReactNode;
  /** Options shown under the message (cascade…); changing them rebuilds the SQL. */
  options?: ReactNode;
  onClose: () => void;
  /** Called after a successful execution. */
  onDone: () => void;
  onOpenConsole: (db: string, sql: string) => void;
}

/** Shows the SQL generated for an operation and runs it. */
export function SqlPreview(p: SqlPreviewProps) {
  const toast = useToast();
  const [sql, setSql] = useState('');
  const [running, setRunning] = useState(false);
  const [execError, setExecError] = useState<QueryError | null>(null);
  const { loading: building, error: buildError, setError: setBuildError } = useLoad(
    () => {
      setExecError(null);
      return dbapi.buildSQL(p.tabId, p.op);
    },
    [p.tabId, JSON.stringify(p.op)],
    setSql,
    (e) => {
      setSql('');
      setBuildError(errorMessage(e));
    },
  );

  const run = async () => {
    if (!sql || running) return;
    setRunning(true);
    setExecError(null);
    try {
      const r = await dbapi.exec(p.tabId, p.db, sql);
      if (r?.error) {
        setExecError(r.error);
        toast('error', p.title, queryErrorText(r.error));
        return;
      }
      const tags = list(r?.sets).map((s) => s.command).filter(Boolean);
      toast('success', p.title, tags.length ? tags.join(', ') : t('db.statement_executed'));
      p.onDone();
      p.onClose();
    } catch (e) {
      const message = errorMessage(e);
      setExecError({ message, detail: '', hint: '', code: '', position: 0 });
      toast('error', p.title, message);
    } finally {
      setRunning(false);
    }
  };

  return (
    <Modal
      title={p.title}
      onClose={running ? noop : p.onClose}
      footer={
        <>
          <button className="btn ghost" disabled={!sql} onClick={() => { p.onOpenConsole(p.db, sql); p.onClose(); }}>
            <SquareTerminal size={14} /> {t('db.open_in_console')}
          </button>
          <span className="spacer" />
          <button className="btn" onClick={p.onClose} disabled={running} autoFocus={p.danger}>{t('common.cancel')}</button>
          <button className={`btn ${p.danger ? 'danger' : 'primary'}`} disabled={!sql || building || running} onClick={run} autoFocus={!p.danger}>
            {running ? <Loader2 size={14} className="spin" /> : <Play size={14} />} {p.confirmLabel || t('db.execute')}
          </button>
        </>
      }
    >
      {p.danger && (
        <div className="db-danger-note">
          <AlertTriangle size={16} />
          <div>{p.message || t('db.action_cannot_undone')}</div>
        </div>
      )}
      {!p.danger && p.message && <p className="db-preview-message">{p.message}</p>}
      {p.options && <div className="db-preview-options">{p.options}</div>}
      <div className="db-preview-label">{t('db.generated_sql')}</div>
      {building ? (
        <div className="db-sql-preview muted"><Loader2 size={14} className="spin" /> {t('db.generating_sql')}</div>
      ) : buildError ? (
        <div className="db-error-box">{buildError}</div>
      ) : (
        <pre className="db-sql-preview">{sql}</pre>
      )}
      {execError && <div className="db-error-box">{queryErrorText(execError)}</div>}
      {p.db && <p className="hint db-preview-db">{t('db.executed_in_database', { db: p.db })}</p>}
    </Modal>
  );
}
