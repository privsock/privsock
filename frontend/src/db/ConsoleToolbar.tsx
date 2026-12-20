// Toolbar of a SQL console: run / script / EXPLAIN, cancel, transaction mode,
// timing, history and the database.
import { Check, Database, ListTree, Loader2, Play, PlayCircle, Square, Undo2 } from 'lucide-react';
import { IconButton } from '../components/IconButton';
import { t } from '../i18n';
import { shortcutLabel } from '../shortcuts';
import HistoryButton, { HistoryEntry } from './console-history';
import { fmtMs } from './console-results';
import { capsOf, useDialect } from './dialect';
import type { ConsoleTx } from './useConsoleTx';

export interface ConsoleToolbarProps {
  running: boolean;
  onRun: () => void;
  onRunAll: () => void;
  onExplain: () => void;
  onCancel: () => void;
  /** EXPLAIN ANALYZE instead of EXPLAIN. */
  analyze: boolean;
  onAnalyze: (on: boolean) => void;
  tx: ConsoleTx;
  /** Time of the running query, and of the last one. */
  elapsed: number;
  lastMs: number | null;
  history: HistoryEntry[];
  onPickHistory: (sql: string) => void;
  db: string;
  databases: string[];
  onDbChange: (db: string) => void;
}

export default function ConsoleToolbar(p: ConsoleToolbarProps) {
  const { running, analyze, tx, db } = p;
  const { autoCommit, txStatus, txBusy, inTx, changeMode, endTx } = tx;
  const dialect = useDialect();
  const dbs = p.databases.includes(db) ? p.databases : [db, ...p.databases];
  return (
    <div className="dbc-toolbar">
      <div className="btn-group dbc-run">
        <button className="btn small primary" onClick={p.onRun} disabled={running} title={t('db.execute_selection_or_current_key', { key: shortcutLabel('Mod+Enter') })}>
          <Play size={14} />
          {t('db.execute')}
        </button>
        <IconButton
          small
          icon={<PlayCircle size={14} />}
          label={t('db.execute_entire_script')}
          shortcut={shortcutLabel('Shift+Mod+Enter')}
          onClick={p.onRunAll}
          disabled={running}
        />
        <IconButton
          small
          icon={<ListTree size={14} />}
          label={t('db.execution_plan_current_statement')}
          shortcut={shortcutLabel('Alt+Shift+E')}
          onClick={p.onExplain}
          disabled={running}
        />
        {capsOf(dialect).explainAnalyze && (
          <button
            type="button"
            className={`dbc-analyze ${analyze ? 'on' : ''}`}
            aria-pressed={analyze}
            title={t('db.explain_analyze_actually_executes')}
            onClick={() => p.onAnalyze(!analyze)}
            disabled={running}
          >
            ANALYZE
          </button>
        )}
      </div>
      {running && (
        <button className="btn small dbc-cancel" onClick={p.onCancel} title={t('db.cancel_query')}>
          <Square size={12} />
          {t('common.cancel')}
        </button>
      )}
      <span className="dbc-sep" />
      <div className="segmented dbc-seg">
        <button className={autoCommit ? 'on' : ''} onClick={() => changeMode(true)} disabled={inTx || running} title={inTx ? t('db.commit_or_roll_back') : undefined}>
          {t('db.auto_commit')}
        </button>
        <button className={!autoCommit ? 'on' : ''} onClick={() => changeMode(false)} disabled={running}>
          {t('db.manual')}
        </button>
      </div>
      {!autoCommit && (
        <>
          <button className="btn small" onClick={() => endTx(true)} disabled={txBusy || running || !inTx} title="COMMIT">
            <Check size={14} />
            {t('db.commit')}
          </button>
          <button className="btn small" onClick={() => endTx(false)} disabled={txBusy || running || !inTx} title="ROLLBACK">
            <Undo2 size={14} />
            {t('db.rollback')}
          </button>
          {txStatus === 'transaction' && <span className="dbc-badge warn">{t('db.transaction_open')}</span>}
          {txStatus === 'failed' && <span className="dbc-badge danger">{t('db.transaction_failed')}</span>}
        </>
      )}
      <span className="spacer" />
      <span className="dbc-time">
        {running ? (
          <>
            <Loader2 size={12} className="spin" />
            {fmtMs(p.elapsed)}
          </>
        ) : p.lastMs !== null ? (
          fmtMs(p.lastMs)
        ) : null}
      </span>
      <HistoryButton entries={p.history} onPick={p.onPickHistory} />
      <label className="dbc-db" title={t('common.database')}>
        <Database size={14} />
        <select value={db} onChange={(e) => p.onDbChange(e.target.value)} disabled={running || inTx}>
          {dbs.map((d) => (
            <option key={d} value={d}>
              {d}
            </option>
          ))}
        </select>
      </label>
    </div>
  );
}
