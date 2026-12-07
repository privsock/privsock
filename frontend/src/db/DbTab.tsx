// Database tab: explorer on the left, inner tabs (SQL consoles, data editors,
// DDL, table properties, role editor) on the right, like the Database tool
// window of IntelliJ IDEA.
import { KeyboardEvent as ReactKeyboardEvent, MouseEvent as ReactMouseEvent, useCallback, useEffect, useRef, useState } from 'react';
import { ChevronDown, FileCode, KeyRound, Plus, RefreshCw, SquareTerminal, Table2, TableProperties, Terminal, User, X } from 'lucide-react';
import { errorMessage } from '../api';
import { useAsk } from '../components/Ask';
import { ConnectCard } from '../components/ConnectStepper';
import { connectStages, useTabProgress } from '../components/connectStages';
import { IconButton } from '../components/IconButton';
import { PopoverButton } from '../components/Popover';
import SessionBar from '../components/SessionBar';
import { useDragResize } from '../components/useDragResize';
import { t } from '../i18n';
import { Database, dbapi, RelationKind, ServerInfo } from './dbapi';
import Explorer, { DdlTarget, ExplorerHandle } from './Explorer';
import SqlConsole from './SqlConsole';
import DataEditor from './DataEditor';
import RoleEditor, { RoleEditorProps } from './RoleEditor';
import AccountEditor from './AccountEditor';
import { DdlView, PropertiesView } from './explorer-views';
import { formatSize } from './explorer-model';
import { cliName, Dialect, DialectContext, dialectOf, serverLabel } from './dialect';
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
}

type InnerTab =
  | { id: string; kind: 'console'; consoleId: string; n: number; db: string; initialSql?: string }
  | { id: string; kind: 'data'; db: string; schema: string; table: string; relKind: RelationKind }
  | { id: string; kind: 'ddl'; target: DdlTarget }
  | { id: string; kind: 'props'; db: string; schema: string; table: string }
  | { id: string; kind: 'role'; role: string | null };

type Status = 'connecting' | 'connected' | 'closed';

let consoleSeq = 0;

export default function DbTab({ tabId, connectionId, title, active, onStatus, onOpenPsql, onDirty }: DbTabProps) {
  const [status, setStatus] = useState<Status>('connecting');
  const progress = useTabProgress(tabId);
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  const [server, setServer] = useState<ServerInfo | null>(null);
  const [databases, setDatabases] = useState<Database[]>([]);
  const [selectedDb, setSelectedDb] = useState<string | null>(null);
  const [tabs, setTabs] = useState<InnerTab[]>([]);
  const [current, setCurrent] = useState<string | null>(null);
  const [width, setWidth] = useState(300);
  const consoleCount = useRef(0);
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

  useEffect(() => () => void dbapi.close(tabId), [tabId]);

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
    const tab: InnerTab = { id: `console:${n}`, kind: 'console', consoleId: `${tabId}-console-${consoleSeq}`, n, db, initialSql: sql };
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
  useEffect(() => onDirtyRef.current?.(anyDirty), [anyDirty]);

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
      for (const x of tabsRef.current) if (x.kind === 'console') dbapi.closeConsole(tabId, x.consoleId).catch(() => {});
    },
    [tabId],
  );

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
        return { label: x.table, hint: x.schema === 'public' ? x.db : `${x.db}.${x.schema}` };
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
        <IconButton icon={<RefreshCw size={14} />} label={t('db.refresh_explorer_shift_f5')} disabled={!connected} onClick={() => explorer.current?.refreshAll()} />
        <IconButton icon={<Plus size={16} />} label={t('db.new_sql_console_in', { db: currentDb })} disabled={!connected} onClick={() => openConsole(currentDb)} />
        <IconButton icon={<Terminal size={14} />} label={t('db.open_cli_on', { cli: cliName(dialect), db: currentDb || '—' })} disabled={!connected} onClick={() => onOpenPsql(currentDb)} />
      </SessionBar>

      <div className="db-body" ref={body}>
        {/* The connection steps, then the failed step with Retry (the tab only
            closes when it fails to connect). */}
        {status === 'connecting' && <ConnectCard title={title} kind="db" progress={progress} />}
        {status === 'closed' && (
          <ConnectCard title={title} kind="db" progress={progress} error={error || t('db.database_connection_closed')} onRetry={retry}>
            {protocol === 'oracle' && (
              <button className="btn small ghost" onClick={async () => (await askService(service)) && retry()} title={service ? t('db.oracle_service_current', { s: service }) : undefined}>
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
                  <li><kbd>↵</kbd> {t('db.open_selected_item')}</li>
                  <li><kbd>F4</kbd> {t('db.data_or_ddl')}</li>
                  <li><kbd>⌘↵</kbd> {t('db.new_console_2')}</li>
                  <li><kbd>F5</kbd> {t('db.refresh_node')}</li>
                  <li><kbd>F2</kbd> {t('db.rename')}</li>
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

    </div>
    </DialectContext.Provider>
  );
}

/** Role editor of the dialect: PostgreSQL roles, MySQL / Oracle accounts. */
function RoleEditorFor(p: RoleEditorProps & { dialect: Dialect }) {
  const { dialect, ...props } = p;
  return dialect !== 'postgres' ? <AccountEditor {...props} /> : <RoleEditor {...props} />;
}
