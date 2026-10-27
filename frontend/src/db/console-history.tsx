import { useEffect, useMemo, useRef, useState } from 'react';
import { History, Search, XCircle } from 'lucide-react';
import { locale, t } from '../i18n';
import { fmtMs } from './console-results';

export interface HistoryEntry {
  sql: string;
  time: Date;
  db: string;
  ok: boolean;
  durationMs: number;
}

/** Statements run in the console (newest first); a click inserts one in the editor. */
export default function HistoryButton({ entries, onPick }: { entries: HistoryEntry[]; onPick: (sql: string) => void }) {
  const [open, setOpen] = useState(false);
  const [filter, setFilter] = useState('');
  const box = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => !box.current?.contains(e.target as Node) && setOpen(false);
    window.addEventListener('mousedown', close);
    return () => window.removeEventListener('mousedown', close);
  }, [open]);

  const shown = useMemo(() => {
    const f = filter.trim().toLowerCase();
    return f ? entries.filter((e) => e.sql.toLowerCase().includes(f)) : entries;
  }, [entries, filter]);

  return (
    <div className="dbc-history" ref={box}>
      <button className={`icon-btn small ${open ? 'on' : ''}`} title={t('Historique')} onClick={() => setOpen(!open)} disabled={!entries.length}>
        <History size={14} />
      </button>
      {open && (
        <div
          className="dbc-pop"
          onKeyDown={(e) => {
            e.stopPropagation();
            if (e.key === 'Escape') setOpen(false);
          }}
        >
          <div className="dbc-pop-search">
            <Search size={13} />
            <input autoFocus placeholder={t('Filtrer l’historique')} value={filter} onChange={(e) => setFilter(e.target.value)} spellCheck={false} />
          </div>
          <div className="dbc-pop-list">
            {shown.map((e, i) => (
              <button
                key={i}
                className="dbc-hist-item"
                title={e.sql}
                onClick={() => {
                  onPick(e.sql);
                  setOpen(false);
                }}
              >
                <span className="dbc-hist-meta">
                  {!e.ok && <XCircle size={11} className="dbc-hist-err" />}
                  {e.time.toLocaleTimeString(locale())} · {e.db} · {fmtMs(e.durationMs)}
                </span>
                <span className="dbc-hist-sql mono">{e.sql.length > 400 ? e.sql.slice(0, 400) + '…' : e.sql}</span>
              </button>
            ))}
            {!shown.length && <div className="dbc-pop-empty">{t('Aucun résultat')}</div>}
          </div>
        </div>
      )}
    </div>
  );
}
