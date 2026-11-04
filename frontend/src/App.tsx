import { MouseEvent as ReactMouseEvent, ReactNode, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Clock,
  Copy,
  Database as DatabaseIcon,
  FolderSync,
  KeyRound,
  LayoutDashboard,
  Link2,
  ListTree,
  Loader2,
  Monitor,
  LogOut,
  UserPlus,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Search,
  Settings as SettingsIcon,
  SquareTerminal,
  Star,
  Trash2,
  X,
} from 'lucide-react';
import { Window } from '@wailsio/runtime';
import {
  api,
  AppState,
  Connection,
  Entry,
  errorMessage,
  ExternalSession,
  RdpExit,
  RdpStateEvent,
  Settings,
  TenantInfo,
} from './api';
import Login from './components/Login';
import NavTree from './components/NavTree';
import Dashboard from './components/Dashboard';
import TerminalTab from './components/TerminalTab';
import SftpTab from './sftp/SftpTab';
import DbTab from './db/DbTab';
import { dbapi } from './db/dbapi';
import RdpTab from './rdp/RdpTab';
import ViewerRoot from './rdp/ViewerRoot';
import type { RdpState } from './rdp/RdpView';
import ContextMenu, { MenuItem } from './components/ContextMenu';
import { ConnectionInfoDialog, EntryDialog, MfaPasswordDialog, SettingsDialog } from './components/Dialogs';
import { useToast } from './components/Toasts';
import { useAsk } from './components/Ask';
import { language, locale, setLanguage, t } from './i18n';
import { legacyGraphics, resolutionMode } from './rdp/resolution';
import { buildTree, findFolder, ROOT_LOCAL, ROOT_PAM, tenantRoot, TreeNode, View } from './tree';
import logo from './assets/logo.png';

/** In-page drag of a tab in the tab bar. */
const TAB_DRAG = 'application/x-pam-tab';

interface SessionTab {
  kind: 'ssh' | 'rdp' | 'sftp' | 'db' | 'psql';
  db?: string; // psql: database
  tabId: string;
  connectionId: string;
  title: string;
  status: string;
  url?: string; // rdp: viewer stream
  detached?: boolean;
  tenant: string; // PAM tenant the session was opened through (closed with its sign-out)
}

type Dialog =
  | { kind: 'settings' }
  | { kind: 'add-tenant' }
  | { kind: 'mfa' }
  | { kind: 'entry'; entry: Entry }
  | { kind: 'info'; conn: Connection }
  | null;

const emptyEntry = (folder = ''): Entry => ({
  id: '',
  name: '',
  folder,
  protocol: 'rdp',
  address: '',
  port: 0,
  targetUser: '',
  domain: '',
  networkName: '',
  description: '',
});

let autopilotStarted = false;

export default function App() {
  const toast = useToast();
  const ask = useAsk();
  const [state, setState] = useState<AppState | null>(null);
  const [settings, setSettings] = useState<Settings | null>(null);
  const [connections, setConnections] = useState<Connection[]>([]);
  const [loading, setLoading] = useState(false);
  const [view, setView] = useState<View>('all');
  const [query, setQuery] = useState('');
  const [expanded, setExpanded] = useState<Set<string>>(new Set([ROOT_PAM, ROOT_LOCAL]));
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [tabs, setTabs] = useState<SessionTab[]>([]);
  const [activeTab, setActiveTab] = useState('dashboard');
  const [sessions, setSessions] = useState<ExternalSession[]>([]);
  const [connecting, setConnecting] = useState<Set<string>>(new Set());
  const [dialog, setDialog] = useState<Dialog>(null);
  const [tabDrop, setTabDrop] = useState<{ id: string; side: 'before' | 'after' } | null>(null);
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null);
  const [sidebar, setSidebar] = useState(300);
  const searchRef = useRef<HTMLInputElement>(null);
  const autoExpanded = useRef(false);
  const settingsRef = useRef<Settings | null>(null);
  settingsRef.current = settings;
  // Latest connections and connect(), for the system tray's events.
  const connectionsRef = useRef<Connection[]>([]);
  connectionsRef.current = connections;
  const connectRef = useRef<(c: Connection) => void>(() => {});
  // Tenant a connection opens through: its own, or the only one signed in.
  const stateRef = useRef<AppState | null>(null);
  stateRef.current = state;
  const tenantOf = (c: Connection) => c.tenant || (stateRef.current?.tenants.length === 1 ? stateRef.current.tenants[0].key : '');

  // ------------------------------------------------------------ bootstrap
  useEffect(() => {
    api.settings().then(setSettings);
    api.state().then(setState);
  }, []);

  // The root of each signed-in tenant starts open, like the "PAM" root.
  const tenantKeys = (state?.tenants || []).map((x) => x.key).join(' ');
  useEffect(() => {
    if (tenantKeys) setExpanded((s) => new Set([...s, ...tenantKeys.split(' ').map(tenantRoot)]));
  }, [tenantKeys]);

  useEffect(() => {
    document.documentElement.dataset.theme = settings?.theme || 'dark';
  }, [settings?.theme]);

  const loadConnections = useCallback(
    async (refresh: boolean) => {
      setLoading(true);
      try {
        const list = await api.connections(refresh);
        setConnections(list);
        // First sync of a small inventory: open every group.
        if (!autoExpanded.current && list.length > 0) {
          autoExpanded.current = true;
          if (list.length <= 60) {
            const ids = new Set<string>([ROOT_PAM, ROOT_LOCAL]);
            const walk = (nodes: TreeNode[]) =>
              nodes.forEach((n) => {
                if (n.kind === 'folder') {
                  ids.add(n.id);
                  walk(n.children);
                }
              });
            walk(buildTree(list, settingsRef.current?.groupBy || 'domain', 'all', ''));
            setExpanded(ids);
          }
        }
      } catch (e) {
        // Local entries are still returned alongside the error.
        toast('error', t('app.pam_inventory'), errorMessage(e));
        setConnections(await api.connections(false).catch(() => []));
      } finally {
        setLoading(false);
      }
    },
    [toast],
  );

  const loadSessions = useCallback(() => api.sessions().then((s) => setSessions(s || [])), []);

  useEffect(() => {
    const offs = [
      api.on('sessions:changed', loadSessions),
      api.on('rdp:state', (e: RdpStateEvent) => {
        setTabs((t) => t.map((x) => (x.tabId === e.id ? { ...x, status: e.state } : x)));
      }),
      api.on('rdp:attached', (id: string) => {
        setTabs((t) => t.map((x) => (x.tabId === id ? { ...x, detached: false } : x)));
      }),
      // Settings changed outside the settings dialog (background notice).
      api.on('settings:changed', () => api.settings().then(setSettings)),
      // System tray menu: a tab to show, a favorite to open.
      api.on('tray:activate', (tabId: string) => setActiveTab(tabId)),
      api.on('tray:connect', (id: string) => {
        const c = connectionsRef.current.find((x) => x.id === id);
        if (c) connectRef.current(c);
      }),
      // Token refreshed by the platform SDK (or signed out): new expiries.
      api.on('auth:tenants', (tenants: TenantInfo[]) => {
        setState((st) => (st && st.loggedIn && tenants.length ? { ...st, tenants, expiresAt: tenants[0].expiresAt } : st));
      }),
      api.on('rdp:exit', (info: RdpExit) => {
        if (info.exitCode !== 0) {
          toast('error', t('app.rdp_session_ended_code', { name: info.name, code: info.exitCode }), info.output || undefined);
        }
      }),
    ];
    return () => offs.forEach((off) => off());
  }, [loadSessions, toast]);

  // System tray menu: the open tabs, then the favorites (at most 15).
  const trayKey = JSON.stringify([tabs.map((x) => [x.tabId, x.title]), connections.filter((c) => c.favorite).map((c) => [c.id, c.name])]);
  useEffect(() => {
    if (!state?.loggedIn) return void api.setTray({ sessions: [], favorites: [] }).catch(() => {});
    api
      .setTray({
        sessions: tabs.map((x) => ({ id: x.tabId, label: x.title })),
        favorites: connections
          .filter((c) => c.favorite)
          .sort((a, b) => a.name.localeCompare(b.name))
          .slice(0, 15)
          .map((c) => ({ id: c.id, label: c.name })),
      })
      .catch(() => {});
  }, [trayKey, state?.loggedIn]);

  useEffect(() => {
    if (state?.loggedIn) {
      loadConnections(true);
      loadSessions();
    }
  }, [state?.loggedIn]);

  const onLoggedIn = async () => {
    const already = state?.loggedIn;
    setState(await api.state());
    toast('success', t('app.connected_to_pam'), t('app.synchronising_machines'));
    // Another tenant: its machines join the tree.
    if (already) {
      setDialog(null);
      loadConnections(true);
    }
  };

  // Signs out of one tenant: its tabs are closed, its machines leave the tree.
  const logoutTenant = async (key: string) => {
    if (!state || state.tenants.length <= 1) return logout();
    tabs.filter((x) => x.tenant === key).forEach((x) => closeTab(x.tabId));
    await api.logoutTenant(key);
    setState(await api.state());
    await loadConnections(false);
  };

  const logout = async () => {
    await api.logout();
    setTabs([]);
    setActiveTab('dashboard');
    setConnections([]);
    setSelectedId(null);
    setState(await api.state());
  };

  // ------------------------------------------------------------ derived
  const tree = useMemo(
    () => buildTree(connections, settings?.groupBy || 'domain', view, query),
    [connections, settings?.groupBy, view, query, language()],
  );
  const selectedConn = connections.find((c) => c.id === selectedId) || null;
  const selectedFolder = selectedId && !selectedConn ? findFolder(tree, selectedId) : null;
  const localFolders = useMemo(
    () => Array.from(new Set(connections.filter((c) => c.source === 'local' && c.folder).map((c) => c.folder))).sort(),
    [connections],
  );
  const activeSessions = useMemo(() => {
    const s = new Set<string>();
    tabs.filter((t) => t.status === 'connected' || t.status === 'connecting').forEach((t) => s.add(t.connectionId));
    sessions.forEach((x) => s.add(x.connectionId));
    return s;
  }, [tabs, sessions]);

  // ------------------------------------------------------------ actions
  const connect = useCallback(
    async (c: Connection, replaceTab?: string) => {
      setConnecting((s) => new Set(s).add(c.id));
      try {
        // Room available for an embedded RDP session (tab area minus its
        // toolbar), in physical pixels: Windows scales its UI on HiDPI screens.
        const area = document.querySelector('.tab-content')?.getBoundingClientRect();
        // Logical points when configured, or for a server already seen without
        // graphics pipeline (automatic mode).
        const mode = resolutionMode(settingsRef.current);
        const logical = mode === 'logical' || (mode === 'auto' && legacyGraphics.has(c.id));
        const dpr = logical ? 1 : window.devicePixelRatio || 1;
        const width = Math.floor((area?.width || 1280) * dpr) & ~1;
        const height = Math.floor(((area?.height || 800) - 36) * dpr) & ~1;
        const r = await api.connect(c.id, width, height, Math.round(dpr * 100));
        if (r.action === 'ssh-embedded' || r.action === 'rdp-embedded') {
          const tab: SessionTab = {
            kind: r.action === 'rdp-embedded' ? 'rdp' : 'ssh',
            tabId: r.sessionId, connectionId: c.id, title: c.name, status: 'connecting', url: r.url, tenant: tenantOf(c),
          };
          setTabs((t) => [...(replaceTab ? t.filter((x) => x.tabId !== replaceTab) : t), tab]);
          setActiveTab(r.sessionId);
        } else if (r.action === 'db') {
          setTabs((t) => [...t, { kind: 'db', tabId: r.sessionId, connectionId: c.id, title: c.name, status: 'connecting', tenant: tenantOf(c) }]);
          setActiveTab(r.sessionId);
        } else if (r.action === 'rdp') {
          toast('success', t('app.rdp_session', { name: c.name }), t('app.freerdp_starts_with_pam'));
        } else {
          toast('success', t('app.ssh_session', { name: c.name }), t('app.opening_external_terminal'));
        }
        const now = new Date().toISOString();
        setConnections((list) => list.map((x) => (x.id === c.id ? { ...x, lastUsed: now } : x)));
      } catch (e) {
        toast('error', t('app.unable_to_connect_to', { name: c.name }), errorMessage(e));
      } finally {
        setConnecting((s) => {
          const n = new Set(s);
          n.delete(c.id);
          return n;
        });
      }
    },
    [toast],
  );
  connectRef.current = connect;

  // File transfer tab (SFTP through the gateway) for an SSH connection.
  const openSftp = (c: Connection) => {
    if (c.protocol !== 'ssh') return;
    const tabId = `sftp-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
    setTabs((t) => [...t, { kind: 'sftp', tabId, connectionId: c.id, title: c.name, status: 'connecting', tenant: tenantOf(c) }]);
    setActiveTab(tabId);
  };

  const toggleFavorite = async (c: Connection) => {
    const fav = await api.toggleFavorite(c.id);
    setConnections((list) => list.map((x) => (x.id === c.id ? { ...x, favorite: fav } : x)));
  };

  const editEntry = (c: Connection) => {
    if (c.source !== 'local') return;
    setDialog({
      kind: 'entry',
      entry: {
        id: c.id, name: c.name, folder: c.folder, protocol: c.protocol, address: c.address, port: c.port,
        targetUser: c.targetUser, domain: c.domain, networkName: c.networkName, description: c.description, tenant: c.tenant,
      },
    });
  };

  const deleteEntry = async (c: Connection) => {
    if (c.source !== 'local') return;
    if (!(await ask.confirm({ title: t('app.delete_entry'), message: t("app.delete_entry_2", { name: c.name }), confirmLabel: t('common.delete'), danger: true }))) return;
    await api.deleteEntry(c.id);
    setConnections((list) => list.filter((x) => x.id !== c.id));
    if (selectedId === c.id) setSelectedId(null);
  };

  // psql (CLI) on a database of a PostgreSQL target, in a terminal tab.
  const openPsql = (connectionId: string, db: string, name: string) => {
    const tabId = `psql-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
    const c = connections.find((x) => x.id === connectionId);
    const tenant = c ? tenantOf(c) : '';
    const cli = c?.protocol === 'mysql' ? 'mysql' : 'psql';
    setTabs((t) => [...t, { kind: 'psql', tabId, connectionId, title: db ? `${name} — ${cli} (${db})` : `${name} — ${cli}`, status: 'connecting', db, tenant }]);
    setActiveTab(tabId);
  };

  const closeTab = (tabId: string) => {
    if (tabs.find((x) => x.tabId === tabId)?.kind === 'rdp') api.rdpClose(tabId);
    setTabs((t) => t.filter((x) => x.tabId !== tabId));
    setActiveTab((cur) => (cur === tabId ? 'dashboard' : cur));
  };

  // Tab reordering (drag and drop in the tab bar).
  const moveTab = (id: string, target: string, side: 'before' | 'after') => {
    if (id === target) return;
    setTabs((list) => {
      const moved = list.find((x) => x.tabId === id);
      if (!moved) return list;
      const rest = list.filter((x) => x.tabId !== id);
      const i = rest.findIndex((x) => x.tabId === target);
      if (i < 0) return list;
      rest.splice(side === 'before' ? i : i + 1, 0, moved);
      return rest;
    });
  };

  const setTabStatus = useCallback((tabId: string, status: string) => {
    setTabs((t) => t.map((x) => (x.tabId === tabId ? { ...x, status } : x)));
  }, []);

  const toggleFolder = (id: string) =>
    setExpanded((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });

  const selectNode = (node: TreeNode) => {
    setSelectedId(node.id);
    setActiveTab('dashboard');
  };

  const newEntryFolder = () => {
    if (selectedConn?.source === 'local') return selectedConn.folder;
    if (selectedId?.startsWith(ROOT_LOCAL + '/')) return selectedId.slice(ROOT_LOCAL.length + 1);
    return '';
  };

  const openMenu = (e: ReactMouseEvent, node: TreeNode) => {
    e.preventDefault();
    setSelectedId(node.id);
    if (node.kind === 'folder') {
      const local = node.id.startsWith(ROOT_LOCAL);
      setMenu({
        x: e.clientX,
        y: e.clientY,
        items: [
          { label: expanded.has(node.id) ? t('app.collapse') : t('app.expand'), icon: <ListTree size={15} />, onClick: () => toggleFolder(node.id) },
          { separator: true, label: '' },
          {
            label: t('app.new_entry_here'),
            icon: <Plus size={15} />,
            disabled: !local,
            onClick: () => setDialog({ kind: 'entry', entry: emptyEntry(node.id.startsWith(ROOT_LOCAL + '/') ? node.id.slice(ROOT_LOCAL.length + 1) : '') }),
          },
          { label: t('common.refresh'), icon: <RefreshCw size={15} />, onClick: () => loadConnections(true) },
        ],
      });
      return;
    }
    const c = node.conn;
    setMenu({
      x: e.clientX,
      y: e.clientY,
      items: [
        { label: t('common.open_session'), icon: <Play size={15} />, onClick: () => connect(c), shortcut: '↵' },
        ...(c.protocol === 'ssh' ? [{ label: t('app.file_transfer_sftp'), icon: <FolderSync size={15} />, onClick: () => openSftp(c) }] : []),
        ...(c.protocol === 'postgres'
          ? [{ label: t('app.psql_console'), icon: <SquareTerminal size={15} />, onClick: () => openPsql(c.id, settings?.dbDefaultDatabase || 'postgres', c.name) }]
          : c.protocol === 'mysql'
            ? [{ label: t('app.mysql_console'), icon: <SquareTerminal size={15} />, onClick: () => openPsql(c.id, '', c.name) }]
            : []),
        { separator: true, label: '' },
        { label: c.favorite ? t('app.remove_from_favourites') : t('app.add_to_favourites'), icon: <Star size={15} />, onClick: () => toggleFavorite(c) },
        { label: t("common.copy_address"), icon: <Copy size={15} />, onClick: () => api.copy(c.address) },
        { label: t('app.pam_connection_string'), icon: <Link2 size={15} />, onClick: () => setDialog({ kind: 'info', conn: c }) },
        { separator: true, label: '' },
        { label: t('common.edit_2'), icon: <Pencil size={15} />, disabled: c.source !== 'local', onClick: () => editEntry(c) },
        { label: t('common.delete'), icon: <Trash2 size={15} />, danger: true, disabled: c.source !== 'local', onClick: () => deleteEntry(c) },
      ],
    });
  };

  // ------------------------------------------------------------ shortcuts
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const mod = e.metaKey || e.ctrlKey;
      const inTerminal = (e.target as HTMLElement)?.closest?.('.terminal-host');
      if (e.key === 'F5') {
        e.preventDefault();
        loadConnections(true);
      } else if (mod && e.key.toLowerCase() === 'f' && !inTerminal) {
        e.preventDefault();
        searchRef.current?.focus();
        searchRef.current?.select();
      } else if (mod && e.key.toLowerCase() === 'n' && !inTerminal) {
        e.preventDefault();
        setDialog({ kind: 'entry', entry: emptyEntry(newEntryFolder()) });
      } else if (mod && e.shiftKey && e.key.toLowerCase() === 'w' && activeTab !== 'dashboard') {
        e.preventDefault();
        closeTab(activeTab);
      }
    };
    window.addEventListener('keydown', key);
    return () => window.removeEventListener('keydown', key);
  });

  // ------------------------------------------------------------ sidebar resize
  const startResize = (e: ReactMouseEvent) => {
    e.preventDefault();
    const startX = e.clientX;
    const startW = sidebar;
    const move = (ev: MouseEvent) => setSidebar(Math.max(220, Math.min(560, startW + ev.clientX - startX)));
    const up = () => {
      window.removeEventListener('mousemove', move);
      window.removeEventListener('mouseup', up);
      document.body.classList.remove('resizing');
    };
    document.body.classList.add('resizing');
    window.addEventListener('mousemove', move);
    window.addEventListener('mouseup', up);
  };

  // ------------------------------------------------------------ render
  if (!state || !settings) {
    return (
      <div className="splash">
        <Loader2 className="spin" size={28} />
      </div>
    );
  }

  setLanguage(state.language); // before the texts below are translated

  if (state.dbDev) {
    // Development mode: database tab on a local server (tools/devpg).
    if (state.dbDevAutopilot && !autopilotStarted) {
      autopilotStarted = true;
      import('./db/devAutopilot').then((m) => m.runAutopilot());
    }
    return (
      <div className="app" style={{ position: 'relative' }}>
        <DbTab tabId="dev" connectionId="dev:local" title="dev" active onStatus={() => {}} onOpenPsql={() => {}} />
      </div>
    );
  }

  if (state.benchUrl) {
    return <ViewerRoot bench info={{ sessionId: 'bench', url: state.benchUrl, title: t("app.test_bench"), width: 1344, height: 800 }} />;
  }

  if (!state.loggedIn) {
    return <Login settings={settings} onLoggedIn={onLoggedIn} version={state.version} />;
  }

  const isMac = state.os === 'darwin';
  // Computed here: `t` is shadowed by the tab variable in the tab lists below.
  const activeCount = tabs.filter((x) => x.status === 'connected').length + sessions.length;

  // Menu of the signed-in tenants: sign out of one, add one.
  const openTenantsMenu = (e: ReactMouseEvent) => {
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    setMenu({
      x: r.left,
      y: r.bottom + 4,
      items: [
        ...state.tenants.map((x) => ({
          label: t('app.sign_out_of_tenant', { tenant: `${x.subdomain || x.key}.${x.platformDomain}` }),
          icon: <LogOut size={14} />,
          onClick: () => logoutTenant(x.key),
        })),
        { label: '', separator: true },
        { label: t('app.add_tenant'), icon: <UserPlus size={14} />, onClick: () => setDialog({ kind: 'add-tenant' }) },
      ],
    });
  };

  return (
    <div className="app">
      {/* ---------------------------------------------------- ribbon */}
      <header className={`ribbon ${isMac ? 'mac' : ''}`} onDoubleClick={(e) => e.target === e.currentTarget && Window.ToggleMaximise()}>
        <div className="ribbon-brand">
          <img className="brand-mark small" src={logo} alt="" />
          <span>Privilege Socket</span>
        </div>
        <div className="ribbon-groups">
          <div className="ribbon-group">
            <RibbonButton icon={<Play size={20} />} label={t('common.open')} primary disabled={!selectedConn || connecting.has(selectedConn.id)} onClick={() => selectedConn && connect(selectedConn)} />
            <RibbonButton icon={<FolderSync size={20} />} label="SFTP" disabled={selectedConn?.protocol !== 'ssh'} onClick={() => selectedConn && openSftp(selectedConn)} />
            <RibbonButton icon={<RefreshCw size={20} className={loading ? 'spin' : ''} />} label={t('common.refresh')} onClick={() => loadConnections(true)} />
          </div>
          <div className="ribbon-group">
            <RibbonButton icon={<Plus size={20} />} label={t('app.new')} onClick={() => setDialog({ kind: 'entry', entry: emptyEntry(newEntryFolder()) })} />
            <RibbonButton icon={<Pencil size={20} />} label={t('common.edit')} disabled={selectedConn?.source !== 'local'} onClick={() => selectedConn && editEntry(selectedConn)} />
            <RibbonButton icon={<Trash2 size={20} />} label={t('common.delete')} disabled={selectedConn?.source !== 'local'} onClick={() => selectedConn && deleteEntry(selectedConn)} />
          </div>
          <div className="ribbon-group">
            <RibbonButton icon={<Star size={20} className={selectedConn?.favorite ? 'fav-fill' : ''} />} label={t('common.favourite')} disabled={!selectedConn} onClick={() => selectedConn && toggleFavorite(selectedConn)} />
            <RibbonButton icon={<Link2 size={20} />} label={t('app.pam_string')} disabled={!selectedConn} onClick={() => selectedConn && setDialog({ kind: 'info', conn: selectedConn })} />
            <RibbonButton icon={<KeyRound size={20} />} label="MFA caching" onClick={() => setDialog({ kind: 'mfa' })} />
          </div>
          <div className="ribbon-group">
            <RibbonButton icon={<SettingsIcon size={20} />} label={t('common.settings')} onClick={() => setDialog({ kind: 'settings' })} />
          </div>
        </div>
        <div className="ribbon-user">
          <div className="avatar">{(state.username[0] || '?').toUpperCase()}</div>
          {state.tenants.length > 1 ? (
            <button className="user-text tenants-btn" title={t('app.pam_tenants')} onClick={(e) => openTenantsMenu(e)}>
              <span className="user-name">{t('app.n_tenants', { n: state.tenants.length })}</span>
              <span className="user-tenant">{state.tenants.map((x) => x.subdomain || x.key).join(' · ')}</span>
            </button>
          ) : (
            <div className="user-text">
              <span className="user-name">{state.username}</span>
              <span className="user-tenant">{state.subdomain}.{state.platformDomain}</span>
            </div>
          )}
          <button className="icon-btn" title={t('app.add_tenant')} onClick={() => setDialog({ kind: 'add-tenant' })}><UserPlus size={17} /></button>
          <button className="icon-btn" title={t('app.sign_out')} onClick={logout}><LogOut size={17} /></button>
        </div>
      </header>

      <div className="workspace">
        {/* ---------------------------------------------------- navigation */}
        <aside className="sidebar" style={{ width: sidebar }}>
          <div className="search-box">
            <Search size={15} />
            <input ref={searchRef} placeholder={t('app.search_f')} value={query} onChange={(e) => setQuery(e.target.value)} spellCheck={false} />
            {query && (
              <button className="icon-btn small" onClick={() => setQuery('')}><X size={13} /></button>
            )}
          </div>
          <div className="view-switch">
            <button className={view === 'all' ? 'on' : ''} onClick={() => setView('all')}><ListTree size={14} /> {t('app.all')}</button>
            <button className={view === 'favorites' ? 'on' : ''} onClick={() => setView('favorites')}><Star size={14} /> {t('common.favourites')}</button>
            <button className={view === 'recent' ? 'on' : ''} onClick={() => setView('recent')}><Clock size={14} /> {t('common.recent')}</button>
          </div>
          {loading && connections.length === 0 ? (
            <div className="tree-loading"><Loader2 className="spin" size={20} /> {t('app.loading_machines')}</div>
          ) : (
            <NavTree
              nodes={tree}
              expanded={expanded}
              forceOpen={!!query || view !== 'all'}
              selectedId={selectedId}
              activeSessions={activeSessions}
              onToggle={toggleFolder}
              onSelect={selectNode}
              onOpen={connect}
              onContextMenu={openMenu}
            />
          )}
        </aside>
        <div className="splitter" onMouseDown={startResize} />

        {/* ---------------------------------------------------- content */}
        <main className="content">
          <div className="tabbar">
            <button className={`tab ${activeTab === 'dashboard' ? 'active' : ''}`} onClick={() => setActiveTab('dashboard')}>
              <LayoutDashboard size={14} /> {t('app.dashboard')}
            </button>
            {tabs.map((t) => (
              <div
                key={t.tabId}
                className={`tab ${activeTab === t.tabId ? 'active' : ''} ${tabDrop?.id === t.tabId ? `drop-${tabDrop.side}` : ''}`}
                onClick={() => setActiveTab(t.tabId)}
                onAuxClick={(e) => e.button === 1 && closeTab(t.tabId)}
                draggable
                onDragStart={(e) => {
                  e.dataTransfer.setData(TAB_DRAG, t.tabId);
                  e.dataTransfer.effectAllowed = 'move';
                }}
                onDragOver={(e) => {
                  if (!e.dataTransfer.types.includes(TAB_DRAG)) return;
                  e.preventDefault();
                  const r = e.currentTarget.getBoundingClientRect();
                  setTabDrop({ id: t.tabId, side: e.clientX < r.left + r.width / 2 ? 'before' : 'after' });
                }}
                onDragLeave={() => setTabDrop((d) => (d?.id === t.tabId ? null : d))}
                onDrop={(e) => {
                  const moved = e.dataTransfer.getData(TAB_DRAG);
                  if (moved && tabDrop) moveTab(moved, t.tabId, tabDrop.side);
                  setTabDrop(null);
                }}
                onDragEnd={() => setTabDrop(null)}
              >
                <span className={`tab-dot status-${t.status}`} />
                {t.kind === 'rdp' ? <Monitor size={14} /> : t.kind === 'sftp' ? <FolderSync size={14} /> : t.kind === 'db' ? <DatabaseIcon size={14} /> : <SquareTerminal size={14} />}
                <span className="tab-title">{t.title}</span>
                <button
                  className="tab-close"
                  onClick={(e) => {
                    e.stopPropagation();
                    closeTab(t.tabId);
                  }}
                >
                  <X size={12} />
                </button>
              </div>
            ))}
          </div>
          <div className="tab-content">
            <div style={{ display: activeTab === 'dashboard' ? 'block' : 'none' }} className="dashboard-wrap">
              <Dashboard
                state={state}
                connections={connections}
                selectedConn={selectedConn}
                selectedFolder={selectedFolder}
                sessions={sessions}
                sshTabs={tabs}
                connecting={connecting}
                onConnect={connect}
                onSftp={openSftp}
                onSelect={(id) => setSelectedId(id)}
                onToggleFavorite={toggleFavorite}
                onEdit={editEntry}
                onInfo={(c) => setDialog({ kind: 'info', conn: c })}
                onKill={(id) => api.killSession(id).catch((e) => toast('error', t('app.session'), errorMessage(e)))}
                onFocusTab={setActiveTab}
                onCloseTab={closeTab}
              />
            </div>
            {tabs.filter((x) => x.kind === 'rdp').map((tab) => (
              <RdpTab
                key={tab.tabId}
                keyboard={settings.rdpKeyboard === 'unicode' ? 'unicode' : 'scancode'}
                layoutSetting={settings.rdpKeyboardLayout || ''}
                resolution={resolutionMode(settings)}
                initialGraphics={legacyGraphics.has(tab.connectionId) ? 'legacy' : undefined}
                onGraphics={(g) => (g === 'legacy' ? legacyGraphics.add(tab.connectionId) : legacyGraphics.delete(tab.connectionId))}
                tabId={tab.tabId}
                title={tab.title}
                url={tab.url!}
                status={tab.status}
                active={activeTab === tab.tabId}
                detached={!!tab.detached}
                onStatus={(id: string, s: RdpState, msg: string) => {
                  setTabStatus(id, s);
                  // A normal end has no message; anything else is an error to report.
                  if (s === 'closed' && msg) toast('error', t('app.rdp_session', { name: tab.title }), msg);
                }}
                onInfo={(msg) => toast('info', tab.title, msg)}
                onDetach={() => {
                  const area = document.querySelector('.tab-content')?.getBoundingClientRect();
                  api
                    .rdpDetach(tab.tabId, tab.title, Math.floor(area?.width || 1280), Math.floor(area?.height || 800))
                    .then(() => setTabs((x) => x.map((y) => (y.tabId === tab.tabId ? { ...y, detached: true } : y))))
                    .catch((e) => toast('error', t('common.detach'), errorMessage(e)));
                }}
                onAttach={() => api.rdpAttach(tab.tabId)}
                onClose={() => closeTab(tab.tabId)}
                onReconnect={() => {
                  const c = connections.find((x) => x.id === tab.connectionId);
                  if (!c) return;
                  api.rdpClose(tab.tabId);
                  connect(c, tab.tabId);
                }}
              />
            ))}
            {tabs.filter((x) => x.kind === 'db').map((tab) => (
              <DbTab
                key={tab.tabId}
                tabId={tab.tabId}
                connectionId={tab.connectionId}
                title={tab.title}
                active={activeTab === tab.tabId}
                onStatus={setTabStatus}
                onOpenPsql={(db) => openPsql(tab.connectionId, db, tab.title)}
              />
            ))}
            {tabs.filter((x) => x.kind === 'psql').map((tab) => (
              <TerminalTab
                key={tab.tabId}
                tabId={tab.tabId}
                connectionId={tab.connectionId}
                title={tab.title}
                active={activeTab === tab.tabId}
                settings={settings}
                onStatus={setTabStatus}
                start={(cols, rows) => dbapi.psqlStart(tab.tabId, tab.connectionId, tab.db || '', cols, rows)}
                connectingText={t('app.database_mfa_caching_token')}
              />
            ))}
            {tabs.filter((t) => t.kind === 'sftp').map((t) => (
              <SftpTab key={t.tabId} tabId={t.tabId} connectionId={t.connectionId} title={t.title} active={activeTab === t.tabId} onStatus={setTabStatus} />
            ))}
            {tabs.filter((t) => t.kind === 'ssh').map((t) => (
              <TerminalTab
                key={t.tabId}
                tabId={t.tabId}
                connectionId={t.connectionId}
                title={t.title}
                active={activeTab === t.tabId}
                settings={settings}
                onStatus={setTabStatus}
              />
            ))}
          </div>
        </main>
      </div>

      {/* ---------------------------------------------------- status bar */}
      <footer className="statusbar">
        <span className="status-item ok"><span className="dot" /> {t('app.connected', { tenant: state.tenants.map((x) => x.subdomain || x.key).join(', ') })}</span>
        <span className="status-item">{t('common.entries', { n: connections.length })}</span>
        <span className="status-item">{t('app.active_session_s', { n: activeCount })}</span>
        <span className="spacer" />
        {/* The external FreeRDP client only matters when it is used instead of the embedded engine. */}
        {(!state.rdpEmbedded || settings.rdpClient === 'external') && (
          <span className={`status-item ${state.freerdp ? '' : 'warn'}`} title={state.freerdp || state.freerdpError}>
            {state.freerdp ? t('app.freerdp', { name: state.freerdp.split(/[\\/]/).pop() || '' }) : t('app.freerdp_not_found')}
          </span>
        )}
        {state.tenants.map((x) => {
          if (!x.expiresAt) return null;
          const time = new Date(x.expiresAt).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' });
          return (
            <span key={x.key} className="status-item">
              {state.tenants.length > 1 ? t('app.tenant_token_valid_until', { tenant: x.subdomain || x.key, time }) : t('app.token_valid_until', { time })}
            </span>
          );
        })}
        <span className="status-item muted" title={t('app.version_git_commit')}>{state.version}</span>
      </footer>

      {menu && <ContextMenu {...menu} onClose={() => setMenu(null)} />}

      {dialog?.kind === 'settings' && (
        <SettingsDialog
          settings={settings}
          version={state.version}
          rdpEmbedded={state.rdpEmbedded}
          onClose={() => setDialog(null)}
          onSaved={async (s) => {
            setSettings(s);
            setDialog(null);
            setState(await api.state());
            toast('success', t('app.settings_saved'));
          }}
        />
      )}
      {dialog?.kind === 'mfa' && <MfaPasswordDialog tenants={state.tenants} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'add-tenant' && <Login settings={settings} onLoggedIn={onLoggedIn} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'info' && <ConnectionInfoDialog conn={dialog.conn} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'entry' && (
        <EntryDialog
          entry={dialog.entry}
          tenants={state.tenants}
          folders={localFolders}
          onClose={() => setDialog(null)}
          onSaved={async (e) => {
            setDialog(null);
            await loadConnections(false);
            setSelectedId(e.id);
            setExpanded((s) => new Set(s).add(ROOT_LOCAL));
            toast('success', t('app.entry_saved'), e.name);
          }}
        />
      )}
    </div>
  );
}

function RibbonButton({ icon, label, onClick, disabled, primary }: { icon: ReactNode; label: string; onClick: () => void; disabled?: boolean; primary?: boolean }) {
  return (
    <button className={`ribbon-btn ${primary ? 'primary' : ''}`} onClick={onClick} disabled={disabled}>
      {icon}
      <span>{label}</span>
    </button>
  );
}
