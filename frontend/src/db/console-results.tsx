import { useEffect, useRef } from 'react';
import { AlertCircle, CheckCircle2, Info, Loader2, MessageSquare, Play, Trash2, XCircle } from 'lucide-react';
import { locale, t } from '../i18n';
import type { QueryError, ResultSet } from './dbapi';
import ResultGrid from './ResultGrid';

export interface OutputEntry {
  id: number;
  time: Date;
  kind: 'stmt' | 'notice' | 'error' | 'info';
  text: string;
  /** Summary shown after the text (rows, duration). */
  summary?: string;
  sql?: string;
}

export interface RunResult {
  /** Changes at every run (resets the grids). */
  id: number;
  sets: ResultSet[];
  error: QueryError | null;
  /** Qualified table guessed from the statement, for "Copy as INSERT". */
  table?: string;
  /** Error position mapped to the editor, -1 when unknown. */
  errorOffset: number;
}

export function fmtMs(ms: number): string {
  if (ms < 1) return `${ms.toLocaleString(locale(), { maximumFractionDigits: 2 })} ms`;
  if (ms < 1000) return `${Math.round(ms).toLocaleString(locale())} ms`;
  if (ms < 60000) return `${(ms / 1000).toLocaleString(locale(), { maximumFractionDigits: 2 })} s`;
  const m = Math.floor(ms / 60000);
  return `${m} min ${Math.round((ms % 60000) / 1000)} s`;
}

/** "UPDATE 3 — 12 ms" */
export const setMessage = (s: ResultSet) => `${s.command || 'OK'} — ${fmtMs(s.durationMs)}`;

const hasGrid = (s: ResultSet) => (s.columns?.length || 0) > 0;
const isPlan = (s: ResultSet) => s.columns?.length === 1 && s.columns[0].name === 'QUERY PLAN';

/** Keys of the result tabs of a run, in display order. */
export function resultTabs(r: RunResult | null): { key: string; label: string; count?: number }[] {
  const tabs: { key: string; label: string; count?: number }[] = [];
  if (!r) return tabs;
  if (r.error) tabs.push({ key: 'error', label: t('Erreur') });
  let n = 0;
  r.sets.forEach((s, i) => {
    if (hasGrid(s)) tabs.push({ key: `set-${i}`, label: isPlan(s) ? t('Plan') : t('Résultat {n}', { n: ++n }), count: s.rows?.length || 0 });
  });
  if (r.sets.some((s) => !hasGrid(s))) tabs.push({ key: 'messages', label: t('Messages') });
  return tabs;
}

/** Tab shown after a run: the error, else the last grid, else the messages. */
export function defaultTab(r: RunResult): string {
  const tabs = resultTabs(r);
  if (r.error) return 'error';
  const grids = tabs.filter((x) => x.key.startsWith('set-'));
  if (grids.length) return grids[grids.length - 1].key;
  return tabs.length ? tabs[0].key : 'output';
}

interface Props {
  result: RunResult | null;
  output: OutputEntry[];
  tab: string;
  onTab: (key: string) => void;
  running: boolean;
  elapsed: number;
  onGotoError: () => void;
  onClearOutput: () => void;
  onOpenSql: (sql: string) => void;
  emptyHint?: string;
}

export default function ConsoleResults({ result, output, tab, onTab, running, elapsed, onGotoError, onClearOutput, onOpenSql, emptyHint }: Props) {
  const tabs = resultTabs(result);
  const current = tab === 'output' || tabs.some((x) => x.key === tab) ? tab : tabs[0]?.key || 'output';
  const nf = (n: number) => n.toLocaleString(locale());

  let content;
  if (current === 'output') {
    content = <OutputLog entries={output} onOpenSql={onOpenSql} />;
  } else if (current === 'error' && result?.error) {
    const e = result.error;
    content = (
      <div className="dbc-error">
        <div className="dbc-error-title">
          <XCircle size={15} />
          <span>{e.message}</span>
        </div>
        {e.detail && (
          <div className="dbc-error-row">
            <b>{t('Détail')}</b>
            <span>{e.detail}</span>
          </div>
        )}
        {e.hint && (
          <div className="dbc-error-row">
            <b>{t('Conseil')}</b>
            <span>{e.hint}</span>
          </div>
        )}
        <div className="dbc-error-meta">
          {e.code && <span>SQLSTATE {e.code}</span>}
          {e.position > 0 && <span>{t('Position {n}', { n: e.position })}</span>}
          {result.errorOffset >= 0 && (
            <button className="link-btn" onClick={onGotoError}>
              {t("Aller à l'erreur")}
            </button>
          )}
        </div>
        {result.sets.length > 0 && <div className="hint">{t('{n} instructions exécutées avant l’erreur', { n: result.sets.length })}</div>}
      </div>
    );
  } else if (current === 'messages' && result) {
    content = (
      <div className="dbc-messages">
        {result.sets.map((s, i) =>
          hasGrid(s) ? null : (
            <div key={i} className="dbc-message">
              <CheckCircle2 size={13} className="ok" />
              <span className="mono">{setMessage(s)}</span>
            </div>
          ),
        )}
      </div>
    );
  } else if (result && current.startsWith('set-')) {
    const s = result.sets[Number(current.slice(4))];
    content = s && isPlan(s) ? (
      <pre className="dbc-plan mono">{(s.rows || []).map((r) => r[0] ?? '').join('\n')}</pre>
    ) : s ? (
      <ResultGrid
        key={`${result.id}-${current}`}
        columns={s.columns || []}
        rows={s.rows || []}
        truncated={s.truncated}
        tableName={result.table}
        exportName={result.table || 'result'}
        footer={<span className="muted">{setMessage(s)}</span>}
      />
    ) : null;
  }

  return (
    <div className="dbc-results">
      <div className="dbc-rtabs">
        {tabs.map((x) => (
          <button key={x.key} className={`dbc-rtab ${current === x.key ? 'on' : ''} ${x.key === 'error' ? 'err' : ''}`} onClick={() => onTab(x.key)}>
            {x.key === 'error' ? <AlertCircle size={12} /> : x.key === 'messages' ? <MessageSquare size={12} /> : null}
            {x.label}
            {x.count !== undefined && <span className="dbc-rcount">{nf(x.count)}</span>}
          </button>
        ))}
        <button className={`dbc-rtab ${current === 'output' ? 'on' : ''}`} onClick={() => onTab('output')}>
          {t('Sortie')}
          {output.length > 0 && <span className="dbc-rcount">{nf(output.length)}</span>}
        </button>
        <span className="spacer" />
        {current === 'output' && output.length > 0 && (
          <button className="icon-btn small" title={t('Effacer la sortie')} onClick={onClearOutput}>
            <Trash2 size={13} />
          </button>
        )}
        {running && (
          <span className="dbc-running">
            <Loader2 size={12} className="spin" />
            {fmtMs(elapsed)}
          </span>
        )}
      </div>
      <div className="dbc-rbody">
        {content ||
          (running ? (
            <div className="dbc-empty">
              <Loader2 size={18} className="spin" />
              <span>{t('Exécution…')}</span>
            </div>
          ) : (
            <div className="dbc-empty">
              <Play size={18} />
              <span>{t('Exécutez une requête pour afficher ses résultats')}</span>
              {emptyHint && <span className="dbc-empty-hint">{emptyHint}</span>}
            </div>
          ))}
      </div>
    </div>
  );
}

function OutputLog({ entries, onOpenSql }: { entries: OutputEntry[]; onOpenSql: (sql: string) => void }) {
  const end = useRef<HTMLDivElement>(null);
  useEffect(() => end.current?.scrollIntoView({ block: 'end' }), [entries.length]);
  if (!entries.length) return <div className="dbc-empty"><span>{t('Aucune sortie')}</span></div>;
  return (
    <div className="dbc-output mono">
      {entries.map((e) => (
        <div key={e.id} className={`dbc-out ${e.kind}`}>
          <span className="dbc-out-time">{e.time.toLocaleTimeString(locale())}</span>
          <span className="dbc-out-icon">
            {e.kind === 'error' ? <XCircle size={12} /> : e.kind === 'notice' ? <Info size={12} /> : e.kind === 'stmt' ? <CheckCircle2 size={12} /> : <Info size={12} />}
          </span>
          <span className="dbc-out-text" title={e.sql} onDoubleClick={() => e.sql && onOpenSql(e.sql)}>
            {e.text}
          </span>
          {e.summary && <span className="dbc-out-summary">{e.summary}</span>}
        </div>
      ))}
      <div ref={end} />
    </div>
  );
}
