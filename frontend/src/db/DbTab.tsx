// Database tab: explorer on the left, inner tabs (SQL consoles, data editors,
// DDL, table properties, role editor) on the right, like the Database tool
// window of IntelliJ IDEA.
import { KeyboardEvent as ReactKeyboardEvent, MouseEvent as ReactMouseEvent, useCallback, useEffect, useRef, useState } from 'react';
import { ExternalLink, KeyRound, MonitorUp, Plus, Power, RefreshCw, Terminal } from 'lucide-react';
import { api, errorMessage } from '../api';
import { useAsk } from '../components/Ask';
import { ConnectCard } from '../components/ConnectStepper';
import { useTabProgress } from '../components/connectStages';
import { IconButton } from '../components/IconButton';
import SessionBar from '../components/SessionBar';
import { useToast } from '../components/Toasts';
import { useRunAction } from '../components/runAction';
import { useDragResize } from '../components/useDragResize';
import { t } from '../i18n';
import { shortcutLabel } from '../shortcuts';
import { dbapi, RelationKind } from './dbapi';
import Explorer, { DdlTarget, ExplorerHandle, ExplorerState } from './Explorer';
import { capsOf, Dialect, DialectContext, dialectOf, serverLabel } from './dialect';
import { ConsoleState, DbTabSnapshot, handedOff, InnerTab } from './tab-state';
import { useDbConnection } from './useDbConnection';
import { useDbTabMove } from './useDbTabMove';
import { splitterStep } from './splitter';
import InnerTabBar from './InnerTabBar';
import InnerTabPage from './InnerTabPage';
import DbWelcome from './DbWelcome';
import ServerInfoPopover from './ServerInfoPopover';
import './explorer.css';

export interface DbTabProps {
  tabId: string;
  connectionId: string;
  title: string;
  active: boolean;
  onStatus: (tabId: string, status: string) => void;
  /** Opens the command-line client (psql, mysql) on a database of the target, in a terminal tab. */
  onOpenPsql: (db: string) => void;
  /** Reports whether a data editor of the tab has pending changes. */
  onDirty?: (dirty: boolean) => void;
  /**
   * Main window: shown in its own window (the tab keeps its engine
   * connection; its interface moved there through a snapshot).
   */
  detached?: boolean;
  /** Main window: opens the detached window (once the snapshot is saved); false when it failed. */
  onDetach?: () => Promise<boolean>;
  /** Shows the tab in the main window again (closes the detached window). */
  onAttach?: () => void;
  /**
   * Main window: receives the tab's own detach (snapshot and checks first),
   * for the tab menu and a tab dragged out of the window; null when it goes.
   */
  registerDetach?: (detach: (() => void) | null) => void;
  /**
   * Detached window: the tab attaches to its engine tab (DBInfo, no new
   * connection), rebuilt from this snapshot, which it keeps saved.
   */
  window?: { snapshot: DbTabSnapshot | null };
}

let consoleSeq = 0;
// Console IDs are unique across the windows of the application.
const windowSeed = Math.random().toString(36).slice(2, 7);

/** Narrowest explorer; the widest is 70 % of the tab. */
const MIN_EXPLORER = 180;
/** Explorer width change of an arrow key on the splitter. */
const SPLIT_STEP = 16;

export default function DbTab({ tabId, connectionId, title, active, onStatus, onOpenPsql: openCli, onDirty, detached, onDetach, onAttach, registerDetach, window: inWindow }: DbTabProps) {
  const toast = useToast();
  const runAction = useRunAction();
  const ask = useAsk();
  const initial = inWindow?.snapshot ?? null;
  // From a detached window, the command-line client opens in the main window.
  const onOpenPsql = (db: string) =>
    inWindow ? void api.dbOpenCLI(tabId, db).catch((e) => toast('error', t('db.open_cli_on', { cli: capsOf(dialect).cli, db }), errorMessage(e))) : openCli(db);
  const progress = useTabProgress(tabId);
  const [selectedDb, setSelectedDb] = useState<string | null>(initial?.selectedDb ?? null);
  const [tabs, setTabs] = useState<InnerTab[]>(initial?.tabs ?? []);
  const [current, setCurrent] = useState<string | null>(initial?.current ?? null);
  const [width, setWidth] = useState(initial?.width ?? 300);
  const consoleCount = useRef(initial?.consoleCount ?? 0);
  // Body generation: a restored snapshot remounts the explorer and the inner
  // tabs with their restored state.
  const [gen, setGen] = useState(0);
  const explorerInit = useRef<ExplorerState | undefined>(initial?.explorer);
  // Snapshot accessors of the consoles, by console ID.
  const consoleStates = useRef(new Map<string, () => ConsoleState>());
  const explorer = useRef<ExplorerHandle | null>(null);
  const body = useRef<HTMLDivElement>(null);

  // ------------------------------------------------------------ connection
  const conn = useDbConnection({ tabId, connectionId, inWindow: !!inWindow, onStatus });
  const { status, error, server, databases, protocol, service, askService, retry } = conn;

  const dbNames = databases.map((d) => d.name);
  const dialect: Dialect = dialectOf(server?.dialect || protocol);
  const serverName = serverLabel(dialect, server?.version);
  const currentDb = selectedDb || server?.defaultDatabase || dbNames[0] || (dialect === 'postgres' ? 'postgres' : '');

  // ------------------------------------------------------------ inner tabs
  const show = (tab: InnerTab) => {
    setTabs((l) => (l.some((x) => x.id === tab.id) ? l : [...l, tab]));
    setCurrent(tab.id);
  };

  const openConsole = useCallback((db: string, sql?: string) => {
    consoleCount.current += 1;
    consoleSeq += 1;
    const n = consoleCount.current;
    const tab: InnerTab = { id: `console:${n}`, kind: 'console', consoleId: `${tabId}-console-${windowSeed}${consoleSeq}`, n, db, initialSql: sql };
    setTabs((l) => [...l, tab]);
    setCurrent(tab.id);
  }, [tabId]);

  const openData = (db: string, schema: string, table: string, relKind: RelationKind) =>
    show({ id: `data:${db}\u0001${schema}\u0001${table}`, kind: 'data', db, schema, table, relKind });
  const openDdl = (target: DdlTarget) => show({ id: `ddl:${target.db}\u0001${target.kind}\u0001${target.schema}\u0001${target.name}`, kind: 'ddl', target });
  const openProps = (db: string, schema: string, table: string) => show({ id: `props:${db}\u0001${schema}\u0001${table}`, kind: 'props', db, schema, table });
  const openRole = (role: string | null) => show({ id: role === null ? `role-new:${Date.now()}` : `role:${role}`, kind: 'role', role });

  const tabsRef = useRef(tabs);
  tabsRef.current = tabs;

  // Inner tabs with pending changes (data editors).
  const [dirty, setDirty] = useState<Set<string>>(new Set());
  const markDirty = useCallback((id: string, d: boolean) => {
    setDirty((cur) => {
      if (cur.has(id) === d) return cur;
      const next = new Set(cur);
      if (d) next.add(id);
      else next.delete(id);
      return next;
    });
  }, []);
  const onDirtyRef = useRef(onDirty);
  onDirtyRef.current = onDirty;
  const anyDirty = dirty.size > 0;
  // Block body: the callback's result must not become the effect's cleanup.
  useEffect(() => {
    onDirtyRef.current?.(anyDirty);
  }, [anyDirty]);

  const closeTab = async (id: string) => {
    if (dirty.has(id)) {
      const ok = await ask.confirm({
        title: t('db.uncommitted_changes'),
        message: t('db.pending_changes_will_lost'),
        confirmLabel: t('db.discard_changes'),
        danger: true,
      });
      if (!ok) return;
    }
    const l = tabsRef.current;
    const i = l.findIndex((x) => x.id === id);
    if (i < 0) return;
    markDirty(id, false);
    const tab = l[i];
    if (tab.kind === 'console') dbapi.closeConsole(tabId, tab.consoleId).catch(() => {});
    const next = l.filter((x) => x.id !== id);
    tabsRef.current = next;
    setTabs(next);
    setCurrent((c) => (c === id ? next[Math.min(i, next.length - 1)]?.id ?? null : c));
  };

  const updateTab = (id: string, patch: (t: InnerTab) => InnerTab) => setTabs((l) => l.map((x) => (x.id === id ? patch(x) : x)));

  // Close the consoles' connections with the tab.
  useEffect(
    () => () => {
      if (inWindow) return; // given back to the main window
      for (const x of tabsRef.current) if (x.kind === 'console' && !handedOff.has(x.consoleId)) dbapi.closeConsole(tabId, x.consoleId).catch(() => {});
    },
    [tabId],
  );

  // ------------------------------------------------------------ moving between windows
  const { disconnect, detach, reattach } = useDbTabMove({
    tabId,
    connectionId,
    inWindow,
    detached,
    onDetach,
    registerDetach,
    ui: { tabsRef, setTabs, current, setCurrent, selectedDb, setSelectedDb, consoleCount, width, setWidth, explorer, explorerInit, setGen, consoleStates, anyDirty },
    markConnected: conn.markConnected,
    markClosed: conn.markClosed,
  });

  const onRoleSaved = (x: Extract<InnerTab, { kind: 'role' }>, name: string) => {
    explorer.current?.refreshRoles();
    if (x.role === null) {
      // The creation tab becomes the editor of the new role.
      const id = `role:${name}`;
      setTabs((l) => (l.some((y) => y.id === id) ? l.filter((y) => y.id !== x.id) : l.map((y) => (y.id === x.id ? { id, kind: 'role', role: name } : y))));
      setCurrent(id);
    }
  };

  // ------------------------------------------------------------ splitter
  const drag = useDragResize();
  const maxWidth = () => body.current!.getBoundingClientRect().width * 0.7;
  const startSplit = (e: ReactMouseEvent) => {
    const box = body.current!.getBoundingClientRect();
    drag(e, (ev) => setWidth(Math.max(MIN_EXPLORER, Math.min(box.width * 0.7, ev.clientX - box.left))));
  };
  const keySplit = (e: ReactKeyboardEvent) => {
    const step = splitterStep(e, 'vertical');
    if (!step) return;
    e.preventDefault();
    setWidth((w) => Math.max(MIN_EXPLORER, Math.min(maxWidth(), w + step * SPLIT_STEP)));
  };

  const connected = status === 'connected';

  return (
    <DialectContext.Provider value={dialect}>
    <div className="db-tab" style={{ display: active ? 'flex' : 'none' }}>
      <SessionBar
        kind="db"
        status={status}
        protocol={dialect}
        titleText={title}
        title={<ServerInfoPopover title={title} server={server} serverName={serverName} currentDb={currentDb} databases={databases} />}
        center={<InnerTabBar tabs={tabs} current={current} onSelect={setCurrent} onClose={closeTab} />}
      >
        <IconButton icon={<RefreshCw size={14} />} label={t('db.refresh_explorer_shift_f5', { key: shortcutLabel('Shift+F5') })} disabled={!connected || detached} onClick={() => explorer.current?.refreshAll()} />
        <IconButton icon={<Plus size={16} />} label={t('db.new_sql_console_in', { db: currentDb })} disabled={!connected || detached} onClick={() => openConsole(currentDb)} />
        <IconButton icon={<Terminal size={14} />} label={t('db.open_cli_on', { cli: capsOf(dialect).cli, db: currentDb || '—' })} disabled={!connected || detached} onClick={() => onOpenPsql(currentDb)} />
        {inWindow || detached ? (
          <IconButton icon={<MonitorUp size={16} />} label={t('rdp.reattach')} onClick={inWindow ? reattach : onAttach} />
        ) : (
          onDetach && <IconButton icon={<ExternalLink size={16} />} label={t('common.detach')} disabled={!connected} onClick={detach} />
        )}
        <IconButton icon={<Power size={16} />} label={t('rdp.disconnect')} danger disabled={!connected} onClick={disconnect} />
      </SessionBar>

      {detached ? (
        <div className="rdp-detached">
          <ExternalLink size={20} />
          <strong>{t('rdp.session_displayed_in_separate')}</strong>
          <span className="muted">{t('db.detached_connection_stays_open')}</span>
          {onAttach && (
            <button className="btn primary" onClick={onAttach}>
              <MonitorUp size={16} /> {t('rdp.reattach_to_tab')}
            </button>
          )}
        </div>
      ) : (
      <div className="db-body" ref={body} key={gen}>
        {/* The connection steps, then the failed step with Retry (the tab only
            closes when it fails to connect). */}
        {status === 'connecting' && <ConnectCard title={title} kind="db" progress={progress} />}
        {status === 'closed' && (
          <ConnectCard title={title} kind="db" progress={progress} error={error || t('db.database_connection_closed')} onRetry={retry}>
            {protocol === 'oracle' && (
              <button
                className="btn small ghost"
                // Saving the name can fail: told, the tab stays as it was.
                onClick={() => runAction(t('db.oracle_change_service'), async () => (await askService(service)) && retry())}
                title={service ? t('db.oracle_service_current', { s: service }) : undefined}
              >
                <KeyRound size={14} /> {t('db.oracle_change_service')}
              </button>
            )}
          </ConnectCard>
        )}
        <div className="db-left" style={{ width }}>
          <Explorer
            tabId={tabId}
            server={server}
            handleRef={explorer}
            onSelectDb={setSelectedDb}
            onDatabases={conn.setDatabases}
            onOpenData={openData}
            onOpenProperties={openProps}
            onOpenDdl={openDdl}
            onOpenConsole={openConsole}
            onOpenPsql={onOpenPsql}
            onOpenRole={openRole}
            initialState={explorerInit.current}
          />
        </div>
        <div
          className="db-splitter"
          role="separator"
          aria-orientation="vertical"
          aria-label={t('db.resize_explorer')}
          aria-valuenow={Math.round(width)}
          aria-valuemin={MIN_EXPLORER}
          aria-valuemax={body.current ? Math.round(maxWidth()) : undefined}
          tabIndex={0}
          onMouseDown={startSplit}
          onKeyDown={keySplit}
        />
        <div className="db-right">
          <div className="db-pages">
            {tabs.length === 0 && <DbWelcome connected={connected} db={currentDb} onNewConsole={() => openConsole(currentDb)} />}
            {tabs.map((x) => (
              <InnerTabPage
                key={x.id}
                tabId={tabId}
                tab={x}
                shown={current === x.id}
                active={active && current === x.id}
                dbNames={dbNames}
                roleDb={server?.defaultDatabase || currentDb}
                consoleStates={consoleStates.current}
                updateTab={updateTab}
                markDirty={markDirty}
                onOpenConsole={openConsole}
                onOpenData={openData}
                onOpenDdl={openDdl}
                onRoleSaved={onRoleSaved}
              />
            ))}
          </div>
        </div>
      </div>
      )}
    </div>
    </DialectContext.Provider>
  );
}
