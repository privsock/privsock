// Database tab: explorer on the left, inner tabs (SQL consoles, data editors,
// DDL, table properties, role editor) on the right, like the Database tool
// window of IntelliJ IDEA.
import { KeyboardEvent as ReactKeyboardEvent, MouseEvent as ReactMouseEvent, useCallback, useEffect, useRef, useState } from 'react';
import { ChevronDown, ExternalLink, FileCode, KeyRound, MonitorUp, Plus, Power, RefreshCw, SquareTerminal, Table2, TableProperties, Terminal, User, X } from 'lucide-react';
import { api, errorMessage } from '../api';
import { useAsk } from '../components/Ask';
import { ConnectCard } from '../components/ConnectStepper';
import { connectStages, useTabProgress } from '../components/connectStages';
import { IconButton } from '../components/IconButton';
import { PopoverButton } from '../components/Popover';
import SessionBar from '../components/SessionBar';
import { useToast } from '../components/Toasts';
import { useRunAction } from '../components/runAction';
import { useDragResize } from '../components/useDragResize';
import { t } from '../i18n';
import { shortcutLabel } from '../shortcuts';
import { Database, dbapi, RelationKind, ServerInfo } from './dbapi';
import Explorer, { DdlTarget, ExplorerHandle, ExplorerState } from './Explorer';
import SqlConsole from './SqlConsole';
import DataEditor from './DataEditor';
import RoleEditor, { RoleEditorProps } from './RoleEditor';
import AccountEditor from './AccountEditor';
import { DdlView, PropertiesView } from './explorer-views';
import { formatSize } from './explorer-model';
import { cliName, Dialect, DialectContext, dialectOf, serverLabel } from './dialect';
import { ConsoleState, dataTabHint, DbTabSnapshot, handedOff, InnerTab, parseSnapshot, withoutTransactions } from './tab-state';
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

type Status = 'connecting' | 'connected' | 'closed';

let consoleSeq = 0;
// Console IDs are unique across the windows of the application.
const windowSeed = Math.random().toString(36).slice(2, 7);

export default function DbTab({ tabId, connectionId, title, active, onStatus, onOpenPsql: openCli, onDirty, detached, onDetach, onAttach, registerDetach, window: inWindow }: DbTabProps) {
  const toast = useToast();
  const runAction = useRunAction();
  const initial = inWindow?.snapshot ?? null;
  // From a detached window, the command-line client opens in the main window.
  const onOpenPsql = (db: string) =>
    inWindow ? void api.dbOpenCLI(tabId, db).catch((e) => toast('error', t('db.open_cli_on', { cli: cliName(dialect), db }), errorMessage(e))) : openCli(db);
  const [status, setStatus] = useState<Status>('connecting');
  const progress = useTabProgress(tabId);
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  const [server, setServer] = useState<ServerInfo | null>(null);
  const [databases, setDatabases] = useState<Database[]>([]);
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
  useEffect(() => {
    // The consoles of the snapshot are this window's now.
    for (const x of initial?.tabs ?? []) if (x.kind === 'console') handedOff.delete(x.consoleId);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
  const explorer = useRef<ExplorerHandle | null>(null);
  const body = useRef<HTMLDivElement>(null);
  const tabBar = useRef<HTMLDivElement>(null);

  // ------------------------------------------------------------ connection
  const ask = useAsk();
  const [protocol, setProtocol] = useState('');
  const [service, setService] = useState('');

  /** Asks for the Oracle service name and remembers it; false when canceled. */
  const askService = async (initial: string): Promise<boolean> => {
    const v = await ask.prompt({ title: t('db.oracle_service_title'), label: t('db.oracle_service_label'), initial, placeholder: 'FREEPDB1', confirmLabel: t('db.connect') });
    const name = v?.trim();
    if (!name) return false;
    await dbapi.setService(connectionId, name);
    setService(name);
    return true;
  };

  useEffect(() => {
    let cancelled = false;
    setStatus('connecting');
    setError('');
    onStatus(tabId, 'connecting');
    connectStages.reset({ tabId });
    const fail = (e: unknown) => {
      if (cancelled) return;
      const msg = errorMessage(e);
      connectStages.fail({ tabId }, msg);
      setServer(null);
      setStatus('closed');
      setError(msg);
      onStatus(tabId, 'closed');
    };
    (async () => {
      // Oracle needs a service name, asked the first time.
      const target = await dbapi.target(connectionId).catch(() => ({ protocol: '', service: '' }));
      if (cancelled) return;
      setProtocol(target.protocol);
      setService(target.service);
      // A detached window attaches to the engine tab already connected.
      if (inWindow && attempt === 0) {
        const info = await dbapi.info(tabId);
        if (cancelled) return;
        setServer(info);
        setStatus('connected');
        onStatus(tabId, 'connected');
        return;
      }
      if (target.protocol === 'oracle' && !target.service && !(await askService(''))) {
        fail(t('db.oracle_service_required'));
        return;
      }
      if (cancelled) return;
      const info = await dbapi.open(tabId, connectionId);
      if (cancelled) return;
      setServer(info);
      setStatus('connected');
      onStatus(tabId, 'connected');
    })().catch(fail);
    return () => {
      cancelled = true;
    };
  }, [tabId, connectionId, attempt]);

  // The engine tab closes with the tab of the main window (a detached
  // window gives it back instead).
  useEffect(() => () => void (!inWindow && dbapi.close(tabId)), [tabId]);

  const retry = () => setAttempt((a) => a + 1);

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

  /** Snapshot of the interface (resetTx: the consoles' connections were closed). */
  const takeSnapshot = (resetTx = false): DbTabSnapshot => {
    const inner = tabsRef.current.map((x): InnerTab => {
      if (x.kind !== 'console') return x;
      const st = consoleStates.current.get(x.consoleId)?.();
      return st ? { ...x, initialSql: st.sql, autoCommit: st.autoCommit, txStatus: st.txStatus } : x;
    });
    return {
      v: 1,
      connectionId,
      tabs: resetTx ? withoutTransactions(inner) : inner,
      current,
      selectedDb,
      consoleCount: consoleCount.current,
      width,
      explorer: explorer.current?.state() ?? explorerInit.current,
    };
  };
  const snapshotRef = useRef(takeSnapshot);
  snapshotRef.current = takeSnapshot;

  /** Restores a snapshot: the explorer and the inner tabs are rebuilt with their state. */
  const restore = (snap: DbTabSnapshot, resetTx: boolean) => {
    for (const x of snap.tabs) if (x.kind === 'console') handedOff.delete(x.consoleId);
    const inner = resetTx ? withoutTransactions(snap.tabs) : snap.tabs;
    tabsRef.current = inner;
    setTabs(inner);
    setCurrent(snap.current);
    setSelectedDb(snap.selectedDb);
    consoleCount.current = Math.max(consoleCount.current, snap.consoleCount);
    setWidth(snap.width);
    explorerInit.current = snap.explorer;
    setGen((g) => g + 1);
  };

  const consoleList = () => tabsRef.current.flatMap((x) => (x.kind === 'console' ? [consoleStates.current.get(x.consoleId)?.()] : [])).filter((x): x is ConsoleState => !!x);
  const anyRunning = () => consoleList().some((c) => c.running);
  const anyTransaction = () => consoleList().some((c) => !c.autoCommit && (c.txStatus === 'transaction' || c.txStatus === 'failed'));

  /** Hands the consoles to another window: their connections stay open when they leave this one. */
  const handOff = (snap: DbTabSnapshot) => {
    for (const x of snap.tabs) if (x.kind === 'console') handedOff.add(x.consoleId);
  };
  /** The hand-off failed: the consoles stay in this window. */
  const takeBack = (snap: DbTabSnapshot) => {
    for (const x of snap.tabs) if (x.kind === 'console') handedOff.delete(x.consoleId);
  };

  /** Disconnecting loses pending work: asked first. */
  const confirmDisconnect = async () => {
    if (anyDirty) {
      return ask.confirm({ title: t('db.uncommitted_changes'), message: t('db.pending_changes_will_lost'), confirmLabel: t('db.discard_changes'), danger: true });
    }
    if (anyRunning() || anyTransaction()) {
      return ask.confirm({ title: t('db.disconnect_title'), message: t('db.disconnect_pending_work'), confirmLabel: t('rdp.disconnect'), danger: true });
    }
    return true;
  };

  /** Moving to another window needs no unsaved data and no query in flight. */
  const canMove = () => {
    if (anyDirty) {
      toast('warning', t('db.detach_blocked'), t('db.detach_unsaved_changes'));
      return false;
    }
    if (anyRunning()) {
      toast('warning', t('db.detach_blocked'), t('db.detach_running_query'));
      return false;
    }
    return true;
  };

  // Detached window: going back to the main window (the periodic save stops).
  const leaving = useRef(false);

  // Main window: the snapshot of a disconnect asked while detached.
  const stash = useRef<DbTabSnapshot | null>(null);

  const markClosed = (msg: string) => {
    setServer(null);
    setStatus('closed');
    setError(msg);
    onStatus(tabId, 'closed');
  };

  /** Disconnect: the engine tab and its consoles close, the inner tabs stay (Reconnect opens a new connection). */
  const disconnect = async () => {
    if (inWindow) {
      // The main window disconnects once the tab is back there.
      if (!(await confirmDisconnect())) return;
      const snap = { ...takeSnapshot(true), disconnect: true };
      if (await handBack(snap, t('rdp.disconnect'))) api.sessionAttach(tabId);
      return;
    }
    if (detached) {
      // Shown in the other window: its last saved snapshot comes back.
      if (!(await ask.confirm({ title: t('db.disconnect_title'), message: t('db.disconnect_detached'), confirmLabel: t('rdp.disconnect'), danger: true }))) return;
      stash.current = parseSnapshot(await api.dbTabStateGet(tabId).catch(() => ''));
      dbapi.close(tabId);
      return;
    }
    if (!(await confirmDisconnect())) return;
    const snap = takeSnapshot(true);
    handOff(snap); // closed by the backend with the tab: no close per console
    await dbapi.close(tabId);
    restore(snap, true);
    markClosed(t('db.database_connection_closed'));
  };

  /** Main window: shows the tab in its own window. */
  const detach = async () => {
    if (!onDetach || !canMove()) return;
    const snap = takeSnapshot();
    try {
      await api.dbTabStateSet(tabId, JSON.stringify(snap));
    } catch (e) {
      toast('error', t('common.detach'), errorMessage(e));
      return;
    }
    handOff(snap);
    if (!(await onDetach())) {
      takeBack(snap);
      api.dbTabStateSet(tabId, '').catch((e) => toast('error', t('common.detach'), errorMessage(e)));
      return;
    }
    wasDetached.current = true;
    tabsRef.current = [];
    setTabs([]);
    setCurrent(null);
  };

  const detachRef = useRef(detach);
  detachRef.current = detach;
  // Registered once, through the latest callback of the parent.
  const registerRef = useRef(registerDetach);
  registerRef.current = registerDetach;
  useEffect(() => {
    registerRef.current?.(() => void detachRef.current());
    return () => registerRef.current?.(null);
  }, []);

  /** Detached window: saves the snapshot the main window restores; false (toast) when it failed. */
  const handBack = async (snap: DbTabSnapshot, action: string) => {
    leaving.current = true;
    handOff(snap);
    try {
      await api.dbTabStateSet(tabId, JSON.stringify(snap));
      return true;
    } catch (e) {
      leaving.current = false;
      takeBack(snap);
      toast('error', action, errorMessage(e));
      return false;
    }
  };

  /** Detached window: gives the tab back to the main window. */
  const reattach = async () => {
    if (!canMove()) return;
    if (await handBack(takeSnapshot(), t('rdp.reattach'))) api.sessionAttach(tabId);
  };

  // Main window: the tab comes back (window closed, by the user or the
  // system): its last snapshot is restored on the same engine tab, or the
  // closed banner when the engine tab is gone.
  const wasDetached = useRef(false);
  useEffect(() => {
    if (detached) {
      wasDetached.current = true;
      return;
    }
    if (!wasDetached.current || inWindow) return;
    wasDetached.current = false;
    // Detached again (or closed) meanwhile: the snapshot stays for the next return.
    let cancelled = false;
    (async () => {
      const saved = parseSnapshot(await api.dbTabStateGet(tabId).catch(() => '')) ?? stash.current;
      if (cancelled) return;
      stash.current = null;
      api.dbTabStateSet(tabId, '').catch((e) => toast('error', t('rdp.reattach'), errorMessage(e)));
      if (saved?.disconnect) await dbapi.close(tabId);
      const info = saved?.disconnect ? null : await dbapi.info(tabId).catch(() => null);
      if (cancelled) return;
      if (saved) restore(saved, !info);
      else setGen((g) => g + 1);
      if (info) {
        setServer(info);
        setStatus('connected');
        onStatus(tabId, 'connected');
      } else {
        markClosed(t('db.database_connection_closed'));
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [detached]);

  // Detached window: the snapshot stays saved, so that the tab comes back
  // as it was even when the window is closed by the system.
  useEffect(() => {
    if (!inWindow) return;
    let last = '';
    let warned = false;
    const save = () => {
      if (leaving.current) return;
      const json = JSON.stringify(snapshotRef.current());
      if (json === last) return;
      last = json;
      api
        .dbTabStateSet(tabId, json)
        .then(() => (warned = false))
        .catch((e) => {
          last = ''; // tried again at the next tick
          // Once per failure streak, not every second.
          if (!warned && !leaving.current) toast('warning', t('db.tab_state_save_failed'), errorMessage(e));
          warned = true;
        });
    };
    const id = setInterval(save, 1000);
    window.addEventListener('pagehide', save);
    return () => {
      clearInterval(id);
      window.removeEventListener('pagehide', save);
    };
  }, [tabId]);

  // Keep the current inner tab visible in the bar.
  useEffect(() => {
    if (!current) return;
    tabBar.current?.querySelector<HTMLElement>(`[data-tab="${CSS.escape(current)}"]`)?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
  }, [current, tabs.length]);

  const tabLabel = (x: InnerTab): { label: string; hint?: string } => {
    switch (x.kind) {
      case 'console':
        return { label: t('db.console_2', { n: x.n, db: x.db }) };
      case 'data':
        return { label: x.table, hint: dataTabHint(dialect, x.db, x.schema) };
      case 'ddl':
        return { label: x.target.kind === 'database' || x.target.kind === 'role' || x.target.kind === 'schema' ? x.target.name : x.target.name.replace(/\(.*$/, '()'), hint: t('db.ddl') };
      case 'props':
        return { label: x.table, hint: t('db.properties') };
      case 'role':
        return { label: x.role === null ? t('db.new_role') : x.role, hint: t('db.role') };
    }
  };

  const tabIcon = (x: InnerTab) => {
    switch (x.kind) {
      case 'console':
        return <SquareTerminal size={14} className="db-ico-console" />;
      case 'data':
        return <Table2 size={14} className="db-ico-table" />;
      case 'ddl':
        return <FileCode size={14} className="db-ico-ddl" />;
      case 'props':
        return <TableProperties size={14} className="db-ico-table" />;
      case 'role':
        return <User size={14} className="db-ico-role" />;
    }
  };

  // Keyboard of the inner tabs: arrows / Home / End move, Delete closes.
  const focusInner = (id: string) => {
    setCurrent(id);
    requestAnimationFrame(() => tabBar.current?.querySelector<HTMLElement>(`[data-tab="${CSS.escape(id)}"]`)?.focus());
  };
  const onTabKey = (e: ReactKeyboardEvent, id: string) => {
    if (e.target !== e.currentTarget) return;
    const ids = tabs.map((x) => x.id);
    const i = ids.indexOf(id);
    switch (e.key) {
      case 'ArrowRight':
        focusInner(ids[(i + 1) % ids.length]);
        break;
      case 'ArrowLeft':
        focusInner(ids[(i - 1 + ids.length) % ids.length]);
        break;
      case 'Home':
        focusInner(ids[0]);
        break;
      case 'End':
        focusInner(ids[ids.length - 1]);
        break;
      case 'Delete':
        closeTab(id);
        break;
      default:
        return;
    }
    e.preventDefault();
  };

  // Server information (popover of the title).
  const serverInfo = () =>
    server && (
      <dl className="kv">
        <dt>{t('db.server_version')}</dt>
        <dd>
          {serverName} {server.version}
        </dd>
        <dt>{t('db.current_user')}</dt>
        <dd>
          {server.currentUser}
          {server.superuser && <span className="db-badge warn">{t('db.superuser')}</span>}
        </dd>
        <dt>{t('db.selected_database')}</dt>
        <dd>{currentDb || '—'}</dd>
        <dt>{t('db.default_database')}</dt>
        <dd>{server.defaultDatabase || '—'}</dd>
        <dt>{t('common.databases')}</dt>
        <dd>
          {databases.length ? databases.map((d) => `${d.name}${d.sizeBytes >= 0 ? ` (${formatSize(d.sizeBytes)})` : ''}`).join(', ') : '—'}
        </dd>
      </dl>
    );

  // ------------------------------------------------------------ splitter
  const drag = useDragResize();
  const startSplit = (e: ReactMouseEvent) => {
    const box = body.current!.getBoundingClientRect();
    drag(e, (ev) => setWidth(Math.max(180, Math.min(box.width * 0.7, ev.clientX - box.left))));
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
        title={
          <PopoverButton className="db-title-btn" label={t('db.server_information')} title={title} disabled={!server} content={serverInfo}>
            <span className="db-title-text">{title}</span>
            <ChevronDown size={14} />
          </PopoverButton>
        }
        center={
          <div
            className="db-tabbar"
            role="tablist"
            aria-label={t('db.open_tabs')}
            ref={tabBar}
            onWheel={(e) => {
              if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) e.currentTarget.scrollLeft += e.deltaY;
            }}
          >
            {tabs.map((x) => {
              const { label, hint } = tabLabel(x);
              const on = current === x.id;
              return (
                <div
                  key={x.id}
                  data-tab={x.id}
                  role="tab"
                  aria-selected={on}
                  tabIndex={on ? 0 : -1}
                  className={`db-itab ${on ? 'on' : ''}`}
                  title={hint ? `${label} — ${hint}` : label}
                  onKeyDown={(e) => onTabKey(e, x.id)}
                  onMouseDown={(e) => {
                    if (e.button === 1) {
                      e.preventDefault();
                      closeTab(x.id);
                    } else if (e.button === 0) setCurrent(x.id);
                  }}
                >
                  {tabIcon(x)}
                  <span className="db-itab-label">{label}</span>
                  {hint && <span className="db-itab-hint">{hint}</span>}
                  <button
                    className="db-itab-close"
                    tabIndex={-1}
                    title={t('common.close')}
                    aria-label={t('common.close')}
                    onMouseDown={(e) => e.stopPropagation()}
                    onClick={() => closeTab(x.id)}
                  >
                    <X size={12} />
                  </button>
                </div>
              );
            })}
          </div>
        }
      >
        <IconButton icon={<RefreshCw size={14} />} label={t('db.refresh_explorer_shift_f5', { key: shortcutLabel('Shift+F5') })} disabled={!connected || detached} onClick={() => explorer.current?.refreshAll()} />
        <IconButton icon={<Plus size={16} />} label={t('db.new_sql_console_in', { db: currentDb })} disabled={!connected || detached} onClick={() => openConsole(currentDb)} />
        <IconButton icon={<Terminal size={14} />} label={t('db.open_cli_on', { cli: cliName(dialect), db: currentDb || '—' })} disabled={!connected || detached} onClick={() => onOpenPsql(currentDb)} />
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
            onDatabases={setDatabases}
            onOpenData={openData}
            onOpenProperties={openProps}
            onOpenDdl={openDdl}
            onOpenConsole={openConsole}
            onOpenPsql={onOpenPsql}
            onOpenRole={openRole}
            initialState={explorerInit.current}
          />
        </div>
        <div className="db-splitter" onMouseDown={startSplit} />
        <div className="db-right">
          <div className="db-pages">
            {tabs.length === 0 && (
              <div className="db-welcome">
                <SquareTerminal size={20} />
                <strong>{t('db.no_open_tabs')}</strong>
                <span className="muted">{t('db.double_click_table_to')}</span>
                <button className="btn small primary" disabled={!connected} onClick={() => openConsole(currentDb)}>
                  <SquareTerminal size={14} /> {t('db.new_console_in', { db: currentDb })}
                </button>
                <ul className="db-shortcuts muted">
                  <li><kbd>{shortcutLabel('Enter')}</kbd> {t('db.open_selected_item')}</li>
                  <li><kbd>{shortcutLabel('F4')}</kbd> {t('db.data_or_ddl')}</li>
                  <li><kbd>{shortcutLabel('Mod+Enter')}</kbd> {t('db.new_console_2')}</li>
                  <li><kbd>{shortcutLabel('F5')}</kbd> {t('db.refresh_node')}</li>
                  <li><kbd>{shortcutLabel('F2')}</kbd> {t('db.rename')}</li>
                </ul>
              </div>
            )}
            {tabs.map((x) => {
              const on = active && current === x.id;
              return (
                <div key={x.id} className="db-page" style={{ display: current === x.id ? 'flex' : 'none' }}>
                  {x.kind === 'console' && (
                    <SqlConsole
                      tabId={tabId}
                      consoleId={x.consoleId}
                      db={x.db}
                      databases={dbNames.includes(x.db) ? dbNames : [x.db, ...dbNames]}
                      onDbChange={(db) => updateTab(x.id, (tab) => (tab.kind === 'console' ? { ...tab, db } : tab))}
                      initialSql={x.initialSql}
                      initialAutoCommit={x.autoCommit}
                      initialTx={x.txStatus}
                      stateRef={(get) => (get ? consoleStates.current.set(x.consoleId, get) : consoleStates.current.delete(x.consoleId))}
                      active={on}
                    />
                  )}
                  {x.kind === 'data' && (
                    <DataEditor
                      tabId={tabId}
                      db={x.db}
                      schema={x.schema}
                      table={x.table}
                      kind={x.relKind}
                      active={on}
                      onOpenConsole={(sql) => openConsole(x.db, sql)}
                      onDirty={(d) => markDirty(x.id, d)}
                    />
                  )}
                  {x.kind === 'ddl' && (
                    <DdlView tabId={tabId} db={x.target.db} kind={x.target.kind} schema={x.target.schema} name={x.target.name} active onOpenConsole={openConsole} />
                  )}
                  {x.kind === 'props' && (
                    <PropertiesView
                      tabId={tabId}
                      db={x.db}
                      schema={x.schema}
                      table={x.table}
                      active
                      onOpenData={(d) => openData(x.db, d.schema, d.name, d.kind)}
                      onOpenDdl={(kind) => openDdl({ db: x.db, kind, schema: x.schema, name: x.table })}
                    />
                  )}
                  {x.kind === 'role' && (
                    <RoleEditorFor
                      dialect={dialect}
                      tabId={tabId}
                      role={x.role}
                      db={server?.defaultDatabase || currentDb}
                      active
                      onSaved={(name) => {
                        explorer.current?.refreshRoles();
                        if (x.role === null) {
                          // The creation tab becomes the editor of the new role.
                          const id = `role:${name}`;
                          setTabs((l) => (l.some((y) => y.id === id) ? l.filter((y) => y.id !== x.id) : l.map((y) => (y.id === x.id ? { id, kind: 'role', role: name } : y))));
                          setCurrent(id);
                        }
                      }}
                      onOpenConsole={openConsole}
                    />
                  )}
                </div>
              );
            })}
          </div>
        </div>
      </div>
      )}
    </div>
    </DialectContext.Provider>
  );
}

/** Role editor of the dialect: PostgreSQL roles, MySQL / Oracle accounts. */
function RoleEditorFor(p: RoleEditorProps & { dialect: Dialect }) {
  const { dialect, ...props } = p;
  return dialect !== 'postgres' ? <AccountEditor {...props} /> : <RoleEditor {...props} />;
}
