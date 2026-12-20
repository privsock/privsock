// System tray menu: what it shows (the open tabs, then the favourites) and
// its clicks.
import { MutableRefObject, useEffect, useRef } from 'react';
import { api, Connection } from '../api';
import { t } from '../i18n';
import type { SessionTab } from '../sessions';

interface Options {
  loggedIn: boolean;
  /** Tabs in display order. */
  ordered: SessionTab[];
  connections: Connection[];
  tabsRef: MutableRefObject<SessionTab[]>;
  connectionsRef: MutableRefObject<Connection[]>;
  setActiveTab: (tabId: string) => void;
  connect: (c: Connection) => void;
}

export function useTray({ loggedIn, ordered, connections, tabsRef, connectionsRef, setActiveTab, connect }: Options) {
  // The open tabs, then the favorites (at most 15).
  const trayKey = JSON.stringify([ordered.map((x) => [x.tabId, x.title, !!x.detached]), connections.filter((c) => c.favorite).map((c) => [c.id, c.name])]);
  useEffect(() => {
    if (!loggedIn) return void api.setTray({ sessions: [], favorites: [] }).catch(() => {});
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
  }, [trayKey, loggedIn]);

  const latest = useRef({ setActiveTab, connect });
  latest.current = { setActiveTab, connect };
  useEffect(() => {
    const offs = [
      // A tab to show; a detached session: its window comes forward.
      api.on('tray:activate', (tabId: string) => {
        const { setActiveTab } = latest.current;
        const tab = tabsRef.current.find((x) => x.tabId === tabId);
        if (tab?.detached) api.focusDetached(tabId).then((shown) => shown || setActiveTab(tabId)).catch(() => setActiveTab(tabId));
        else setActiveTab(tabId);
      }),
      // A favorite to open.
      api.on('tray:connect', (id: string) => {
        const c = connectionsRef.current.find((x) => x.id === id);
        if (c) latest.current.connect(c);
      }),
    ];
    return () => offs.forEach((off) => off());
  }, []);
}
