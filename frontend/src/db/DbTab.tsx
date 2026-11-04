// Database tab: explorer on the left, inner tabs (SQL consoles, data editors,
// DDL, table properties, role editor) on the right, like the Database tool
// window of IntelliJ IDEA.
import { MouseEvent as ReactMouseEvent, useCallback, useEffect, useRef, useState } from 'react';
import { FileCode, Info, Loader2, Plus, RefreshCw, RotateCw, SquareTerminal, Table2, TableProperties, Terminal, Unplug, User, X } from 'lucide-react';
import { errorMessage } from '../api';
import { Modal } from '../components/Dialogs';
import { t } from '../i18n';
import { Database, dbapi, RelationKind, ServerInfo } from './dbapi';
import Explorer, { DdlTarget, ExplorerHandle } from './Explorer';
import SqlConsole from './SqlConsole';
import DataEditor from './DataEditor';
import RoleEditor, { RoleEditorProps } from './RoleEditor';
import AccountEditor from './AccountEditor';
import { DdlView, PropertiesView } from './explorer-views';
import { formatSize } from './explorer-model';
import { cliName, Dialect, DialectContext, serverLabel } from './dialect';
import './explorer.css';

export interface DbTabProps {
  tabId: string;
  connectionId: string;
  title: string;
  active: boolean;
  onStatus: (tabId: string, status: string) => void;
  /** Opens the command-line client (psql, mysql) on a database of the target, in a terminal tab. */
  onOpenPsql: (db: string) => void;
}

type InnerTab =
  | { id: string; kind: 'console'; consoleId: string; n: number; db: string; initialSql?: string }
  | { id: string; kind: 'data'; db: string; schema: string; table: string; relKind: RelationKind }
  | { id: string; kind: 'ddl'; target: DdlTarget }
  | { id: string; kind: 'props'; db: string; schema: string; table: string }
  | { id: string; kind: 'role'; role: string | null };

type Status = 'connecting' | 'connected' | 'closed';

let consoleSeq = 0;

export default function DbTab({ tabId, connectionId, title, active, onStatus, onOpenPsql }: DbTabProps) {
  const [status, setStatus] = useState<Status>('connecting');
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  const [server, setServer] = useState<ServerInfo | null>(null);
  const [databases, setDatabases] = useState<Database[]>([]);
  const [selectedDb, setSelectedDb] = useState<string | null>(null);
  const [tabs, setTabs] = useState<InnerTab[]>([]);
  const [current, setCurrent] = useState<string | null>(null);
  const [width, setWidth] = useState(300);
  const [showInfo, setShowInfo] = useState(false);
  const consoleCount = useRef(0);
  const explorer = useRef<ExplorerHandle | null>(null);
  const body = useRef<HTMLDivElement>(null);
  const tabBar = useRef<HTMLDivElement>(null);

  // ------------------------------------------------------------ connection
  useEffect(() => {
    let cancelled = false;
    setStatus('connecting');
    setError('');
    onStatus(tabId, 'connecting');
    dbapi
      .open(tabId, connectionId)
      .then((info) => {
        if (cancelled) return;
        setServer(info);
        setStatus('connected');
        onStatus(tabId, 'connected');
      })
      .catch((e) => {
        if (cancelled) return;
        setServer(null);
        setStatus('closed');
        setError(errorMessage(e));
        onStatus(tabId, 'closed');
      });
    return () => {
      cancelled = true;
    };
  }, [tabId, connectionId, attempt]);

  useEffect(() => () => void dbapi.close(tabId), [tabId]);

  const retry = () => setAttempt((a) => a + 1);

  const dbNames = databases.map((d) => d.name);
  const dialect: Dialect = server?.dialect === 'mysql' ? 'mysql' : 'postgres';
  const serverName = serverLabel(dialect, server?.version);
  const currentDb = selectedDb || server?.defaultDatabase || dbNames[0] || (dialect === 'mysql' ? '' : 'postgres');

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

  const closeTab = (id: string) => {
    const l = tabsRef.current;
    const i = l.findIndex((x) => x.id === id);
    if (i < 0) return;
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
        return <SquareTerminal size={13} className="db-ico-console" />;
      case 'data':
        return <Table2 size={13} className="db-ico-table" />;
      case 'ddl':
        return <FileCode size={13} className="db-ico-ddl" />;
      case 'props':
        return <TableProperties size={13} className="db-ico-table" />;
      case 'role':
        return <User size={13} className="db-ico-role" />;
    }
  };

  // ------------------------------------------------------------ splitter
  const startSplit = (e: ReactMouseEvent) => {
    e.preventDefault();
    const box = body.current!.getBoundingClientRect();
    const move = (ev: MouseEvent) => setWidth(Math.max(180, Math.min(box.width * 0.7, ev.clientX - box.left)));
    const up = () => {
      window.removeEventListener('mousemove', move);
      window.removeEventListener('mouseup', up);
      document.body.classList.remove('resizing');
    };
    document.body.classList.add('resizing');
    window.addEventListener('mousemove', move);
    window.addEventListener('mouseup', up);
  };

  const connected = status === 'connected';

  return (
    <DialectContext.Provider value={dialect}>
    <div className="db-tab" style={{ display: active ? 'flex' : 'none' }}>
      <div className="rdp-toolbar db-toolbar">
        <span className={`tab-dot status-${status}`} />
        <span className="rdp-title">{title}</span>
        {server && <span className="db-chip" title={t('db.server_version')}>{serverName} {server.version}</span>}
        {server && (
          <span className="db-chip" title={t('db.current_user')}>
            <User size={11} /> {server.currentUser}
          </span>
        )}
        <span className="db-toolbar-sep" />
        <button className="icon-btn small" title={t('db.refresh_explorer_shift_f5')} disabled={!connected} onClick={() => explorer.current?.refreshAll()}>
          <RefreshCw size={14} />
        </button>
        <button className="btn small ghost" disabled={!connected} onClick={() => openConsole(currentDb)} title={t('db.new_sql_console_in', { db: currentDb })}>
          <SquareTerminal size={14} /> {t('db.console')}
        </button>
        <button className="btn small ghost" disabled={!connected} onClick={() => onOpenPsql(currentDb)} title={t('db.open_cli_on', { cli: cliName(dialect), db: currentDb || '—' })}>
          <Terminal size={14} /> {cliName(dialect)}
        </button>
        <span className="spacer" />
        <span className="muted db-current-db" title={t('db.selected_database')}>{connected ? currentDb : ''}</span>
        <button className="icon-btn small" title={t('db.server_information')} disabled={!server} onClick={() => setShowInfo(true)}>
          <Info size={14} />
        </button>
        {status === 'closed' && (
          <button className="btn small ghost" onClick={retry}>
            <RotateCw size={14} /> {t('common.reconnect')}
          </button>
        )}
      </div>

      {status === 'closed' && (
        <div className="terminal-banner sftp-banner error">
          <Unplug size={16} />
          <span>{error || t('db.database_connection_closed')}</span>
          <button className="btn small" onClick={retry}>
            <RotateCw size={14} /> {t('common.retry')}
          </button>
        </div>
      )}

      <div className="db-body" ref={body}>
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
          {status === 'connecting' && (
            <div className="db-connecting">
              <Loader2 size={20} className="spin" />
              <strong>{t('db.connecting_to_database')}</strong>
              <span className="muted">{t('db.mfa_caching_token_pam')}</span>
            </div>
          )}
        </div>
        <div className="db-splitter" onMouseDown={startSplit} />
        <div className="db-right">
          {tabs.length > 0 && (
            <div
              className="db-tabbar"
              ref={tabBar}
              onWheel={(e) => {
                if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) e.currentTarget.scrollLeft += e.deltaY;
              }}
            >
              {tabs.map((x) => {
                const { label, hint } = tabLabel(x);
                return (
                  <div
                    key={x.id}
                    data-tab={x.id}
                    className={`db-itab ${current === x.id ? 'on' : ''}`}
                    title={hint ? `${label} — ${hint}` : label}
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
                      title={t('common.close')}
                      onMouseDown={(e) => e.stopPropagation()}
                      onClick={() => closeTab(x.id)}
                    >
                      <X size={12} />
                    </button>
                  </div>
                );
              })}
              <button className="icon-btn small db-tabbar-add" title={t('db.new_console')} disabled={!connected} onClick={() => openConsole(currentDb)}>
                <Plus size={14} />
              </button>
            </div>
          )}
          <div className="db-pages">
            {tabs.length === 0 && (
              <div className="db-welcome">
                <SquareTerminal size={30} />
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
                    <DataEditor tabId={tabId} db={x.db} schema={x.schema} table={x.table} kind={x.relKind} active={on} onOpenConsole={(sql) => openConsole(x.db, sql)} />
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

      {showInfo && server && (
        <Modal
          title={t('db.server_info_title', { name: serverName })}
          onClose={() => setShowInfo(false)}
          footer={
            <>
              <span className="spacer" />
              <button className="btn primary" onClick={() => setShowInfo(false)}>{t('common.close')}</button>
            </>
          }
        >
          <dl className="db-info">
            <dt>{t('db.version')}</dt>
            <dd>{server.version}</dd>
            <dt>{t('db.current_user')}</dt>
            <dd>
              {server.currentUser}
              {server.superuser && <span className="db-chip warn">{t('db.superuser')}</span>}
            </dd>
            <dt>{t('db.default_database')}</dt>
            <dd>{server.defaultDatabase || '—'}</dd>
            <dt>{t('common.databases')}</dt>
            <dd>
              {databases.length
                ? databases.map((d) => `${d.name}${d.sizeBytes >= 0 ? ` (${formatSize(d.sizeBytes)})` : ''}`).join(', ')
                : '—'}
            </dd>
          </dl>
        </Modal>
      )}
    </div>
    </DialectContext.Provider>
  );
}

/** Role editor of the dialect: PostgreSQL roles, MySQL accounts. */
function RoleEditorFor(p: RoleEditorProps & { dialect: Dialect }) {
  const { dialect, ...props } = p;
  return dialect === 'mysql' ? <AccountEditor {...props} /> : <RoleEditor {...props} />;
}
