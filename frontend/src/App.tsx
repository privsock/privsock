import { MouseEvent as ReactMouseEvent, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Loader2, RotateCw } from 'lucide-react';
import {
  api,
  AppState,
  Connection,
  Entry,
  errorMessage,
  ConnectionDetails,
  ExternalSession,
  InventoryProgress,
  isVaultedAccount,
  RdpExit,
  RdpStateEvent,
  Settings,
  TenantInfo,
} from './api';
import Login from './components/Login';
import NavTree, { MenuAnchor } from './components/NavTree';
import Dashboard from './components/Dashboard';
import TerminalTab from './components/TerminalTab';
import SftpTab from './sftp/SftpTab';
import DbTab from './db/DbTab';
import { dbapi } from './db/dbapi';
import RdpTab from './rdp/RdpTab';
import PsmTab from './psm/PsmTab';
import ViewerRoot from './rdp/ViewerRoot';
import type { RdpState } from './rdp/RdpView';
import ContextMenu, { MenuItem } from './components/ContextMenu';
import { ConnectionInfoDialog, EntryDialog } from './components/Dialogs';
import { confirmCloseSession } from './components/confirmClose';
import NetworkDialog from './components/NetworkDialog';
import SettingsDialog from './components/settings/SettingsDialog';
import { ToastSource, useToast } from './components/Toasts';
import { runAction } from './components/runAction';
import NotificationsPanel from './components/NotificationsPanel';
import { useNotices } from './components/notifications';
import { connectStages, listenConnectStages } from './components/connectStages';
import { useAsk } from './components/Ask';
import { useDragResize } from './components/useDragResize';
import { language, setLanguage, t } from './i18n';
import { legacyGraphics, resolutionMode } from './rdp/resolution';
import { activeSessionCount, SessionTab } from './sessions';
import { buildTree, findFolder, ROOT_LOCAL, ROOT_PAM, tenantRoot, TreeNode, View } from './tree';
import Header from './app/Header';
import TileArea from './app/tiles/TileArea';
import { useTiles } from './app/tiles/useTiles';
import { canDetach, detachUnavailable, tabMenuItems } from './app/tiles/tabMenu';
import { HOME, orderedTabs, tileOfTab } from './app/tiles/layout';
import StatusBar from './app/StatusBar';
import { useShortcuts } from './app/useShortcuts';
import { InventoryError, SearchBox, TreeSkeleton } from './app/Sidebar';
import { connectionMenu, folderMenu } from './app/treeMenus';
import { useAccessRequests } from './access/useAccessRequests';
import { needsAccessRequest } from './access/access';
import { useViews } from './app/views/useViews';
import { ViewsBar } from './app/views/ViewsBar';
import { ViewList } from './app/views/ViewList';
import { addToViewItem } from './app/views/menus';
import { choosePsmComponent, connectionDetails } from './psm/psmComponent';
import { chooseMachine, machineTitle } from './components/targetMachine';

type Dialog =
  | { kind: 'settings' }
  | { kind: 'add-tenant' }
  | { kind: 'entry'; entry: Entry }
  | { kind: 'info'; conn: Connection }
  | { kind: 'network'; conn: Connection }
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
  // Accounts read so far per tenant while its portal is read (status bar).
  const [inventory, setInventory] = useState<Record<string, number>>({});
  const [view, setView] = useState<View>('all');
  const [query, setQuery] = useState('');
  const [expanded, setExpanded] = useState<Set<string>>(new Set([ROOT_PAM, ROOT_LOCAL]));
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [tabs, setTabs] = useState<SessionTab[]>([]);
  // Tiles of the tab area: the layout references the tabs by ID; the
  // "active tab" is the one shown in the focused tile.
  const tiles = useTiles(tabs.map((x) => x.tabId));
  const activeTab = tiles.activeTab;
  const setActiveTab = tiles.activate;
  const focusedTileRef = useRef('');
  focusedTileRef.current = tiles.focusedTile;
  /** Content area of the focused tile (where a new session opens). */
  const focusedArea = () => document.querySelector(`[data-tile-body="${CSS.escape(focusedTileRef.current)}"]`)?.getBoundingClientRect();
  const [sessions, setSessions] = useState<ExternalSession[]>([]);
  // Connections being opened, with the number of attempts in progress (two
  // quick opens of the same connection: the spinner stays until both end).
  const [openings, setOpenings] = useState<Record<string, number>>({});
  const connecting = useMemo(() => new Set(Object.keys(openings)), [openings]);
  const startOpening = (id: string) => setOpenings((m) => ({ ...m, [id]: (m[id] ?? 0) + 1 }));
  const endOpening = (id: string) =>
    setOpenings(({ [id]: n = 0, ...rest }) => (n > 1 ? { ...rest, [id]: n - 1 } : rest));
  // Last failure to open each connection (detail panel), and of the inventory (tree).
  const [connectErrors, setConnectErrors] = useState<Record<string, string>>({});
  const [inventoryError, setInventoryError] = useState('');
  const [dialog, setDialog] = useState<Dialog>(null);
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null);
  const [sidebar, setSidebar] = useState(300);
  // Notifications history (side panel), and its unread entries.
  const [noticesOpen, setNoticesOpen] = useState(false);
  const { unread } = useNotices();
  useEffect(() => {
    // The toasts move left of the open panel.
    document.body.classList.toggle('notices-open', noticesOpen);
  }, [noticesOpen]);
  const searchRef = useRef<HTMLInputElement>(null);
  // Custom views of the sidebar (the view shown is kept in the settings).
  const views = useViews(settings?.currentView, (id) => setSettings((s) => (s ? { ...s, currentView: id } : s)));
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

  // Data editors with pending changes, by tab (closing such a tab asks first).
  const dirtyTabs = useRef(new Set<string>());
  // Own detach of the database tabs (snapshot and checks first): tab menu, tab dragged out.
  const detachers = useRef(new Map<string, () => void>());
  const tabsRef = useRef<SessionTab[]>([]);
  tabsRef.current = tabs;
  // Tabs added or closed change tabsRef at once: an opening answered before
  // the next render must find its tab (not take it for one closed meanwhile),
  // and one closed must be seen as closed.
  const addTab = (tab: SessionTab) => {
    tabsRef.current = [...tabsRef.current, tab];
    setTabs((list) => [...list, tab]);
  };

  // ------------------------------------------------------------ bootstrap
  const [bootError, setBootError] = useState('');
  const bootstrap = useCallback(() => {
    setBootError('');
    Promise.all([api.settings(), api.state()])
      .then(([s, st]) => {
        setSettings(s);
        setState(st);
      })
      .catch((e) => setBootError(errorMessage(e) || t('app.startup_failed')));
  }, []);
  useEffect(bootstrap, [bootstrap]);

  // The root of each signed-in tenant starts open, like the "PAM" root.
  const tenantKeys = (state?.tenants || []).map((x) => x.key).join(' ');
  useEffect(() => {
    if (tenantKeys) setExpanded((s) => new Set([...s, ...tenantKeys.split(' ').map(tenantRoot)]));
  }, [tenantKeys]);

  useEffect(() => {
    document.documentElement.dataset.theme = settings?.theme || 'dark';
  }, [settings?.theme]);

  // Latest request for the list: an older answer (a partial list asked while
  // the portal was read) never replaces a newer one.
  const listSeq = useRef(0);
  // Latest inventory load (refresh, retry): only its outcome sets or clears the inventory error.
  const loadSeq = useRef(0);
  const loadConnections = useCallback(
    async (refresh: boolean) => {
      setLoading(true);
      const seq = ++listSeq.current;
      const load = ++loadSeq.current;
      try {
        const list = await api.connections(refresh);
        if (load === loadSeq.current) setInventoryError('');
        // Partial lists shown meanwhile: the backend sends the last word itself.
        if (seq !== listSeq.current) return;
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
        if (load !== loadSeq.current) return;
        // Local entries are still returned alongside the error, shown at the top of the tree.
        setInventoryError(errorMessage(e));
        const fallback = ++listSeq.current;
        const list = await api.connections(false).catch(() => null);
        // Neither list: the tree keeps what it shows.
        if (list && fallback === listSeq.current) setConnections(list);
      } finally {
        setLoading(false);
      }
    },
    [],
  );

  const loadSessions = useCallback(() => api.sessions().then((s) => setSessions(s || [])), []);

  useEffect(() => {
    const offs = [
      api.on('sessions:changed', loadSessions),
      // Accounts read so far from a portal (first fetch), or the access
      // workflow read from the vault: the list again, without the skeleton.
      api.on('connections:updated', () => {
        const seq = ++listSeq.current;
        api
          .connections(false)
          .then((list) => seq === listSeq.current && setConnections(list))
          .catch(() => {});
      }),
      api.on('inventory:progress', (p: InventoryProgress) => {
        setInventory((m) => {
          const { [p.tenant]: _, ...rest } = m;
          return p.done ? rest : { ...rest, [p.tenant]: p.read };
        });
      }),
      api.on('rdp:state', (e: RdpStateEvent) => {
        setTabs((list) => list.map((x) => (x.tabId === e.id ? { ...x, status: e.state } : x)));
      }),
      // A detached window closed (re-attached, or closed by the user or the system).
      api.on('rdp:attached', (id: string) => {
        setTabs((list) => list.map((x) => (x.tabId === id ? { ...x, detached: false } : x)));
      }),
      api.on('session:attached', (id: string) => {
        setTabs((list) => list.map((x) => (x.tabId === id ? { ...x, detached: false } : x)));
      }),
      // The command-line client asked from a detached database window.
      api.on('db:open-cli', (tabId: string, db: string) => {
        const tab = tabsRef.current.find((x) => x.tabId === tabId);
        if (tab) openPsqlRef.current(tab.connectionId, db, tab.title);
      }),
      // Settings changed outside the settings dialog (background notice).
      api.on('settings:changed', () => api.settings().then(setSettings).catch(() => {})),
      // System tray menu: a tab to show, a favorite to open.
      // A detached session: its window comes forward.
      api.on('tray:activate', (tabId: string) => {
        const tab = tabsRef.current.find((x) => x.tabId === tabId);
        if (tab?.detached) api.focusDetached(tabId).then((shown) => shown || setActiveTab(tabId)).catch(() => setActiveTab(tabId));
        else setActiveTab(tabId);
      }),
      api.on('tray:connect', (id: string) => {
        const c = connectionsRef.current.find((x) => x.id === id);
        if (c) connectRef.current(c);
      }),
      // Token refreshed by the platform SDK (or signed out): new expiries.
      api.on('auth:tenants', (tenants: TenantInfo[]) => {
        setState((st) => (st && st.loggedIn && tenants.length ? { ...st, tenants, expiresAt: tenants[0].expiresAt } : st));
      }),
      // Connection steps of the tabs and of the connection detail.
      listenConnectStages(),
      // The session window of a PSM tab was closed (by the user or the gateway).
      api.on('psm:closed', (tabId: string) => {
        setTabs((list) => list.map((x) => (x.tabId === tabId && x.kind === 'psm' ? { ...x, status: 'closed' } : x)));
      }),
      api.on('rdp:exit', (info: RdpExit) => {
        if (info.exitCode !== 0) {
          toast('error', t('app.rdp_session_ended_code', { name: info.name, code: info.exitCode }), info.output || undefined, { source: info.name });
        }
      }),
    ];
    return () => offs.forEach((off) => off());
  }, [loadSessions, toast]);

  // The tabs in display order (tiles in reading order): tray and dashboard.
  const ordered = useMemo(() => {
    const byId = new Map(tabs.map((x) => [x.tabId, x]));
    return orderedTabs(tiles.layout).flatMap((id) => (byId.has(id) ? [byId.get(id)!] : []));
  }, [tabs, tiles.layout]);

  // System tray menu: the open tabs, then the favorites (at most 15).
  const trayKey = JSON.stringify([ordered.map((x) => [x.tabId, x.title, !!x.detached]), connections.filter((c) => c.favorite).map((c) => [c.id, c.name])]);
  useEffect(() => {
    if (!state?.loggedIn) return void api.setTray({ sessions: [], favorites: [] }).catch(() => {});
    api
      .setTray({
        sessions: ordered.map((x) => ({ id: x.tabId, label: x.detached ? t('app.tray_detached', { name: x.title }) : x.title })),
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

  const onLoggedIn = () =>
    runAction(toast, t('app.state_failed'), async () => {
      const already = state?.loggedIn;
      setState(await api.state());
      toast('success', t('app.connected_to_pam'), t('app.synchronising_machines'));
      // Another tenant: its machines join the tree.
      if (already) {
        setDialog(null);
        loadConnections(true);
      }
    });

  /** Signing out closes the sessions: asked first when some are open. */
  const confirmSignOut = async (n: number) =>
    n === 0 || ask.confirm({ title: t('app.sign_out'), message: t('app.sign_out_closes_sessions', { n }), confirmLabel: t('app.sign_out'), danger: true });

  // Signs out of one tenant: its tabs are closed, its machines leave the tree.
  const logoutTenant = (key: string) =>
    runAction(toast, t('app.sign_out'), async () => {
      if (!state || state.tenants.length <= 1) return logout();
      const closing = tabs.filter((x) => x.tenant === key);
      if (!(await confirmSignOut(closing.length))) return;
      closing.forEach((x) => closeTabNow(x.tabId));
      await api.logoutTenant(key);
      setState(await api.state());
      await loadConnections(false);
    });

  const logout = () =>
    runAction(toast, t('app.sign_out'), async () => {
      if (!(await confirmSignOut(tabs.length))) return;
      await api.logout();
      dirtyTabs.current.clear();
      tabsRef.current = [];
      setTabs([]);
      tiles.reset();
      setConnections([]);
      setSelectedId(null);
      setState(await api.state());
    });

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
    tabs.filter((x) => x.status === 'connected' || x.status === 'connecting').forEach((x) => s.add(x.connectionId));
    sessions.forEach((x) => s.add(x.connectionId));
    return s;
  }, [tabs, sessions]);

  // What the vault says of the vaulted account shown (its components for the
  // user, what its approval is for): read at once, so that opening it through
  // PSM asks nothing more; the connection is updated with it.
  const applyDetails = useCallback((id: string, d: ConnectionDetails) => {
    setConnections((list) =>
      list.map((x) =>
        x.id === id ? { ...x, psmComponents: d.psmComponents.length ? d.psmComponents.map((cc) => cc.id) : x.psmComponents, approvalScope: d.approvalScope } : x,
      ),
    );
  }, []);
  const applyDetailsRef = useRef(applyDetails);
  useEffect(() => {
    const c = selectedConn;
    if (!c || !isVaultedAccount(c)) return;
    let live = true;
    void connectionDetails(c.id).then((d) => live && d && applyDetails(c.id, d));
    return () => {
      live = false;
    };
  }, [selectedConn?.id, applyDetails]);

  // Access requests (dual control): dialog, "My access requests", PSM justification with a ticket.
  const access = useAccessRequests({
    loggedIn: !!state?.loggedIn,
    connections,
    selected: selectedConn,
    onPortalChange: () => loadConnections(true),
    onOpenConnection: (id) => {
      setSelectedId(id);
      tiles.showHome();
    },
    onPSM: (c) => connect(c, undefined, 'psm'),
  });
  const askJustification = access.askJustification;

  // ------------------------------------------------------------ actions
  const openPsmRef = useRef<
    (c: Connection, component: string, machine: string, reason: string, ticket: { system: string; id: string }, replaceTab?: string) => Promise<void>
  >(undefined);
  const connect = useCallback(
    async (c: Connection, replaceTab?: string, via: 'pam' | 'psm' = 'pam') => {
      // A PSM-only account (website, application…) opens through PSM.
      if (c.protocol === 'psm') via = 'psm';
      // PSM: the connection component among the account's (Reload: the tab's),
      // then the justification, when the platform requires one.
      let component = '';
      const replaced = replaceTab ? tabsRef.current.find((x) => x.tabId === replaceTab) : undefined;
      // What the vault says of a vaulted account (read when it was shown: immediate).
      const vault = () => (isVaultedAccount(c) ? connectionDetails(c.id) : Promise.resolve(null));
      if (via === 'psm') {
        const kept = replaced?.psmComponent;
        let chosen = kept ?? null;
        if (kept === undefined) {
          const d = await vault();
          if (d) applyDetailsRef.current(c.id, d);
          chosen = await choosePsmComponent(ask, c, d);
        }
        if (chosen === null) return;
        component = chosen;
      }
      // A domain account: the machine to log on to (RDP through the gateway,
      // or PSM except for SSH; Reload: the tab's).
      let machine = '';
      if (replaced?.targetMachine !== undefined) machine = replaced.targetMachine;
      else if (via === 'psm' ? c.protocol !== 'ssh' && !/SSH/i.test(component) : c.protocol === 'rdp') {
        const chosen = await chooseMachine(ask, c, await vault());
        if (chosen === null) return;
        machine = chosen;
      }
      let reason = '';
      let ticket = { system: '', id: '' };
      if (via === 'psm' && c.ticketingSystems?.length) {
        // With the asset's ticketing systems: the reason and a ticket.
        const j = await askJustification(c);
        if (!j) return;
        reason = j.reason;
        ticket = { system: j.ticketingSystem, id: j.ticketId };
      } else if (via === 'psm' && c.requireReason) {
        const r = await ask.prompt({ title: t('app.psm_reason_title', { name: c.name }), label: t('app.psm_reason_label'), confirmLabel: t('common.open_session') });
        if (r === null || !r.trim()) return;
        reason = r.trim();
      }
      if (via === 'psm') return openPsmRef.current?.(c, component, machine, reason, ticket, replaceTab);
      const title = machine ? machineTitle(machine, c.name) : c.name;
      startOpening(c.id);
      setConnectErrors(({ [c.id]: _, ...rest }) => rest);
      connectStages.reset({ connectionId: c.id, tabId: replaceTab });
      // Embedded remote desktop: its tab opens right away, in the connecting
      // state, while the MFA caching token is fetched.
      const pending =
        !replaceTab && c.protocol === 'rdp' && !!stateRef.current?.rdpEmbedded && settingsRef.current?.rdpClient !== 'external'
          ? `pending-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`
          : '';
      if (pending) {
        addTab({ kind: 'rdp', tabId: pending, connectionId: c.id, protocol: c.protocol, title, status: 'connecting', tenant: tenantOf(c), targetMachine: machine });
        setActiveTab(pending);
      }
      const dropPending = () => {
        if (!pending) return;
        // Its tile shows another tab (the layout follows the tabs).
        setTabs((list) => list.filter((x) => x.tabId !== pending));
      };
      try {
        // Room available for an embedded RDP session (the focused tile's
        // content minus its toolbar), in physical pixels: Windows scales its
        // UI on HiDPI screens.
        const area = focusedArea();
        // Logical points when configured, or for a server already seen without
        // graphics pipeline (automatic mode).
        const mode = resolutionMode(settingsRef.current);
        const logical = mode === 'logical' || (mode === 'auto' && legacyGraphics.has(c.id));
        const dpr = logical ? 1 : window.devicePixelRatio || 1;
        const width = Math.floor((area?.width || 1280) * dpr) & ~1;
        const height = Math.floor(((area?.height || 800) - 36) * dpr) & ~1;
        const r = await api.connect(c.id, machine, width, height, Math.round(dpr * 100));
        if (r.action === 'rdp-embedded' && pending) {
          const tab: SessionTab = {
            kind: 'rdp', tabId: r.sessionId, connectionId: c.id, protocol: c.protocol, title, status: 'connecting', url: r.url, tenant: tenantOf(c), targetMachine: machine,
          };
          if (!tabsRef.current.some((x) => x.tabId === pending)) {
            // The tab was closed while connecting: so is the session.
            void api.rdpClose(r.sessionId).catch(() => {});
          } else {
            setTabs((list) => list.map((x) => (x.tabId === pending ? tab : x)));
            tiles.rename(pending, r.sessionId);
          }
        } else if (r.action === 'ssh-embedded' || r.action === 'rdp-embedded') {
          dropPending();
          const tab: SessionTab = {
            kind: r.action === 'rdp-embedded' ? 'rdp' : 'ssh',
            tabId: r.sessionId, connectionId: c.id, protocol: c.protocol, title, status: 'connecting', url: r.url, tenant: tenantOf(c),
            targetMachine: r.action === 'rdp-embedded' ? machine : undefined,
          };
          // A reconnection takes the place of the tab it replaces (same tile).
          setTabs((list) => (replaceTab && list.some((x) => x.tabId === replaceTab) ? list.map((x) => (x.tabId === replaceTab ? tab : x)) : [...list, tab]));
          if (replaceTab) tiles.rename(replaceTab, r.sessionId);
          setActiveTab(r.sessionId);
        } else if (r.action === 'db') {
          dropPending();
          setTabs((list) => [...list, { kind: 'db', tabId: r.sessionId, connectionId: c.id, protocol: c.protocol, title: c.name, status: 'connecting', tenant: tenantOf(c) }]);
          setActiveTab(r.sessionId);
        } else if (r.action === 'rdp') {
          dropPending();
          toast('success', t('app.rdp_session', { name: title }), t('app.freerdp_starts_with_pam'), { source: c.name });
        } else {
          dropPending();
          toast('success', t('app.ssh_session', { name: c.name }), t('app.opening_external_terminal'), { source: c.name });
        }
        const now = new Date().toISOString();
        setConnections((list) => list.map((x) => (x.id === c.id ? { ...x, lastUsed: now } : x)));
      } catch (e) {
        // A toast, and the error kept in the detail panel (with Retry).
        const msg = errorMessage(e);
        // Reconnect: the progress was reset under the tab too (its error card).
        connectStages.fail({ connectionId: c.id, tabId: replaceTab }, msg || t('common.error'));
        toast('error', t('app.unable_to_connect_to', { name: c.name }), msg, { source: c.name });
        setConnectErrors((m) => ({ ...m, [c.id]: msg || t('common.error') }));
        if (pending && tabsRef.current.some((x) => x.tabId === pending)) setSelectedId(c.id);
        dropPending();
      } finally {
        endOpening(c.id);
      }
    },
    [toast, ask, askJustification, tiles.rename, setActiveTab],
  );
  connectRef.current = connect;

  /**
   * PSM: the tab opens right away (connecting) while the platform opens the
   * PSM connection, shown in its own session window (the tab follows it);
   * replaceTab (Reload, Retry) asks a new one for the same tab (the gateway
   * request is one-time). The request never reaches the interface.
   */
  const openPsm = async (c: Connection, component: string, machine: string, reason: string, ticket: { system: string; id: string }, replaceTab?: string) => {
    const again = !!replaceTab && tabsRef.current.some((x) => x.tabId === replaceTab);
    const tabId = again ? replaceTab! : `psm-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
    startOpening(c.id);
    setConnectErrors(({ [c.id]: _, ...rest }) => rest);
    connectStages.reset({ connectionId: c.id, tabId });
    if (again) {
      setTabs((list) =>
        list.map((x) => (x.tabId === tabId ? { ...x, status: 'connecting', url: undefined, window: undefined, psmComponent: component, targetMachine: machine } : x)),
      );
    } else {
      const via = component || 'PSM';
      const title = machine ? machineTitle(machine, via) : `${c.name} (${via})`;
      addTab({ kind: 'psm', tabId, connectionId: c.id, protocol: c.protocol, title, status: 'connecting', tenant: tenantOf(c), psmComponent: component, targetMachine: machine });
    }
    setActiveTab(tabId);
    try {
      const r =
        ticket.id || machine
          ? await api.connectPSMTicket(tabId, c.id, reason, component, machine, ticket.system, ticket.id)
          : await api.connectPSM(tabId, c.id, reason, component);
      if (!tabsRef.current.some((x) => x.tabId === tabId)) {
        // Closed meanwhile: its window closes, its request is dropped.
        void api.psmClose(tabId).catch(() => {});
        return;
      }
      setTabs((list) => list.map((x) => (x.tabId === tabId ? { ...x, url: r.url, window: r.window, status: r.window ? 'connected' : 'closed' } : x)));
      const now = new Date().toISOString();
      setConnections((list) => list.map((x) => (x.id === c.id ? { ...x, lastUsed: now } : x)));
    } catch (e) {
      // Closed while connecting: the backend dropped the session, nothing to report.
      if (!tabsRef.current.some((x) => x.tabId === tabId)) return;
      const msg = errorMessage(e) || t('common.error');
      connectStages.fail({ connectionId: c.id, tabId }, msg);
      toast('error', t('app.unable_to_connect_to', { name: c.name }), msg, { source: c.name });
      setConnectErrors((m) => ({ ...m, [c.id]: msg }));
      setTabStatus(tabId, 'error');
    } finally {
      endOpening(c.id);
    }
  };
  openPsmRef.current = openPsm;

  // File transfer tab (SFTP through the gateway) for an SSH connection.
  const openSftp = (c: Connection) => {
    if (c.protocol !== 'ssh') return;
    const tabId = `sftp-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
    setTabs((list) => [...list, { kind: 'sftp', tabId, connectionId: c.id, protocol: c.protocol, title: c.name, status: 'connecting', tenant: tenantOf(c) }]);
    setActiveTab(tabId);
  };

  const toggleFavorite = (c: Connection) =>
    runAction(toast, c.favorite ? t('app.remove_from_favourites') : t('app.add_to_favourites'), async () => {
      const fav = await api.toggleFavorite(c.id);
      setConnections((list) => list.map((x) => (x.id === c.id ? { ...x, favorite: fav } : x)));
    });

  const editEntry = (c: Connection) => {
    if (c.source !== 'local') return;
    setDialog({
      kind: 'entry',
      entry: {
        id: c.id, name: c.name, folder: c.folder, protocol: c.protocol, address: c.address, port: c.port,
        targetUser: c.targetUser, domain: c.domain, networkName: c.networkSource === 'portal' ? c.networkName : '', description: c.description, tenant: c.tenant,
      },
    });
  };

  const deleteEntry = (c: Connection) =>
    runAction(toast, t('app.delete_entry'), async () => {
      if (c.source !== 'local') return;
      if (!(await ask.confirm({ title: t('app.delete_entry'), message: t("app.delete_entry_2", { name: c.name }), confirmLabel: t('common.delete'), danger: true }))) return;
      await api.deleteEntry(c.id);
      views.reload(); // the backend removed it from the views
      setConnections((list) => list.filter((x) => x.id !== c.id));
      setSelectedId((id) => (id === c.id ? null : id));
    });

  // psql (CLI) on a database of a PostgreSQL target, in a terminal tab.
  const openPsql = (connectionId: string, db: string, name: string) => {
    const tabId = `psql-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
    const c = connections.find((x) => x.id === connectionId);
    const tenant = c ? tenantOf(c) : '';
    const cli = c?.protocol === 'mysql' ? 'mysql' : c?.protocol === 'oracle' ? settings?.oraclePath?.split(/[\\/]/).pop() || 'sqlplus' : 'psql';
    setTabs((list) => [...list, { kind: 'psql', tabId, connectionId, protocol: c?.protocol, title: db ? `${name} — ${cli} (${db})` : `${name} — ${cli}`, status: 'connecting', db, tenant }]);
    setActiveTab(tabId);
  };

  const openPsqlRef = useRef(openPsql);
  openPsqlRef.current = openPsql;

  /** Shows a session tab in its own window (no reconnection); false when it failed. */
  const detachTab = async (tab: SessionTab): Promise<boolean> => {
    // The window opens at the size of the tab's pane.
    const area = document.querySelector(`[data-pane="${CSS.escape(tab.tabId)}"]`)?.getBoundingClientRect();
    const w = Math.floor(area?.width || 1280);
    const h = Math.floor(area?.height || 800);
    try {
      if (tab.kind === 'rdp') await api.rdpDetach(tab.tabId, tab.title, w, h);
      else await api.sessionDetach(tab.kind === 'db' ? 'db' : 'ssh', tab.tabId, tab.title, tab.protocol || '', w, h);
      setTabs((x) => x.map((y) => (y.tabId === tab.tabId ? { ...y, detached: true } : y)));
      return true;
    } catch (e) {
      toast('error', t('common.detach'), errorMessage(e), { source: tab.title });
      return false;
    }
  };
  /** Closes the detached window of a tab: the tab shows the session again. */
  const attachTab = (tab: SessionTab) => (tab.kind === 'rdp' ? api.rdpAttach(tab.tabId) : api.sessionAttach(tab.tabId));

  /**
   * Detach asked from the tab menu or by dragging the tab out of the window:
   * the tab's own detach (database tabs) or the window directly; a detached
   * tab brings its window forward. File transfer tabs have no window.
   */
  const requestDetach = (tab: SessionTab) => {
    if (tab.detached) return void api.focusDetached(tab.tabId).catch(() => {});
    if (!canDetach(tab)) {
      const why = detachUnavailable(tab);
      if (why) toast('info', t('common.detach'), why, { source: tab.title });
      return;
    }
    if (tab.kind === 'db') return void detachers.current.get(tab.tabId)?.();
    void detachTab(tab);
  };

  /** Context menu of a session tab: split, move to a neighbour tile, detach, close. */
  const openTabMenu = (tab: SessionTab, x: number, y: number) =>
    setMenu({
      x,
      y,
      items: tabMenuItems(tiles.layout, tab, {
        split: (side) => tiles.split(tab.tabId, side),
        moveTo: (tileId) => tiles.move(tab.tabId, tileId),
        detach: () => requestDetach(tab),
        attach: () => void attachTab(tab),
        close: () => void closeTab(tab.tabId),
      }),
    });

  const closeTabNow = (tabId: string) => {
    const tab = tabs.find((x) => x.tabId === tabId);
    if (tab?.kind === 'rdp' && tab.url) void api.rdpClose(tabId).catch(() => {});
    if (tab?.kind === 'psm') void api.psmClose(tabId).catch(() => {});
    dirtyTabs.current.delete(tabId);
    connectStages.reset({ tabId });
    // Its tile shows another tab, or collapses when it was the last one.
    tabsRef.current = tabsRef.current.filter((x) => x.tabId !== tabId);
    setTabs((list) => list.filter((x) => x.tabId !== tabId));
  };

  /**
   * Closes a tab, after confirmation when a data editor of it has pending
   * changes, or when its session is connected.
   */
  const closeTab = async (tabId: string) => {
    const tab = tabsRef.current.find((x) => x.tabId === tabId);
    if (dirtyTabs.current.has(tabId)) {
      const ok = await ask.confirm({ title: t('db.uncommitted_changes'), message: t('db.pending_changes_will_lost'), confirmLabel: t('db.discard_changes'), danger: true });
      if (!ok) return;
    } else if (tab?.status === 'connected') {
      // "Don't ask again" turns this one off; unsaved changes always ask.
      if (!(await confirmCloseSession(ask, settingsRef.current, tab.title))) return;
    }
    closeTabNow(tabId);
  };

  const setTabStatus = useCallback((tabId: string, status: string) => {
    setTabs((list) => list.map((x) => (x.tabId === tabId ? { ...x, status } : x)));
  }, []);

  const toggleFolder = (id: string) =>
    setExpanded((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });

  // The detail shows in the dashboard, in its tile; the focus stays (new sessions open in the focused tile).
  const selectNode = (node: TreeNode) => {
    setSelectedId(node.id);
    tiles.showHome();
  };

  const newEntryFolder = () => {
    if (selectedConn?.source === 'local') return selectedConn.folder;
    if (selectedId?.startsWith(ROOT_LOCAL + '/')) return selectedId.slice(ROOT_LOCAL.length + 1);
    return '';
  };

  const connActions = {
    connect: (c: Connection, via: 'pam' | 'psm') => connect(c, undefined, via),
    sftp: openSftp,
    psql: (c: Connection, db?: string) => openPsql(c.id, db ?? (settings?.dbDefaultDatabase || 'postgres'), c.name),
    toggleFavorite,
    info: (c: Connection) => setDialog({ kind: 'info', conn: c }),
    setNetwork: (c: Connection) => setDialog({ kind: 'network', conn: c }),
    edit: editEntry,
    remove: deleteEntry,
    requestAccess: access.request,
    addToView: (c: Connection) => addToViewItem(c, views.views, { add: views.addTo, create: (items) => void views.create(items) }),
  };

  /** Context menu of a tree node (selected first), or of a dashboard row (select: false). */
  const openMenu = (e: MenuAnchor, node: TreeNode, select = true) => {
    e.preventDefault();
    if (select) setSelectedId(node.id);
    const items =
      node.kind === 'folder'
        ? folderMenu(node.id, expanded.has(node.id), {
            toggle: () => toggleFolder(node.id),
            newEntry: (folder) => setDialog({ kind: 'entry', entry: emptyEntry(folder) }),
            refresh: () => loadConnections(true),
          })
        : connectionMenu(node.conn, connActions);
    setMenu({ x: e.clientX, y: e.clientY, items });
  };

  // ------------------------------------------------------------ shortcuts
  useShortcuts({
    blocked: !!dialog || !!menu,
    activeTab,
    refresh: () => loadConnections(true),
    focusSearch: () => {
      searchRef.current?.focus();
      searchRef.current?.select();
    },
    newEntry: () => setDialog({ kind: 'entry', entry: emptyEntry(newEntryFolder()) }),
    closeTab,
    splitRight: () => {
      const tile = tileOfTab(tiles.layout, activeTab);
      if (activeTab === HOME || !tile || tile.tabs.length < 2) return false;
      tiles.split(activeTab, 'right');
      return true;
    },
    focusTile: tiles.focusNeighbour,
  });

  // ------------------------------------------------------------ sidebar resize
  const drag = useDragResize();
  const startResize = (e: ReactMouseEvent) => {
    const startX = e.clientX;
    const startW = sidebar;
    drag(e, (ev) => setSidebar(Math.max(220, Math.min(560, startW + ev.clientX - startX))));
  };

  // ------------------------------------------------------------ render
  if (!state || !settings) {
    return (
      <div className="splash">
        {bootError ? (
          <div className="splash-error" role="alert">
            <strong>{t('app.startup_failed')}</strong>
            <div className="alert error">{bootError}</div>
            <button className="btn primary" onClick={bootstrap}>
              <RotateCw size={16} /> {t('common.retry')}
            </button>
          </div>
        ) : (
          <Loader2 className="spin" size={20} />
        )}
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
    return <ViewerRoot bench info={{ kind: 'rdp', sessionId: 'bench', url: state.benchUrl, protocol: 'rdp', title: t("app.test_bench"), width: 1344, height: 800 }} />;
  }

  if (!state.loggedIn) {
    return <Login settings={settings} onLoggedIn={onLoggedIn} version={state.version} />;
  }

  const isMac = state.os === 'darwin';
  const activeCount = activeSessionCount(tabs, sessions);

  const newEntry = () => setDialog({ kind: 'entry', entry: emptyEntry(newEntryFolder()) });
  const focusSearch = () => {
    searchRef.current?.focus();
    searchRef.current?.select();
  };

  /** Content of a tab in its tile's pane (shown: active in its tile; focused: and that tile is focused). */
  const renderPane = (id: string, shown: boolean, focused: boolean) => {
    if (id === HOME) {
      return (
        <div style={{ display: shown ? 'block' : 'none' }} className="dashboard-wrap">
          <Dashboard
            connections={connections}
            selectedConn={selectedConn}
            selectedFolder={selectedFolder}
            sessions={sessions}
            tabs={ordered}
            connecting={connecting}
            errors={connectErrors}
            onConnect={(c) => connect(c)}
            menuFor={(c) => connectionMenu(c, connActions, false)}
            onRowMenu={(e, c) => openMenu(e, { kind: 'conn', id: c.id, conn: c }, false)}
            onSelect={(id) => setSelectedId(id)}
            onDismissError={(id) => setConnectErrors(({ [id]: _, ...rest }) => rest)}
            onKill={(id) => api.killSession(id).catch((e) => toast('error', t('app.session'), errorMessage(e)))}
            onFocusTab={setActiveTab}
            onCloseTab={closeTab}
            onNewEntry={newEntry}
            onFocusSearch={focusSearch}
            onSetNetwork={connActions.setNetwork}
            access={access.actions}
          />
        </div>
      );
    }
    const tab = tabs.find((x) => x.tabId === id);
    if (!tab) return null;
    let body;
    switch (tab.kind) {
      case 'rdp':
        body = (
          <RdpTab
            connectionId={tab.connectionId}
            keyboard={settings.rdpKeyboard === 'unicode' ? 'unicode' : 'scancode'}
            layoutSetting={settings.rdpKeyboardLayout || ''}
            resolution={resolutionMode(settings)}
            initialGraphics={legacyGraphics.has(tab.connectionId) ? 'legacy' : undefined}
            onGraphics={(g) => (g === 'legacy' ? legacyGraphics.add(tab.connectionId) : legacyGraphics.delete(tab.connectionId))}
            tabId={tab.tabId}
            title={tab.title}
            url={tab.url}
            status={tab.status}
            active={shown}
            focused={focused}
            detached={!!tab.detached}
            onStatus={(id: string, s: RdpState, msg: string) => {
              setTabStatus(id, s);
              // A normal end has no message; anything else is an error to report.
              if (s === 'closed' && msg) toast('error', t('app.rdp_session', { name: tab.title }), msg, { source: tab.title });
            }}
            onInfo={(msg) => toast('info', tab.title, msg, { source: tab.title })}
            onDetach={() => void detachTab(tab)}
            onAttach={() => attachTab(tab)}
            onClose={() => closeTab(tab.tabId)}
            onReconnect={() => {
              const c = connections.find((x) => x.id === tab.connectionId);
              if (!c) return;
              void api.rdpClose(tab.tabId).catch(() => {});
              connect(c, tab.tabId);
            }}
          />
        );
        break;
      case 'db':
        body = (
          <DbTab
            tabId={tab.tabId}
            connectionId={tab.connectionId}
            title={tab.title}
            active={shown}
            onStatus={setTabStatus}
            onOpenPsql={(db) => openPsql(tab.connectionId, db, tab.title)}
            onDirty={(d) => (d ? dirtyTabs.current.add(tab.tabId) : dirtyTabs.current.delete(tab.tabId))}
            detached={!!tab.detached}
            onDetach={() => detachTab(tab)}
            onAttach={() => attachTab(tab)}
            registerDetach={(fn) => {
              if (fn) detachers.current.set(tab.tabId, fn);
              else detachers.current.delete(tab.tabId);
            }}
          />
        );
        break;
      case 'psql':
        body = (
          <TerminalTab
            tabId={tab.tabId}
            connectionId={tab.connectionId}
            title={tab.title}
            active={shown}
            focused={focused}
            settings={settings}
            onStatus={setTabStatus}
            start={(cols, rows) => dbapi.psqlStart(tab.tabId, tab.connectionId, tab.db || '', cols, rows)}
            connectingText={t('app.database_mfa_caching_token')}
            protocol={tab.protocol}
            detached={!!tab.detached}
            onDetach={() => void detachTab(tab)}
            onAttach={() => attachTab(tab)}
            onClose={() => closeTab(tab.tabId)}
          />
        );
        break;
      case 'psm':
        body = (
          <PsmTab
            tabId={tab.tabId}
            connectionId={tab.connectionId}
            title={tab.title}
            protocol={tab.protocol}
            status={tab.status}
            url={tab.url}
            window={tab.window}
            active={shown}
            onStatus={setTabStatus}
            onReload={() => {
              const c = connections.find((x) => x.id === tab.connectionId);
              if (c) void connect(c, tab.tabId, 'psm');
            }}
            onRequestAccess={(() => {
              const c = connections.find((x) => x.id === tab.connectionId);
              return c && needsAccessRequest(c) ? () => access.request(c) : undefined;
            })()}
            onClose={() => closeTab(tab.tabId)}
          />
        );
        break;
      case 'sftp':
        body = <SftpTab tabId={tab.tabId} connectionId={tab.connectionId} title={tab.title} active={shown} onStatus={setTabStatus} />;
        break;
      default:
        body = (
          <TerminalTab
            tabId={tab.tabId}
            connectionId={tab.connectionId}
            title={tab.title}
            active={shown}
            focused={focused}
            settings={settings}
            onStatus={setTabStatus}
            protocol={tab.protocol}
            detached={!!tab.detached}
            onDetach={() => void detachTab(tab)}
            onAttach={() => attachTab(tab)}
            onClose={() => closeTab(tab.tabId)}
          />
        );
    }
    return <ToastSource.Provider value={tab.title}>{body}</ToastSource.Provider>;
  };

  return (
    <div className="app">
      <Header
        state={state}
        isMac={isMac}
        loading={loading}
        onNew={newEntry}
        onRefresh={() => loadConnections(true)}
        onSettings={() => setDialog({ kind: 'settings' })}
        onAddTenant={() => setDialog({ kind: 'add-tenant' })}
        onSignOut={logout}
        onSignOutTenant={logoutTenant}
        onAccessRequests={access.openPanel}
        notifications={{ open: noticesOpen, unread, onToggle: () => setNoticesOpen((o) => !o) }}
      />

      <div className="workspace">
        {/* ---------------------------------------------------- navigation */}
        <aside className="sidebar" style={{ width: sidebar }}>
          <ViewsBar views={views} connections={connections} unsure={loading || !!inventoryError} />
          <SearchBox inputRef={searchRef} query={query} onQuery={setQuery} view={view} onView={setView} filters={!views.current} />
          {inventoryError && <InventoryError message={inventoryError} onRetry={() => loadConnections(true)} />}
          {loading && connections.length === 0 ? (
            <TreeSkeleton />
          ) : views.current ? (
            <ViewList
              view={views.current}
              connections={connections}
              loading={loading || !!inventoryError}
              query={query}
              selectedId={selectedId}
              activeSessions={activeSessions}
              connecting={connecting}
              onSelect={(id) => {
                setSelectedId(id);
                tiles.showHome();
              }}
              onOpen={connect}
              onChange={views.update}
              connectionMenu={(c) => connectionMenu(c, connActions)}
              openMenu={(x, y, items) => setMenu({ x, y, items })}
            />
          ) : (
            <NavTree
              nodes={tree}
              expanded={expanded}
              forceOpen={!!query || view !== 'all'}
              selectedId={selectedId}
              activeSessions={activeSessions}
              connecting={connecting}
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
          <TileArea
            tiles={tiles}
            tabs={tabs}
            renderPane={renderPane}
            // The home tab again: back to the home lists (selection cleared).
            onActivate={(id) => {
              if (id === HOME && tiles.isShown(HOME)) setSelectedId(null);
              setActiveTab(id);
            }}
            onClose={closeTab}
            onMenu={openTabMenu}
            onDragOut={requestDetach}
          />
        </main>
      </div>

      <StatusBar
        state={state}
        settings={settings}
        activeCount={activeCount}
        inventoryRead={Object.keys(inventory).length ? Object.values(inventory).reduce((n, x) => n + x, 0) : undefined}
      />

      {noticesOpen && <NotificationsPanel onClose={() => setNoticesOpen(false)} />}
      {menu && <ContextMenu {...menu} onClose={() => setMenu(null)} />}
      {access.elements}

      {dialog?.kind === 'settings' && (
        <SettingsDialog
          settings={settings}
          version={state.version}
          rdpEmbedded={state.rdpEmbedded}
          onClose={() => setDialog(null)}
          onSaved={async (s: Settings) => {
            setSettings(s);
            setDialog(null);
            setState(await api.state());
            loadConnections(false); // default networks
            toast('success', t('app.settings_saved'));
          }}
        />
      )}
      {dialog?.kind === 'add-tenant' && <Login settings={settings} onLoggedIn={onLoggedIn} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'info' && <ConnectionInfoDialog conn={dialog.conn} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'network' && (
        <NetworkDialog
          conn={dialog.conn}
          onClose={() => setDialog(null)}
          onSaved={async () => {
            setDialog(null);
            await loadConnections(false);
          }}
        />
      )}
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
            toast('success', t('app.entry_saved'), e.name, { source: e.name });
          }}
        />
      )}
    </div>
  );
}
