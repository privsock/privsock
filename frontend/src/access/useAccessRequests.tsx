import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api, errorMessage } from '../api';
import type { AccessRequest, AccessRequestList, AccessStatus, Connection } from '../api';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import { approvalState, canRequestAccess, formatPeriod, requestFor } from './access';
import type { AccessActions } from './AccessParts';
import AccessRequestDialog, { JustificationDialog } from './AccessRequestDialog';
import AccessRequestsPanel from './AccessRequestsPanel';

/** Refresh period of the list while "My access requests" is open. */
export const ACCESS_POLL_MS = 30_000;

export type Justification = { reason: string; ticketingSystem: string; ticketId: string };

const requestKey = (r: AccessRequest) => `${r.tenant}\u0000${r.source}\u0000${r.id}`;

interface Options {
  loggedIn: boolean;
  connections: Connection[];
  /** Connection shown in the detail panel: its request is read when it needs an approval. */
  selected: Connection | null;
  /** The portal's approval statuses may have changed (request approved or sent): reload the connections. */
  onPortalChange: () => void;
  /** A connection chosen in the list. */
  onOpenConnection: (id: string) => void;
  /** Opens a connection through PSM (justification notice). */
  onPSM: (c: Connection) => void;
}

/**
 * State of the access requests: the user's requests (read when the panel
 * opens, every 30 s while it is open, and when a connection needing an
 * approval is shown), the request dialog, the panel, and the PSM
 * justification with a ticket. A request turning approved is announced
 * (toast) and reloads the connections.
 */
export function useAccessRequests({ loggedIn, connections, selected, onPortalChange, onOpenConnection, onPSM }: Options) {
  const toast = useToast();
  const [list, setList] = useState<AccessRequestList | null>(null);
  const [loading, setLoading] = useState(false);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const [panel, setPanel] = useState(false);
  const [requestConn, setRequestConn] = useState<Connection | null>(null);
  const [justify, setJustify] = useState<{ conn: Connection; resolve: (v: Justification | null) => void } | null>(null);
  const justifyRef = useRef(justify);
  justifyRef.current = justify;

  // Statuses of the previous read, to notice approvals; null before the first one.
  const previous = useRef<Map<string, AccessStatus> | null>(null);
  const lastRead = useRef(0);
  const inflight = useRef(false);
  const generation = useRef(0);
  const connectionsRef = useRef(connections);
  connectionsRef.current = connections;
  const onPortalChangeRef = useRef(onPortalChange);
  onPortalChangeRef.current = onPortalChange;
  const onPSMRef = useRef(onPSM);
  onPSMRef.current = onPSM;

  const nameOf = (r: AccessRequest) => connectionsRef.current.find((c) => c.id === r.connectionId)?.name || r.target || r.id;

  // Asked while a read is in flight (a cancel, a manual refresh): read again
  // once it is done, the answer in flight may predate the change.
  const again = useRef(false);
  const refreshRef = useRef<() => Promise<void>>(async () => {});
  const refresh = useCallback(async () => {
    if (inflight.current) {
      again.current = true;
      return;
    }
    inflight.current = true;
    const gen = generation.current;
    setLoading(true);
    try {
      const l = await api.accessRequests();
      if (gen !== generation.current) return; // signed out meanwhile
      const before = previous.current;
      if (before) {
        const changed = (r: AccessRequest, s: AccessStatus) => r.status === s && before.has(requestKey(r)) && before.get(requestKey(r)) !== s;
        const approved = l.requests.filter((r) => changed(r, 'approved'));
        approved.forEach((r) => toast('success', t('access.request_approved', { target: nameOf(r) }), formatPeriod(r) || undefined));
        l.requests.filter((r) => changed(r, 'rejected')).forEach((r) => toast('warning', t('access.request_rejected', { target: nameOf(r) })));
        if (approved.length) onPortalChangeRef.current();
      }
      previous.current = new Map(l.requests.map((r) => [requestKey(r), r.status]));
      lastRead.current = Date.now();
      setList(l);
      setUpdatedAt(new Date());
    } catch (e) {
      if (gen === generation.current) setList((cur) => ({ requests: cur?.requests ?? [], errors: [errorMessage(e)] }));
    } finally {
      inflight.current = false;
      setLoading(false);
      if (again.current) {
        again.current = false;
        if (gen === generation.current) void refreshRef.current();
      }
    }
  }, [toast]);
  refreshRef.current = refresh;

  // Signed out: everything is forgotten.
  useEffect(() => {
    if (loggedIn) return;
    generation.current++;
    previous.current = null;
    lastRead.current = 0;
    setList(null);
    setUpdatedAt(null);
    setPanel(false);
    setRequestConn(null);
    // A connection waiting for its justification goes no further.
    justifyRef.current?.resolve(null);
    setJustify(null);
  }, [loggedIn]);

  // While the panel is open: read now, then every 30 s.
  useEffect(() => {
    if (!panel) return;
    refresh();
    const timer = setInterval(refresh, ACCESS_POLL_MS);
    return () => clearInterval(timer);
  }, [panel, refresh]);

  // A connection needing an approval is shown: its request (status, period).
  const watched = selected && approvalState(selected.approvalStatus) !== 'none' && canRequestAccess(selected) ? selected.id : '';
  useEffect(() => {
    if (watched && loggedIn && Date.now() - lastRead.current > ACCESS_POLL_MS) refresh();
  }, [watched, loggedIn, refresh]);

  const cancel = useCallback(
    async (r: AccessRequest, reason: string) => {
      try {
        await api.cancelAccessRequest(r, reason);
        toast('success', t('access.canceled'), nameOf(r));
      } catch (e) {
        toast('error', t('access.cancel_failed'), errorMessage(e));
      }
      await refresh();
    },
    [refresh, toast],
  );

  const created = (conn: Connection, r: AccessRequest) => {
    setRequestConn(null);
    toast('success', t('access.request_sent'), conn.name);
    // Followed from now on: its approval will be announced.
    if (!previous.current) previous.current = new Map();
    previous.current.set(requestKey(r), r.status);
    setList((cur) => ({ requests: [r, ...(cur?.requests ?? []).filter((x) => requestKey(x) !== requestKey(r))], errors: cur?.errors ?? [] }));
    // The portal's status of the target may now be "pending".
    onPortalChangeRef.current();
  };

  /** Justification and ticket of a PSM connection (null: canceled). */
  const askJustification = useCallback((conn: Connection) => new Promise<Justification | null>((resolve) => setJustify({ conn, resolve })), []);

  const requests = list?.requests;
  const actions: AccessActions = useMemo(
    () => ({
      requestFor: (c: Connection) => (requests ? requestFor(requests, c.id) : undefined),
      request: (c: Connection) => setRequestConn(c),
      showRequests: () => setPanel(true),
      psm: (c: Connection) => onPSMRef.current(c),
    }),
    [requests],
  );

  const elements = (
    <>
      {requestConn && <AccessRequestDialog conn={requestConn} onClose={() => setRequestConn(null)} onCreated={(r) => created(requestConn, r)} />}
      {panel && (
        <AccessRequestsPanel
          list={list}
          loading={loading}
          updatedAt={updatedAt}
          connections={connections}
          onRefresh={refresh}
          onCancel={cancel}
          onOpenConnection={(id) => {
            setPanel(false);
            onOpenConnection(id);
          }}
          onClose={() => setPanel(false)}
        />
      )}
      {justify && (
        <JustificationDialog
          conn={justify.conn}
          onDone={(v) => {
            justify.resolve(v);
            setJustify(null);
          }}
        />
      )}
    </>
  );

  return { elements, actions, refresh, openPanel: () => setPanel(true), request: (c: Connection) => setRequestConn(c), askJustification };
}
