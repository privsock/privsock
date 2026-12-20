// Opening a connection: the questions first (PSM component, machine of a
// domain account, justification), then the session through the gateway or
// PSM, with its tab, progress and failure.
import { MutableRefObject, useCallback, useMemo, useRef, useState } from 'react';
import { api, AppState, Connection, ConnectionDetails, errorMessage, isVaultedAccount, Settings } from '../api';
import type { Justification } from '../access/useAccessRequests';
import { Ask, useAsk } from '../components/Ask';
import { connectStages } from '../components/connectStages';
import { chooseMachine, machineTitle } from '../components/targetMachine';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import { choosePsmComponent, connectionDetails } from '../psm/psmComponent';
import { legacyGraphics, resolutionMode } from '../rdp/resolution';
import type { SessionTab } from '../sessions';
import { newTabId, SessionTabs } from './useSessionTabs';

type Via = 'pam' | 'psm';

/** What a connection is opened with, once the user answered. */
export interface ConnectParams {
  via: Via;
  /** PSM connection component ('' = the default). */
  component: string;
  /** Machine a domain account logs on to ('' = its address). */
  machine: string;
  reason: string;
  ticket: { system: string; id: string };
}

/**
 * Asks what opening a connection needs: through PSM, the connection
 * component among the account's (Reload: the tab's), then the machine of a
 * domain account (RDP through the gateway, or PSM except for SSH; Reload:
 * the tab's), then the justification when the platform requires one. null
 * when the user cancelled.
 */
export async function resolveConnectParams(
  c: Connection,
  via: Via,
  replaced: SessionTab | undefined,
  q: { ask: Ask; askJustification: (c: Connection) => Promise<Justification | null>; applyDetails: (id: string, d: ConnectionDetails) => void },
): Promise<ConnectParams | null> {
  // A PSM-only account (website, application…) opens through PSM.
  if (c.protocol === 'psm') via = 'psm';
  let component = '';
  // What the vault says of a vaulted account (read when it was shown: immediate).
  const vault = () => (isVaultedAccount(c) ? connectionDetails(c.id) : Promise.resolve(null));
  if (via === 'psm') {
    const kept = replaced?.psmComponent;
    let chosen = kept ?? null;
    if (kept === undefined) {
      const d = await vault();
      if (d) q.applyDetails(c.id, d);
      chosen = await choosePsmComponent(q.ask, c, d);
    }
    if (chosen === null) return null;
    component = chosen;
  }
  let machine = '';
  if (replaced?.targetMachine !== undefined) machine = replaced.targetMachine;
  else if (via === 'psm' ? c.protocol !== 'ssh' && !/SSH/i.test(component) : c.protocol === 'rdp') {
    const chosen = await chooseMachine(q.ask, c, await vault());
    if (chosen === null) return null;
    machine = chosen;
  }
  let reason = '';
  let ticket = { system: '', id: '' };
  if (via === 'psm' && c.ticketingSystems?.length) {
    // With the asset's ticketing systems: the reason and a ticket.
    const j = await q.askJustification(c);
    if (!j) return null;
    reason = j.reason;
    ticket = { system: j.ticketingSystem, id: j.ticketId };
  } else if (via === 'psm' && c.requireReason) {
    const r = await q.ask.prompt({ title: t('app.psm_reason_title', { name: c.name }), label: t('app.psm_reason_label'), confirmLabel: t('common.open_session') });
    if (r === null || !r.trim()) return null;
    reason = r.trim();
  }
  return { via, component, machine, reason, ticket };
}

interface Options {
  stateRef: MutableRefObject<AppState | null>;
  settingsRef: MutableRefObject<Settings | null>;
  tenantOf: (c: Connection) => string;
  session: SessionTabs;
  askJustification: (c: Connection) => Promise<Justification | null>;
  applyDetails: (id: string, d: ConnectionDetails) => void;
  patchConnection: (id: string, patch: Partial<Connection>) => void;
  /** Selects a connection (a failed embedded RDP opening shows its error in the detail). */
  select: (id: string) => void;
}

export function useConnect({ stateRef, settingsRef, tenantOf, session, askJustification, applyDetails, patchConnection, select }: Options) {
  const toast = useToast();
  const ask = useAsk();
  const { tabsRef, tiles, setActiveTab, addTab, setTabs, patchTab, isOpen } = session;
  // Connections being opened, with the number of attempts in progress (two
  // quick opens of the same connection: the spinner stays until both end).
  const [openings, setOpenings] = useState<Record<string, number>>({});
  const connecting = useMemo(() => new Set(Object.keys(openings)), [openings]);
  // Last failure to open each connection (detail panel).
  const [connectErrors, setConnectErrors] = useState<Record<string, string>>({});
  const dismissError = useCallback((id: string) => setConnectErrors(({ [id]: _, ...rest }) => rest), []);
  // Latest callbacks, for connect (memoized: passed to the tree).
  const latest = useRef({ askJustification, applyDetails, patchConnection, select, tenantOf });
  latest.current = { askJustification, applyDetails, patchConnection, select, tenantOf };

  /** An attempt starts: the spinner, the previous failure and progress cleared. */
  const beginAttempt = (id: string, tabId?: string) => {
    setOpenings((m) => ({ ...m, [id]: (m[id] ?? 0) + 1 }));
    dismissError(id);
    connectStages.reset({ connectionId: id, tabId });
  };
  const endAttempt = (id: string) => setOpenings(({ [id]: n = 0, ...rest }) => (n > 1 ? { ...rest, [id]: n - 1 } : rest));
  /** An attempt failed: the step marked failed, a toast, and the error kept in the detail panel (with Retry). */
  const reportFailure = (c: Connection, tabId: string | undefined, msg: string) => {
    const shown = msg || t('common.error');
    connectStages.fail({ connectionId: c.id, tabId }, shown);
    toast('error', t('app.unable_to_connect_to', { name: c.name }), msg, { source: c.name });
    setConnectErrors((m) => ({ ...m, [c.id]: shown }));
  };
  const used = (c: Connection) => latest.current.patchConnection(c.id, { lastUsed: new Date().toISOString() });

  /** Room available for an embedded RDP session, in physical pixels (Windows scales its UI on HiDPI screens). */
  const rdpSize = (c: Connection) => {
    // The focused tile's content minus its toolbar.
    const area = document.querySelector(`[data-tile-body="${CSS.escape(tiles.focusedTile)}"]`)?.getBoundingClientRect();
    // Logical points when configured, or for a server already seen without
    // graphics pipeline (automatic mode).
    const mode = resolutionMode(settingsRef.current);
    const logical = mode === 'logical' || (mode === 'auto' && legacyGraphics.has(c.id));
    const dpr = logical ? 1 : window.devicePixelRatio || 1;
    return { width: Math.floor((area?.width || 1280) * dpr) & ~1, height: Math.floor(((area?.height || 800) - 36) * dpr) & ~1, scale: Math.round(dpr * 100) };
  };
  const rdpSizeRef = useRef(rdpSize);
  rdpSizeRef.current = rdpSize;

  /**
   * PSM: the tab opens right away (connecting) while the platform opens the
   * PSM connection, shown in its own session window (the tab follows it);
   * replaceTab (Reload, Retry) asks a new one for the same tab (the gateway
   * request is one-time). The request never reaches the interface.
   */
  const openPsm = async (c: Connection, { component, machine, reason, ticket }: ConnectParams, replaceTab?: string) => {
    const again = !!replaceTab && isOpen(replaceTab);
    const tabId = again ? replaceTab! : newTabId('psm');
    beginAttempt(c.id, tabId);
    if (again) {
      patchTab(tabId, { status: 'connecting', url: undefined, window: undefined, psmComponent: component, targetMachine: machine });
    } else {
      const via = component || 'PSM';
      const title = machine ? machineTitle(machine, via) : `${c.name} (${via})`;
      addTab({ kind: 'psm', tabId, connectionId: c.id, protocol: c.protocol, title, status: 'connecting', tenant: latest.current.tenantOf(c), psmComponent: component, targetMachine: machine });
    }
    setActiveTab(tabId);
    try {
      const r =
        ticket.id || machine
          ? await api.connectPSMTicket(tabId, c.id, reason, component, machine, ticket.system, ticket.id)
          : await api.connectPSM(tabId, c.id, reason, component);
      if (!isOpen(tabId)) {
        // Closed meanwhile: its window closes, its request is dropped.
        void api.psmClose(tabId).catch(() => {});
        return;
      }
      patchTab(tabId, { url: r.url, window: r.window, status: r.window ? 'connected' : 'closed' });
      used(c);
    } catch (e) {
      // Closed while connecting: the backend dropped the session, nothing to report.
      if (!isOpen(tabId)) return;
      reportFailure(c, tabId, errorMessage(e) || t('common.error'));
      patchTab(tabId, { status: 'error' });
    } finally {
      endAttempt(c.id);
    }
  };
  const openPsmRef = useRef(openPsm);
  openPsmRef.current = openPsm;

  /** Opens a connection (replaceTab: Reconnect / Reload of that tab). */
  const connect = useCallback(
    async (c: Connection, replaceTab?: string, via: Via = 'pam') => {
      const replaced = replaceTab ? tabsRef.current.find((x) => x.tabId === replaceTab) : undefined;
      const p = await resolveConnectParams(c, via, replaced, { ask, askJustification: latest.current.askJustification, applyDetails: latest.current.applyDetails });
      if (!p) return;
      if (p.via === 'psm') return openPsmRef.current(c, p, replaceTab);
      const { machine } = p;
      const title = machine ? machineTitle(machine, c.name) : c.name;
      const tenant = latest.current.tenantOf(c);
      beginAttempt(c.id, replaceTab);
      // Embedded remote desktop: its tab opens right away, in the connecting
      // state, while the MFA caching token is fetched.
      const pending = !replaceTab && c.protocol === 'rdp' && !!stateRef.current?.rdpEmbedded && settingsRef.current?.rdpClient !== 'external' ? newTabId('pending') : '';
      if (pending) {
        addTab({ kind: 'rdp', tabId: pending, connectionId: c.id, protocol: c.protocol, title, status: 'connecting', tenant, targetMachine: machine });
        setActiveTab(pending);
      }
      const dropPending = () => {
        if (!pending) return;
        // Its tile shows another tab (the layout follows the tabs).
        setTabs((list) => list.filter((x) => x.tabId !== pending));
      };
      try {
        const size = rdpSizeRef.current(c);
        const r = await api.connect(c.id, machine, size.width, size.height, size.scale);
        if (r.action === 'rdp-embedded' && pending) {
          const tab: SessionTab = { kind: 'rdp', tabId: r.sessionId, connectionId: c.id, protocol: c.protocol, title, status: 'connecting', url: r.url, tenant, targetMachine: machine };
          if (!isOpen(pending)) {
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
            tabId: r.sessionId, connectionId: c.id, protocol: c.protocol, title, status: 'connecting', url: r.url, tenant,
            targetMachine: r.action === 'rdp-embedded' ? machine : undefined,
          };
          // A reconnection takes the place of the tab it replaces (same tile).
          setTabs((list) => (replaceTab && list.some((x) => x.tabId === replaceTab) ? list.map((x) => (x.tabId === replaceTab ? tab : x)) : [...list, tab]));
          if (replaceTab) tiles.rename(replaceTab, r.sessionId);
          setActiveTab(r.sessionId);
        } else if (r.action === 'db') {
          dropPending();
          setTabs((list) => [...list, { kind: 'db', tabId: r.sessionId, connectionId: c.id, protocol: c.protocol, title: c.name, status: 'connecting', tenant }]);
          setActiveTab(r.sessionId);
        } else if (r.action === 'rdp') {
          dropPending();
          toast('success', t('app.rdp_session', { name: title }), t('app.freerdp_starts_with_pam'), { source: c.name });
        } else {
          dropPending();
          toast('success', t('app.ssh_session', { name: c.name }), t('app.opening_external_terminal'), { source: c.name });
        }
        used(c);
      } catch (e) {
        // Reconnect: the progress was reset under the tab too (its error card).
        reportFailure(c, replaceTab, errorMessage(e));
        if (pending && isOpen(pending)) latest.current.select(c.id);
        dropPending();
      } finally {
        endAttempt(c.id);
      }
    },
    [toast, ask, tiles.rename, setActiveTab],
  );

  return { connect, connecting, connectErrors, dismissError };
}
