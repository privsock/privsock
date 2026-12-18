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
  const nf = (n: number, digits: number) => n.toLocaleString(locale(), { maximumFractionDigits: digits });
  if (ms < 1) return t('db.duration_ms', { n: nf(ms, 2) });
  if (Math.round(ms) < 1000) return t('db.duration_ms', { n: nf(Math.round(ms), 0) });
  // Rounded first, so that 59.999 s is not shown as "60 s", nor 119.5 s as "1 min 60 s".
  const cs = Math.round(ms / 10);
  if (cs < 6000) return t('db.duration_s', { n: nf(cs / 100, 2) });
  const s = Math.round(ms / 1000);
  return t('db.duration_min_s', { m: Math.floor(s / 60), s: s % 60 });
}

/** "UPDATE 3 — 12 ms" */
export const setMessage = (s: ResultSet) => `${s.command || t('db.command_ok')} — ${fmtMs(s.durationMs)}`;

const hasGrid = (s: ResultSet) => (s.columns?.length || 0) > 0;
const isPlan = (s: ResultSet) => s.columns?.length === 1 && s.columns[0].name === 'QUERY PLAN';

/** Keys of the result tabs of a run, in display order. */
export function resultTabs(r: RunResult | null): { key: string; label: string; count?: number }[] {
  const tabs: { key: string; label: string; count?: number }[] = [];
  if (!r) return tabs;
  if (r.error) tabs.push({ key: 'error', label: t('common.error') });
  let n = 0;
  r.sets.forEach((s, i) => {
    if (hasGrid(s)) tabs.push({ key: `set-${i}`, label: isPlan(s) ? t('db.plan') : t('db.result', { n: ++n }), count: s.rows?.length || 0 });
  });
  if (r.sets.some((s) => !hasGrid(s))) tabs.push({ key: 'messages', label: t('db.messages') });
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
            <b>{t('db.detail')}</b>
            <span>{e.detail}</span>
          </div>
        )}
        {e.hint && (
          <div className="dbc-error-row">
            <b>{t('db.hint')}</b>
            <span>{e.hint}</span>
          </div>
        )}
        <div className="dbc-error-meta">
          {e.code && <span>SQLSTATE {e.code}</span>}
          {e.position > 0 && <span>{t('db.position', { n: e.position })}</span>}
          {result.errorOffset >= 0 && (
            <button className="link-btn" onClick={onGotoError}>
              {t("db.go_to_error")}
            </button>
          )}
        </div>
        {result.sets.length > 0 && <div className="hint">{t('db.statements_executed_before_error', { n: result.sets.length })}</div>}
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
          {t('db.output')}
          {output.length > 0 && <span className="dbc-rcount">{nf(output.length)}</span>}
        </button>
        <span className="spacer" />
        {current === 'output' && output.length > 0 && (
          <button className="icon-btn small" title={t('db.clear_output')} onClick={onClearOutput}>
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
              <span>{t('db.executing')}</span>
            </div>
          ) : (
            <div className="dbc-empty">
              <Play size={18} />
              <span>{t('db.execute_query_to_see')}</span>
              {emptyHint && <span className="dbc-empty-hint">{emptyHint}</span>}
            </div>
          ))}
      </div>
    </div>
  );
}

function OutputLog({ entries, onOpenSql }: { entries: OutputEntry[]; onOpenSql: (sql: string) => void }) {
  const end = useRef<HTMLDivElement>(null);
  // The last entry, not the count: the log keeps its last 2000 entries.
  const lastId = entries[entries.length - 1]?.id;
  useEffect(() => end.current?.scrollIntoView({ block: 'end' }), [lastId]);
  if (!entries.length) return <div className="dbc-empty"><span>{t('db.no_output')}</span></div>;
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
