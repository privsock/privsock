import { useEffect, useMemo, useRef, useState } from 'react';
import { Loader2, RotateCw } from 'lucide-react';
import { api, Connection, errorMessage, Settings } from './api';
import Login from './components/Login';
import type { MenuAnchor } from './components/NavTree';
import Dashboard from './components/Dashboard';
import ContextMenu, { MenuItem } from './components/ContextMenu';
import { useToast } from './components/Toasts';
import { runAction } from './components/runAction';
import NotificationsPanel from './components/NotificationsPanel';
import { useNotices } from './components/notifications';
import { useAsk } from './components/Ask';
import { language, t } from './i18n';
import { activeSessionCount } from './sessions';
import { buildTree, findFolder, ROOT_LOCAL, TreeNode, View } from './tree';
import Header from './app/Header';
import TileArea from './app/tiles/TileArea';
import { tabMenuItems } from './app/tiles/tabMenu';
import { HOME, tileOfTab } from './app/tiles/layout';
import StatusBar from './app/StatusBar';
import { useShortcuts } from './app/useShortcuts';
import { connectionMenu, folderMenu } from './app/treeMenus';
import { useAccessRequests } from './access/useAccessRequests';
import { useViews } from './app/views/useViews';
import { addToViewItem } from './app/views/menus';
import { useBootstrap } from './app/useBootstrap';
import { useInventory } from './app/useInventory';
import { useSessionTabs } from './app/useSessionTabs';
import { useConnect } from './app/useConnect';
import { useTray } from './app/useTray';
import SessionPane from './app/SessionPane';
import SidebarPanel from './app/SidebarPanel';
import AppDialogs, { Dialog, emptyEntry, entryFromConnection } from './app/AppDialogs';

export default function App() {
  const toast = useToast();
  const ask = useAsk();
  const { state, reloadState, settings, setSettings, settingsRef, stateRef, bootError, bootstrap, tenantOf } = useBootstrap();
  const [view, setView] = useState<View>('all');
  const [query, setQuery] = useState('');
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [dialog, setDialog] = useState<Dialog>(null);
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null);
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

  const inv = useInventory({
    settingsRef,
    tenantKeys: (state?.tenants || []).map((x) => x.key),
    selectedId,
    onDeleted: (id) => {
      views.reload(); // the backend removed it from the views
      setSelectedId((sel) => (sel === id ? null : sel));
    },
  });
  const { connections, selectedConn, loading, loadConnections } = inv;
  const session = useSessionTabs({ settingsRef, connectionsRef: inv.connectionsRef, tenantOf });
  const { tabs, tiles, setActiveTab, closeTab } = session;
  const activeTab = tiles.activeTab;

  /** Shows a connection's detail in the dashboard, in its tile; the focus stays (new sessions open in the focused tile). */
  const select = (id: string) => {
    setSelectedId(id);
    tiles.showHome();
  };

  // Access requests (dual control): dialog, "My access requests", PSM justification with a ticket.
  const connectRef = useRef<(c: Connection, replaceTab?: string, via?: 'pam' | 'psm') => void>(() => {});
  const access = useAccessRequests({
    loggedIn: !!state?.loggedIn,
    connections,
    selected: selectedConn,
    onPortalChange: () => loadConnections(true),
    onOpenConnection: select,
    onPSM: (c) => connectRef.current(c, undefined, 'psm'),
  });

  const { connect, connecting, connectErrors, dismissError } = useConnect({
    stateRef,
    settingsRef,
    tenantOf,
    session,
    askJustification: access.askJustification,
    applyDetails: inv.applyDetails,
    patchConnection: inv.patchConnection,
    select: setSelectedId,
  });
  connectRef.current = connect;

  useTray({
    loggedIn: !!state?.loggedIn,
    ordered: session.ordered,
    connections,
    tabsRef: session.tabsRef,
    connectionsRef: inv.connectionsRef,
    setActiveTab,
    connect: (c) => connect(c),
  });

  useEffect(() => {
    if (state?.loggedIn) {
      loadConnections(true);
      session.loadSessions();
    }
  }, [state?.loggedIn]);

  const onLoggedIn = () =>
    runAction(toast, t('app.state_failed'), async () => {
      const already = state?.loggedIn;
      await reloadState();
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
      closing.forEach((x) => session.closeTabNow(x.tabId));
      await api.logoutTenant(key);
      await reloadState();
      await loadConnections(false);
    });

  const logout = () =>
    runAction(toast, t('app.sign_out'), async () => {
      if (!(await confirmSignOut(tabs.length))) return;
      await api.logout();
      session.clearTabs();
      inv.setConnections([]);
      setSelectedId(null);
      await reloadState();
    });

  // ------------------------------------------------------------ derived
  const tree = useMemo(
    () => buildTree(connections, settings?.groupBy || 'domain', view, query),
    [connections, settings?.groupBy, view, query, language()],
  );
  const selectedFolder = selectedId && !selectedConn ? findFolder(tree, selectedId) : null;
  const localFolders = useMemo(
    () => Array.from(new Set(connections.filter((c) => c.source === 'local' && c.folder).map((c) => c.folder))).sort(),
    [connections],
  );
  const activeSessions = useMemo(() => {
    const s = new Set<string>();
    tabs.filter((x) => x.status === 'connected' || x.status === 'connecting').forEach((x) => s.add(x.connectionId));
    session.sessions.forEach((x) => s.add(x.connectionId));
    return s;
  }, [tabs, session.sessions]);
  const connOf = (connectionId: string) => connections.find((x) => x.id === connectionId);

  // ------------------------------------------------------------ actions
  const newEntryFolder = () => {
    if (selectedConn?.source === 'local') return selectedConn.folder;
    if (selectedId?.startsWith(ROOT_LOCAL + '/')) return selectedId.slice(ROOT_LOCAL.length + 1);
    return '';
  };
  const newEntry = () => setDialog({ kind: 'entry', entry: emptyEntry(newEntryFolder()) });
  const focusSearch = () => {
    searchRef.current?.focus();
    searchRef.current?.select();
  };

  const connActions = {
    connect: (c: Connection, via: 'pam' | 'psm') => connect(c, undefined, via),
    sftp: session.openSftp,
    psql: (c: Connection, db?: string) => session.openPsql(c.id, db ?? (settings?.dbDefaultDatabase || 'postgres'), c.name),
    toggleFavorite: inv.toggleFavorite,
    info: (c: Connection) => setDialog({ kind: 'info', conn: c }),
    setNetwork: (c: Connection) => setDialog({ kind: 'network', conn: c }),
    edit: (c: Connection) => {
      if (c.source === 'local') setDialog({ kind: 'entry', entry: entryFromConnection(c) });
    },
    remove: inv.deleteEntry,
    requestAccess: access.request,
    addToView: (c: Connection) => addToViewItem(c, views.views, { add: views.addTo, create: (items) => void views.create(items) }),
  };

  /** Context menu of a tree node (selected first), or of a dashboard row (select: false). */
  const openMenu = (e: MenuAnchor, node: TreeNode, selectIt = true) => {
    e.preventDefault();
    if (selectIt) setSelectedId(node.id);
    const items =
      node.kind === 'folder'
        ? folderMenu(node.id, inv.expanded.has(node.id), {
            toggle: () => inv.toggleFolder(node.id),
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
    focusSearch,
    newEntry,
    closeTab,
    splitRight: () => {
      const tile = tileOfTab(tiles.layout, activeTab);
      if (activeTab === HOME || !tile || tile.tabs.length < 2) return false;
      tiles.split(activeTab, 'right');
      return true;
    },
    focusTile: tiles.focusNeighbour,
  });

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

  if (!state.loggedIn) {
    return <Login settings={settings} onLoggedIn={onLoggedIn} version={state.version} />;
  }

  /** Content of a tab in its tile's pane (shown: active in its tile; focused: and that tile is focused). */
  const renderPane = (id: string, shown: boolean, focused: boolean) => {
    if (id === HOME) {
      return (
        <div style={{ display: shown ? 'block' : 'none' }} className="dashboard-wrap">
          <Dashboard
            connections={connections}
            selectedConn={selectedConn}
            selectedFolder={selectedFolder}
            sessions={session.sessions}
            tabs={session.ordered}
            connecting={connecting}
            errors={connectErrors}
            onConnect={(c) => connect(c)}
            menuFor={(c) => connectionMenu(c, connActions, false)}
            onRowMenu={(e, c) => openMenu(e, { kind: 'conn', id: c.id, conn: c }, false)}
            onSelect={(id) => setSelectedId(id)}
            onDismissError={dismissError}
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
    return (
      <SessionPane
        tab={tab}
        shown={shown}
        focused={focused}
        settings={settings}
        session={session}
        conn={connOf(tab.connectionId)}
        reconnect={(c, tabId, via) => void connect(c, tabId, via)}
        requestAccess={access.request}
      />
    );
  };

  return (
    <div className="app">
      <Header
        state={state}
        isMac={state.os === 'darwin'}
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
        <SidebarPanel
          views={views}
          connections={connections}
          tree={tree}
          loading={loading}
          inventoryError={inv.inventoryError}
          onRetry={() => loadConnections(true)}
          searchRef={searchRef}
          query={query}
          onQuery={setQuery}
          view={view}
          onView={setView}
          expanded={inv.expanded}
          onToggle={inv.toggleFolder}
          selectedId={selectedId}
          onSelect={select}
          activeSessions={activeSessions}
          connecting={connecting}
          onOpen={connect}
          connectionMenu={(c) => connectionMenu(c, connActions)}
          onTreeMenu={openMenu}
          openMenu={(x, y, items) => setMenu({ x, y, items })}
        />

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
            onMenu={(tab, x, y) =>
              setMenu({
                x,
                y,
                items: tabMenuItems(tiles.layout, tab, {
                  split: (side) => tiles.split(tab.tabId, side),
                  moveTo: (tileId) => tiles.move(tab.tabId, tileId),
                  detach: () => session.requestDetach(tab),
                  attach: () => void session.attachTab(tab),
                  close: () => void closeTab(tab.tabId),
                }),
              })
            }
            onDragOut={session.requestDetach}
          />
        </main>
      </div>

      <StatusBar
        state={state}
        settings={settings}
        activeCount={activeSessionCount(tabs, session.sessions)}
        inventoryRead={Object.keys(inv.inventory).length ? Object.values(inv.inventory).reduce((n, x) => n + x, 0) : undefined}
      />

      {noticesOpen && <NotificationsPanel onClose={() => setNoticesOpen(false)} />}
      {menu && <ContextMenu {...menu} onClose={() => setMenu(null)} />}
      {access.elements}

      <AppDialogs
        dialog={dialog}
        onClose={() => setDialog(null)}
        state={state}
        settings={settings}
        folders={localFolders}
        onLoggedIn={onLoggedIn}
        onSettingsSaved={async (s: Settings) => {
          setSettings(s);
          setDialog(null);
          await reloadState();
          loadConnections(false); // default networks
          toast('success', t('app.settings_saved'));
        }}
        onNetworkSaved={async () => {
          setDialog(null);
          await loadConnections(false);
        }}
        onEntrySaved={async (e) => {
          setDialog(null);
          await loadConnections(false);
          setSelectedId(e.id);
          inv.setExpanded((s) => new Set(s).add(ROOT_LOCAL));
          toast('success', t('app.entry_saved'), e.name, { source: e.name });
        }}
      />
    </div>
  );
}
