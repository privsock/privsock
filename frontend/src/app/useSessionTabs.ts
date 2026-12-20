// Session tabs of the main window: their list and tiles, opening the tabs
// that need no connection step here (SFTP, command-line clients), closing,
// detaching / re-attaching, and the backend's events about them.
import { MutableRefObject, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api, Connection, errorMessage, ExternalSession, RdpExit, RdpStateEvent, Settings } from '../api';
import { useAsk } from '../components/Ask';
import { confirmCloseSession } from '../components/confirmClose';
import { connectStages, listenConnectStages } from '../components/connectStages';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import type { SessionTab } from '../sessions';
import { canDetach, detachUnavailable } from './tiles/tabMenu';
import { orderedTabs } from './tiles/layout';
import { useTiles } from './tiles/useTiles';

/** A new tab ID: its kind, then something unique. */
export const newTabId = (prefix: string) => `${prefix}-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;

interface Options {
  settingsRef: MutableRefObject<Settings | null>;
  connectionsRef: MutableRefObject<Connection[]>;
  tenantOf: (c: Connection) => string;
}

export function useSessionTabs({ settingsRef, connectionsRef, tenantOf }: Options) {
  const toast = useToast();
  const ask = useAsk();
  const [tabs, setTabs] = useState<SessionTab[]>([]);
  // Tiles of the tab area: the layout references the tabs by ID; the
  // "active tab" is the one shown in the focused tile.
  const tiles = useTiles(tabs.map((x) => x.tabId));
  const setActiveTab = tiles.activate;
  // External client processes (FreeRDP, terminals).
  const [sessions, setSessions] = useState<ExternalSession[]>([]);
  // Data editors with pending changes, by tab (closing such a tab asks first).
  const dirtyTabs = useRef(new Set<string>());
  // Own detach of the database tabs (snapshot and checks first): tab menu, tab dragged out.
  const detachers = useRef(new Map<string, () => void>());
  const tabsRef = useRef<SessionTab[]>([]);
  tabsRef.current = tabs;
  // Tabs added or closed change tabsRef at once: an opening answered before
  // the next render must find its tab (not take it for one closed meanwhile),
  // and one closed must be seen as closed.
  const addTab = useCallback((tab: SessionTab) => {
    tabsRef.current = [...tabsRef.current, tab];
    setTabs((list) => [...list, tab]);
  }, []);
  /** Changes some fields of a tab. */
  const patchTab = useCallback((tabId: string, patch: Partial<SessionTab>) => {
    setTabs((list) => list.map((x) => (x.tabId === tabId ? { ...x, ...patch } : x)));
  }, []);
  const setTabStatus = useCallback((tabId: string, status: string) => patchTab(tabId, { status }), [patchTab]);
  /** Whether a tab is still open (closed tabs leave tabsRef at once). */
  const isOpen = useCallback((tabId: string) => tabsRef.current.some((x) => x.tabId === tabId), []);

  const loadSessions = useCallback(() => api.sessions().then((s) => setSessions(s || [])), []);

  // File transfer tab (SFTP through the gateway) for an SSH connection.
  const openSftp = (c: Connection) => {
    if (c.protocol !== 'ssh') return;
    const tabId = newTabId('sftp');
    setTabs((list) => [...list, { kind: 'sftp', tabId, connectionId: c.id, protocol: c.protocol, title: c.name, status: 'connecting', tenant: tenantOf(c) }]);
    setActiveTab(tabId);
  };

  // psql (CLI) on a database of a PostgreSQL target, in a terminal tab.
  const openPsql = (connectionId: string, db: string, name: string) => {
    const tabId = newTabId('psql');
    const c = connectionsRef.current.find((x) => x.id === connectionId);
    const tenant = c ? tenantOf(c) : '';
    const cli = c?.protocol === 'mysql' ? 'mysql' : c?.protocol === 'oracle' ? settingsRef.current?.oraclePath?.split(/[\\/]/).pop() || 'sqlplus' : 'psql';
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
      patchTab(tab.tabId, { detached: true });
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

  /** Signed out: every tab goes. */
  const clearTabs = () => {
    dirtyTabs.current.clear();
    tabsRef.current = [];
    setTabs([]);
    tiles.reset();
  };

  useEffect(() => {
    const offs = [
      api.on('sessions:changed', loadSessions),
      api.on('rdp:state', (e: RdpStateEvent) => patchTab(e.id, { status: e.state })),
      // A detached window closed (re-attached, or closed by the user or the system).
      api.on('rdp:attached', (id: string) => patchTab(id, { detached: false })),
      api.on('session:attached', (id: string) => patchTab(id, { detached: false })),
      // The command-line client asked from a detached database window.
      api.on('db:open-cli', (tabId: string, db: string) => {
        const tab = tabsRef.current.find((x) => x.tabId === tabId);
        if (tab) openPsqlRef.current(tab.connectionId, db, tab.title);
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
  }, [loadSessions, patchTab, toast]);

  // The tabs in display order (tiles in reading order): tray and dashboard.
  const ordered = useMemo(() => {
    const byId = new Map(tabs.map((x) => [x.tabId, x]));
    return orderedTabs(tiles.layout).flatMap((id) => (byId.has(id) ? [byId.get(id)!] : []));
  }, [tabs, tiles.layout]);

  return {
    tabs,
    setTabs,
    tabsRef,
    ordered,
    tiles,
    setActiveTab,
    sessions,
    loadSessions,
    dirtyTabs,
    detachers,
    addTab,
    patchTab,
    setTabStatus,
    isOpen,
    openSftp,
    openPsql,
    detachTab,
    attachTab,
    requestDetach,
    closeTab,
    closeTabNow,
    clearTabs,
  };
}

export type SessionTabs = ReturnType<typeof useSessionTabs>;
