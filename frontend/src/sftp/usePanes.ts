import { useCallback, useEffect, useRef, useState } from 'react';
import { api, errorMessage, FileSide } from '../api';
import { useLatestRequest } from '../components/useAsync';
import { emptyPane, PaneState, withListing } from './selection';

/**
 * The two panes of a file transfer tab: their listings (a slow listing never
 * replaces a newer one of the same pane) and selections. The local pane is
 * listed at once; it does not depend on the connection.
 */
export function usePanes(tabId: string) {
  const [panes, setPanes] = useState<Record<FileSide, PaneState>>({ local: emptyPane(), remote: emptyPane() });
  // Latest state, for the handlers called between renders (transfer events, confirmations).
  const panesRef = useRef(panes);
  panesRef.current = panes;

  const setPane = useCallback((side: FileSide, f: (p: PaneState) => PaneState) => setPanes((all) => ({ ...all, [side]: f(all[side]) })), []);

  // Per-pane latest request: a slow listing must not replace a newer one.
  const local = useLatestRequest();
  const remote = useLatestRequest();

  const load = useCallback(
    async (side: FileSide, dir: string, keepSelection = false) => {
      const req = (side === 'local' ? local : remote).begin();
      setPane(side, (p) => ({ ...p, loading: true, error: '' }));
      try {
        const listing = await api.filesList(tabId, side, dir);
        if (!req.current()) return;
        setPane(side, (p) => withListing(p, listing, keepSelection));
      } catch (e) {
        if (!req.current()) return;
        setPane(side, (p) => ({ ...p, loading: false, error: errorMessage(e) }));
      }
    },
    [tabId],
  );

  const refresh = useCallback(
    (side: FileSide) => load(side, panesRef.current[side].listing?.path || '', true),
    [load],
  );

  useEffect(() => {
    load('local', '');
  }, [load]);

  return { panes, panesRef, setPane, load, refresh };
}
