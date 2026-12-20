// Moving a database tab between windows (detached window, main window again)
// on the same engine tab, and disconnecting it: the interface travels as a
// snapshot (tab-state.ts), the consoles keep their backend connection
// (handedOff) when they leave a window.
import { MutableRefObject, useEffect, useRef } from 'react';
import { api, errorMessage } from '../api';
import { useAsk } from '../components/Ask';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import { dbapi, ServerInfo } from './dbapi';
import type { ExplorerHandle, ExplorerState } from './Explorer';
import { ConsoleState, DbTabSnapshot, handedOff, InnerTab, parseSnapshot, withoutTransactions } from './tab-state';

/** The interface state of the tab that the snapshot carries. */
export interface TabUiState {
  tabsRef: MutableRefObject<InnerTab[]>;
  setTabs: (tabs: InnerTab[]) => void;
  current: string | null;
  setCurrent: (id: string | null) => void;
  selectedDb: string | null;
  setSelectedDb: (db: string | null) => void;
  consoleCount: MutableRefObject<number>;
  width: number;
  setWidth: (w: number) => void;
  explorer: MutableRefObject<ExplorerHandle | null>;
  explorerInit: MutableRefObject<ExplorerState | undefined>;
  /** Remounts the explorer and the inner tabs with their restored state. */
  setGen: (f: (g: number) => number) => void;
  /** Snapshot accessors of the consoles, by console ID. */
  consoleStates: MutableRefObject<Map<string, () => ConsoleState>>;
  /** A data editor has pending changes. */
  anyDirty: boolean;
}

export function useDbTabMove({
  tabId,
  connectionId,
  inWindow,
  detached,
  onDetach,
  registerDetach,
  ui,
  markConnected,
  markClosed,
}: {
  tabId: string;
  connectionId: string;
  /** Detached window: the snapshot it was rebuilt from. */
  inWindow?: { snapshot: DbTabSnapshot | null };
  detached?: boolean;
  onDetach?: () => Promise<boolean>;
  registerDetach?: (detach: (() => void) | null) => void;
  ui: TabUiState;
  markConnected: (info: ServerInfo) => void;
  markClosed: (msg: string) => void;
}) {
  const toast = useToast();
  const ask = useAsk();
  const { tabsRef, setTabs, current, setCurrent, selectedDb, setSelectedDb, consoleCount, width, setWidth, explorer, explorerInit, setGen, consoleStates, anyDirty } = ui;

  useEffect(() => {
    // The consoles of the snapshot are this window's now.
    for (const x of inWindow?.snapshot?.tabs ?? []) if (x.kind === 'console') handedOff.delete(x.consoleId);
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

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
      if (info) markConnected(info);
      else markClosed(t('db.database_connection_closed'));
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

  return { disconnect, detach, reattach };
}
