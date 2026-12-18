import { MouseEvent as ReactMouseEvent, useCallback, useEffect, useRef, useState } from 'react';
import { Check, Database, ListTree, Loader2, Play, PlayCircle, Square, Undo2 } from 'lucide-react';
import type { EditorView } from '@codemirror/view';
import { errorMessage } from '../api';
import { useAsk } from '../components/Ask';
import { IconButton } from '../components/IconButton';
import { useToast } from '../components/Toasts';
import { useDragResize } from '../components/useDragResize';
import { t } from '../i18n';
import { shortcutLabel } from '../shortcuts';
import { dbapi, QueryResult } from './dbapi';
import type { EditorCommands } from './console-editor';
import type { Completion } from './dbapi';
import { ConsoleState, handedOff, TxStatus } from './tab-state';

// CodeMirror is loaded on demand (own chunk).
type CM = typeof import('./console-editor');
import HistoryButton, { HistoryEntry } from './console-history';
import ConsoleResults, { defaultTab, fmtMs, OutputEntry, RunResult, setMessage } from './console-results';
import { charPosToOffset, splitStatements, Statement, statementAt, withDelimiter } from './console-split';
import { useDialect } from './dialect';
import { isolateKeys } from './grid-keys';
import './console.css';

export interface SqlConsoleProps {
  tabId: string;
  /** Identifies the console's own connection (session state, transactions). */
  consoleId: string;
  /** Database the console runs in, and the databases it can switch to. */
  db: string;
  databases: string[];
  onDbChange: (db: string) => void;
  /** Text put in the editor when the console opens (e.g. a generated SELECT). */
  initialSql?: string;
  /** Transaction mode and state of the console's connection (a console coming from another window). */
  initialAutoCommit?: boolean;
  initialTx?: TxStatus;
  /** Registers what a snapshot of the tab needs (null when the console goes away). */
  stateRef?: (get: (() => ConsoleState) | null) => void;
  active: boolean;
}


let outputId = 1;

/** Table of a simple SELECT, for "Copy as INSERT". */
function guessTable(sql: string): string | undefined {
  const m = /^\s*select\b[\s\S]*?\bfrom\s+((?:"(?:[^"]|"")+"|[\w$]+)(?:\.(?:"(?:[^"]|"")+"|[\w$]+))?)/i.exec(sql);
  return m ? m[1] : undefined;
}

const firstLine = (s: string) => {
  const l = s.trim().split('\n')[0];
  return l.length > 160 ? l.slice(0, 160) + '…' : l;
};

export default function SqlConsole({ tabId, consoleId, db, databases, onDbChange, initialSql, initialAutoCommit, initialTx, stateRef, active }: SqlConsoleProps) {
  const toast = useToast();
  const ask = useAsk();
  const drag = useDragResize();
  const host = useRef<HTMLDivElement>(null);
  const body = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const [split, setSplit] = useState(45);
  const [running, setRunning] = useState(false);
  const [elapsed, setElapsed] = useState(0);
  const [lastMs, setLastMs] = useState<number | null>(null);
  const [result, setResult] = useState<RunResult | null>(null);
  const [tab, setTab] = useState('output');
  const [output, setOutput] = useState<OutputEntry[]>([]);
  const [history, setHistory] = useState<HistoryEntry[]>([]);
  const [autoCommit, setAuto] = useState(initialAutoCommit ?? true);
  const [txStatus, setTx] = useState<QueryResult['txStatus']>(initialTx ?? '');
  const [analyze, setAnalyze] = useState(false);
  const [txBusy, setTxBusy] = useState(false);
  const runningRef = useRef(false);
  const txRef = useRef({ autoCommit, txStatus });
  txRef.current = { autoCommit, txStatus };
  const stateRefRef = useRef(stateRef);
  stateRefRef.current = stateRef;
  useEffect(() => {
    const register = stateRefRef.current;
    register?.(() => ({
      sql: view.current ? view.current.state.doc.toString() : initialSql || '',
      autoCommit: txRef.current.autoCommit,
      txStatus: txRef.current.txStatus,
      running: runningRef.current,
    }));
    return () => register?.(null);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  const log = useCallback((entries: Omit<OutputEntry, 'id' | 'time'>[]) => {
    const time = new Date();
    setOutput((o) => [...o, ...entries.map((e) => ({ ...e, id: outputId++, time }))].slice(-2000));
  }, []);

  // ------------------------------------------------------------ editor
  const cmds = useRef<EditorCommands>({ run: () => {}, runAll: () => {}, explain: () => {} });
  const dialect = useDialect();
  const dialectRef = useRef(dialect);
  dialectRef.current = dialect;
  const splitSql = (text: string) => splitStatements(text, dialect);
  const cm = useRef<CM | null>(null);
  const completion = useRef<Completion | null>(null);
  const activeRef = useRef(active);
  activeRef.current = active;
  useEffect(() => {
    let alive = true;
    let v: EditorView | null = null;
    import('./console-editor')
      .then((m) => {
        if (!alive || !host.current) return;
        cm.current = m;
        v = m.createEditor(host.current, initialSql || '', cmds, dialectRef.current);
        view.current = v;
        if (initialSql) v.dispatch({ selection: { anchor: v.state.doc.length } });
        if (completion.current) m.setCompletion(v, completion.current);
        if (activeRef.current) v.focus();
      })
      .catch((e) => toast('error', t('db.unable_to_load_editor'), errorMessage(e)));
    return () => {
      alive = false;
      v?.destroy();
      view.current = null;
    };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  // The console's connection closes with it, unless the console moved to
  // another window (detached tab, or back to the main window).
  useEffect(
    () => () => {
      if (!handedOff.has(consoleId)) dbapi.closeConsole(tabId, consoleId).catch(() => {});
    },
    [tabId, consoleId],
  );

  useEffect(() => {
    if (!active) return;
    const id = requestAnimationFrame(() => view.current?.focus());
    return () => cancelAnimationFrame(id);
  }, [active]);

  // Completion metadata of the current database.
  useEffect(() => {
    let alive = true;
    dbapi
      .completion(tabId, db)
      .then((c) => {
        if (!alive) return;
        completion.current = c;
        if (view.current && cm.current) cm.current.setCompletion(view.current, c);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [tabId, db]);

  // Elapsed time while running.
  useEffect(() => {
    if (!running) return;
    const start = performance.now();
    setElapsed(0);
    const id = setInterval(() => setElapsed(performance.now() - start), 100);
    return () => clearInterval(id);
  }, [running]);

  // ------------------------------------------------------------ execution
  const execute = async (text: string, base: number, opts: { prefix?: string; suffix?: string; statements?: Statement[]; historyText?: string } = {}) => {
    const v = view.current;
    const m = cm.current;
    if (!v || !m || runningRef.current) return;
    if (!text.trim()) {
      toast('info', t('db.no_query_to_execute'));
      return;
    }
    const prefix = opts.prefix || '';
    const sqlText = prefix + text + (opts.suffix || '');
    runningRef.current = true;
    setRunning(true);
    // The statement in the editor (a DELIMITER block statement is sent with
    // text the editor does not have there: the mark stays within the document).
    const mark = { from: Math.max(0, base), to: Math.min(v.state.doc.length, base + text.length) };
    v.dispatch({ effects: [m.setErrorMark.of(null), m.setExecMark.of(mark)] });
    const t0 = performance.now();
    let r: QueryResult;
    try {
      r = await dbapi.query(tabId, consoleId, db, sqlText);
    } catch (e) {
      r = { sets: [], notices: [], txStatus, error: { message: errorMessage(e), detail: '', hint: '', code: '', position: 0 } };
    }
    const ms = performance.now() - t0;
    runningRef.current = false;
    setRunning(false);
    setLastMs(ms);
    const sets = r.sets || [];

    // Error position: 1-based character position in the executed text. Text
    // typed meanwhile moved the statement: the execution mark followed it (an
    // edit inside it leaves no reliable position).
    let errorOffset = -1;
    if (r.error && r.error.position > 0 && view.current) {
      const off = charPosToOffset(sqlText, r.error.position) - prefix.length;
      const ran = m.execRange(view.current);
      const shift = !ran ? 0 : ran.to - ran.from === mark.to - mark.from ? ran.from - mark.from : null;
      if (shift !== null && off >= 0 && off <= text.length) errorOffset = base + shift + off;
    }
    const run: RunResult = { id: outputId++, sets, error: r.error, errorOffset, table: guessTable(text) };
    setResult(run);
    setTab(defaultTab(run));
    if (r.txStatus) setTx(r.txStatus);
    if (view.current) {
      view.current.dispatch({ effects: m.setExecMark.of(null) });
      if (errorOffset >= 0) m.markError(view.current, errorOffset);
    }

    // Output: statements, notices, error.
    const stmts = opts.statements;
    const entries: Omit<OutputEntry, 'id' | 'time'>[] = [];
    sets.forEach((s, i) => {
      const stmtSql = stmts && stmts.length >= sets.length ? stmts[i]?.text : sets.length === 1 ? prefix + text : undefined;
      const rows = (s.columns?.length || 0) > 0 ? t('db.rows', { n: s.rows?.length || 0 }) + (s.truncated ? '+' : '') : t('db.rows_affected', { n: s.rowsAffected });
      entries.push({ kind: 'stmt', text: stmtSql ? firstLine(stmtSql) : s.command, sql: stmtSql, summary: `${s.command} · ${rows} · ${fmtMs(s.durationMs)}` });
    });
    for (const n of r.notices || []) entries.push({ kind: 'notice', text: n });
    if (r.error) {
      const failed = stmts && stmts[sets.length] ? stmts[sets.length].text : !stmts ? sqlText : undefined;
      entries.push({ kind: 'error', text: `${r.error.code ? `[${r.error.code}] ` : ''}${r.error.message}`, sql: failed, summary: failed ? firstLine(failed) : undefined });
    }
    if (sets.length > 1 || (!sets.length && !r.error)) entries.push({ kind: 'info', text: t('db.completed_in', { d: fmtMs(ms) }) });
    log(entries);

    const hist = (opts.historyText ?? text).trim();
    setHistory((h) => [{ sql: hist, time: new Date(), db, ok: !r.error, durationMs: ms }, ...h.filter((x) => x.sql !== hist)].slice(0, 300));
  };

  /** Selection, or the statement under the cursor. */
  const current = (): { text: string; base: number } | null => {
    const v = view.current;
    if (!v) return null;
    const sel = v.state.selection.main;
    if (!sel.empty) return { text: v.state.sliceDoc(sel.from, sel.to), base: sel.from };
    const st = statementAt(splitSql(v.state.doc.toString()), sel.head);
    if (!st) return null;
    // MySQL routine body of a DELIMITER block: sent with its delimiter.
    const w = withDelimiter(st);
    return { text: w.text, base: st.from - w.prefix };
  };

  const runCurrent = () => {
    const c = current();
    if (!c) return toast('info', t('db.no_query_to_execute'));
    const stmts = splitSql(c.text);
    execute(c.text, c.base, { statements: stmts.length > 1 ? stmts : undefined });
  };

  const runAll = () => {
    const v = view.current;
    if (!v) return;
    const text = v.state.doc.toString();
    execute(text, 0, { statements: splitSql(text) });
  };

  const explain = async () => {
    const c = current();
    if (!c || !c.text.trim()) return toast('info', t('db.no_query_to_execute'));
    // Only the first statement: EXPLAIN takes one.
    const st = splitSql(c.text)[0];
    const text = st ? st.text : c.text;
    const base = st ? c.base + st.from : c.base;
    if (dialect === 'oracle') {
      // EXPLAIN PLAN stores the plan, DBMS_XPLAN formats it.
      const prefix = 'EXPLAIN PLAN FOR ';
      const suffix = ';\nSELECT plan_table_output AS "PLAN" FROM TABLE(DBMS_XPLAN.DISPLAY())';
      execute(text, base, { prefix, suffix, historyText: prefix + text });
      return;
    }
    if (analyze && /^\s*(insert|update|delete|merge|create|drop|alter|truncate)\b/i.test(text)) {
      const ok = await ask.confirm({
        title: t('db.explain_analyze'),
        message: t('db.explain_analyze_actually_executes_statement'),
        confirmLabel: t('db.execute'),
        danger: true,
      });
      if (!ok) return;
    }
    const prefix = analyze ? (dialect === 'mysql' ? 'EXPLAIN ANALYZE ' : 'EXPLAIN (ANALYZE, BUFFERS) ') : 'EXPLAIN ';
    execute(text, base, { prefix, historyText: prefix + text });
  };

  cmds.current = { run: runCurrent, runAll, explain };

  const cancel = async () => {
    try {
      await dbapi.cancel(tabId, consoleId);
      log([{ kind: 'info', text: t('db.cancellation_requested') }]);
    } catch (e) {
      toast('error', t('db.cannot_cancel_query'), errorMessage(e));
    }
  };

  // ------------------------------------------------------------ transactions
  const changeMode = async (auto: boolean) => {
    if (auto === autoCommit) return;
    try {
      await dbapi.setAutoCommit(tabId, consoleId, auto);
      setAuto(auto);
      setTx(auto ? '' : 'idle');
      log([{ kind: 'info', text: auto ? t('db.auto_commit_mode') : t('db.manual_transaction_mode') }]);
    } catch (e) {
      toast('error', t('db.unable_to_change_mode'), errorMessage(e));
    }
  };

  const endTx = async (commit: boolean) => {
    setTxBusy(true);
    try {
      const r = commit ? await dbapi.commit(tabId, consoleId) : await dbapi.rollback(tabId, consoleId);
      if (r.txStatus) setTx(r.txStatus);
      if (r.error) {
        log([{ kind: 'error', text: r.error.message }]);
        toast('error', commit ? t('db.commit_failed') : t('db.rollback_failed'), r.error.message);
      } else {
        log([{ kind: 'stmt', text: commit ? 'COMMIT' : 'ROLLBACK', summary: r.sets?.[0] ? setMessage(r.sets[0]) : undefined }]);
      }
    } catch (e) {
      toast('error', commit ? t('db.commit_failed') : t('db.rollback_failed'), errorMessage(e));
    } finally {
      setTxBusy(false);
    }
  };

  // ------------------------------------------------------------ editor helpers
  const insertSql = (sqlText: string) => {
    const v = view.current;
    if (!v) return;
    const sel = v.state.selection.main;
    const before = sel.from > 0 && v.state.sliceDoc(sel.from - 1, sel.from) !== '\n' ? '\n' : '';
    const ins = before + sqlText;
    v.dispatch({ changes: { from: sel.from, to: sel.to, insert: ins }, selection: { anchor: sel.from + ins.length }, scrollIntoView: true });
    v.focus();
  };

  const gotoError = () => {
    if (view.current && cm.current && result && result.errorOffset >= 0) {
      cm.current.markError(view.current, result.errorOffset);
      view.current.focus();
    }
  };

  const startSplit = (e: ReactMouseEvent) => {
    const box = body.current?.getBoundingClientRect();
    if (!box) return;
    drag(e, (ev) => setSplit(Math.min(85, Math.max(12, ((ev.clientY - box.top) / box.height) * 100))), 'resizing-row');
  };

  const dbs = databases.includes(db) ? databases : [db, ...databases];
  const inTx = txStatus === 'transaction' || txStatus === 'failed';

  return (
    <div className="dbc" onKeyDown={isolateKeys}>
      <div className="dbc-toolbar">
        <div className="btn-group dbc-run">
          <button className="btn small primary" onClick={runCurrent} disabled={running} title={t('db.execute_selection_or_current_key', { key: shortcutLabel('Mod+Enter') })}>
            <Play size={14} />
            {t('db.execute')}
          </button>
          <IconButton
            small
            icon={<PlayCircle size={14} />}
            label={t('db.execute_entire_script')}
            shortcut={shortcutLabel('Shift+Mod+Enter')}
            onClick={runAll}
            disabled={running}
          />
          <IconButton
            small
            icon={<ListTree size={14} />}
            label={t('db.execution_plan_current_statement')}
            shortcut={shortcutLabel('Alt+Shift+E')}
            onClick={explain}
            disabled={running}
          />
          {dialect !== 'oracle' && (
            <button
              type="button"
              className={`dbc-analyze ${analyze ? 'on' : ''}`}
              aria-pressed={analyze}
              title={t('db.explain_analyze_actually_executes')}
              onClick={() => setAnalyze((a) => !a)}
              disabled={running}
            >
              ANALYZE
            </button>
          )}
        </div>
        {running && (
          <button className="btn small dbc-cancel" onClick={cancel} title={t('db.cancel_query')}>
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
              {fmtMs(elapsed)}
            </>
          ) : lastMs !== null ? (
            fmtMs(lastMs)
          ) : null}
        </span>
        <HistoryButton entries={history} onPick={insertSql} />
        <label className="dbc-db" title={t('common.database')}>
          <Database size={14} />
          <select value={db} onChange={(e) => onDbChange(e.target.value)} disabled={running || inTx}>
            {dbs.map((d) => (
              <option key={d} value={d}>
                {d}
              </option>
            ))}
          </select>
        </label>
      </div>
      <div className="dbc-body" ref={body}>
        <div className="dbc-editor" style={{ height: `${split}%` }} ref={host} />
        <div className="dbc-hsplit" onMouseDown={startSplit} />
        <div className="dbc-bottom">
          <ConsoleResults
            result={result}
            output={output}
            tab={tab}
            onTab={setTab}
            running={running}
            elapsed={elapsed}
            onGotoError={gotoError}
            onClearOutput={() => setOutput([])}
            onOpenSql={insertSql}
            emptyHint={t('db.executes_current_statement_entire', { run: shortcutLabel('Mod+Enter'), all: shortcutLabel('Shift+Mod+Enter') })}
          />
        </div>
      </div>
    </div>
  );
}
