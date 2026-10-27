import { useEffect, useRef, useState } from 'react';
import { Loader2, XCircle } from 'lucide-react';
import { Modal } from '../components/Dialogs';
import { t } from '../i18n';
import type { Cell } from './dbapi';

export type Move = 'right' | 'left' | 'down' | null;

/** Inline cell editor: Enter validates, Shift+Enter inserts a line break,
 *  Tab moves to the next cell, Ctrl/Cmd+Enter sets NULL, Escape cancels. */
export function CellEditor({ initial, typed, onCommit, onCancel }: { initial: Cell; typed?: string; onCommit: (v: Cell, move: Move) => void; onCancel: () => void }) {
  const [value, setValue] = useState(typed ?? initial ?? '');
  const done = useRef(false);
  const input = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    const el = input.current;
    if (!el) return;
    el.focus();
    if (typed === undefined) el.select();
    else el.setSelectionRange(el.value.length, el.value.length);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const commit = (v: Cell, move: Move) => {
    if (done.current) return;
    done.current = true;
    onCommit(v, move);
  };
  const cancel = () => {
    if (done.current) return;
    done.current = true;
    onCancel();
  };

  const lines = Math.min(8, value.split('\n').length);
  return (
    <div className="rg-editor" onMouseDown={(e) => e.stopPropagation()} onDoubleClick={(e) => e.stopPropagation()}>
      <textarea
        ref={input}
        className="mono"
        rows={lines}
        value={value}
        spellCheck={false}
        onChange={(e) => setValue(e.target.value)}
        onBlur={() => commit(value, null)}
        onKeyDown={(e) => {
          e.stopPropagation();
          const mod = e.metaKey || e.ctrlKey;
          if (e.key === 'Escape') {
            e.preventDefault();
            cancel();
          } else if (e.key === 'Enter' && mod) {
            e.preventDefault();
            commit(null, null);
          } else if (e.key === 'Enter' && !e.shiftKey && !e.altKey) {
            e.preventDefault();
            commit(value, 'down');
          } else if (e.key === 'Tab') {
            e.preventDefault();
            commit(value, e.shiftKey ? 'left' : 'right');
          }
        }}
      />
      <button className="rg-editor-null" title={t('Mettre à NULL')} onMouseDown={(e) => e.preventDefault()} onClick={() => commit(null, null)}>
        NULL
      </button>
    </div>
  );
}

/** Preview of the SQL of the pending changes, then their execution. */
export function ChangesPreview({ count, sql, error, loading, applying, onApply, onClose }: { count: number; sql: string; error: string; loading: boolean; applying: boolean; onApply: () => void; onClose: () => void }) {
  return (
    <Modal
      title={t('Valider les modifications')}
      wide
      onClose={() => !applying && onClose()}
      footer={
        <>
          <span className="muted">{t('{n} modifications', { n: count })}</span>
          <span className="spacer" />
          <button className="btn" onClick={onClose} disabled={applying}>{t('Annuler')}</button>
          <button className="btn primary" onClick={onApply} disabled={loading || applying || !sql}>
            {applying && <Loader2 size={14} className="spin" />}
            {t('Exécuter')}
          </button>
        </>
      }
    >
      {error && (
        <div className="dbe-preview-error">
          <XCircle size={14} />
          <span>{error}</span>
        </div>
      )}
      {loading ? (
        <div className="dbc-empty">
          <Loader2 size={18} className="spin" />
        </div>
      ) : (
        sql && <pre className="dbe-preview mono">{sql}</pre>
      )}
    </Modal>
  );
}
