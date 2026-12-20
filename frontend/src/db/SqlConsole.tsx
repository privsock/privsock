import { KeyboardEvent, MouseEvent as ReactMouseEvent, useCallback, useEffect, useRef, useState } from 'react';
import { errorMessage } from '../api';
import { useAsk } from '../components/Ask';
import { useToast } from '../components/Toasts';
import { useDragResize } from '../components/useDragResize';
import { t } from '../i18n';
import { shortcutLabel } from '../shortcuts';
import { dbapi, QueryResult } from './dbapi';
import type { EditorCommands } from './console-editor';
import { ConsoleState, handedOff, TxStatus } from './tab-state';
import type { HistoryEntry } from './console-history';
import ConsoleResults, { defaultTab, fmtMs, OutputEntry, RunResult } from './console-results';
import { charPosToOffset, splitStatements, Statement, statementAt, withDelimiter } from './console-split';
import ConsoleToolbar from './ConsoleToolbar';
import { capsOf, useDialect } from './dialect';
import { isolateKeys } from './grid-keys';
import { splitterStep } from './splitter';
import { useConsoleEditor } from './useConsoleEditor';
import { useConsoleTx } from './useConsoleTx';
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

/** Height of the editor, in percent of the console's body. */
const SPLIT_MIN = 12;
const SPLIT_MAX = 85;
const clampSplit = (v: number) => Math.min(SPLIT_MAX, Math.max(SPLIT_MIN, v));

export default function SqlConsole({ tabId, consoleId, db, databases, onDbChange, initialSql, initialAutoCommit, initialTx, stateRef, active }: SqlConsoleProps) {
  const toast = useToast();
  const ask = useAsk();
  const drag = useDragResize();
  const host = useRef<HTMLDivElement>(null);
  const body = useRef<HTMLDivElement>(null);
  const [split, setSplit] = useState(45);
  const [running, setRunning] = useState(false);
  const [elapsed, setElapsed] = useState(0);
  const [lastMs, setLastMs] = useState<number | null>(null);
  const [result, setResult] = useState<RunResult | null>(null);
  const [tab, setTab] = useState('output');
  const [output, setOutput] = useState<OutputEntry[]>([]);
  const [history, setHistory] = useState<HistoryEntry[]>([]);
  const [analyze, setAnalyze] = useState(false);
  const runningRef = useRef(false);

  const log = useCallback((entries: Omit<OutputEntry, 'id' | 'time'>[]) => {
    const time = new Date();
    setOutput((o) => [...o, ...entries.map((e) => ({ ...e, id: outputId++, time }))].slice(-2000));
  }, []);

  const tx = useConsoleTx(tabId, consoleId, log, initialAutoCommit, initialTx);
  const { autoCommit, txStatus, setTx } = tx;

  // ------------------------------------------------------------ editor
  const cmds = useRef<EditorCommands>({ run: () => {}, runAll: () => {}, explain: () => {} });
  const dialect = useDialect();
  const splitSql = (text: string) => splitStatements(text, dialect);
  const { view, cm } = useConsoleEditor({ host, initialSql, cmds, dialect, active, tabId, db });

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

  // The console's connection closes with it, unless the console moved to
  // another window (detached tab, or back to the main window).
  useEffect(
    () => () => {
      if (!handedOff.has(consoleId)) dbapi.closeConsole(tabId, consoleId).catch(() => {});
    },
    [tabId, consoleId],
  );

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
    if (!capsOf(dialect).explainAnalyze) {
      // Oracle: EXPLAIN PLAN stores the plan, DBMS_XPLAN formats it.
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
    drag(e, (ev) => setSplit(clampSplit(((ev.clientY - box.top) / box.height) * 100)), 'resizing-row');
  };

  const keySplit = (e: KeyboardEvent) => {
    const step = splitterStep(e, 'horizontal');
    if (!step) return;
    e.preventDefault();
    setSplit((v) => clampSplit(v + step * 5));
  };

  return (
    <div className="dbc" onKeyDown={isolateKeys}>
      <ConsoleToolbar
        running={running}
        onRun={runCurrent}
        onRunAll={runAll}
        onExplain={explain}
        onCancel={cancel}
        analyze={analyze}
        onAnalyze={setAnalyze}
        tx={tx}
        elapsed={elapsed}
        lastMs={lastMs}
        history={history}
        onPickHistory={insertSql}
        db={db}
        databases={databases}
        onDbChange={onDbChange}
      />
      <div className="dbc-body" ref={body}>
        <div className="dbc-editor" style={{ height: `${split}%` }} ref={host} />
        <div
          className="dbc-hsplit"
          role="separator"
          aria-orientation="horizontal"
          aria-label={t('db.resize_editor')}
          aria-valuenow={Math.round(split)}
          aria-valuemin={SPLIT_MIN}
          aria-valuemax={SPLIT_MAX}
          tabIndex={0}
          onMouseDown={startSplit}
          onKeyDown={keySplit}
        />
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
