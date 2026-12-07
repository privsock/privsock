import { useEffect, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { api, ViewerInfo } from '../api';
import DbTab from './DbTab';
import { DbTabSnapshot, parseSnapshot } from './tab-state';

/**
 * Root of a detached database window: the tab rebuilt from the snapshot the
 * main window saved, on the same engine tab (no new connection). Closing
 * the window gives the tab back to the main window, with its last snapshot.
 */
export default function DetachedDb({ info }: { info: ViewerInfo }) {
  const [snapshot, setSnapshot] = useState<DbTabSnapshot | null | undefined>(undefined);
  useEffect(() => {
    api
      .dbTabStateGet(info.sessionId)
      .then((json) => setSnapshot(parseSnapshot(json)))
      .catch(() => setSnapshot(null));
    api
      .settings()
      .then((s) => (document.documentElement.dataset.theme = s.theme || 'dark'))
      .catch(() => {});
  }, [info.sessionId]);

  if (snapshot === undefined) {
    return (
      <div className="splash">
        <Loader2 className="spin" size={20} />
      </div>
    );
  }
  return (
    <div className="app detached-db" style={{ position: 'relative' }}>
      <DbTab
        tabId={info.sessionId}
        connectionId={snapshot?.connectionId || ''}
        title={info.title}
        active
        onStatus={() => {}}
        onOpenPsql={() => {}}
        window={{ snapshot }}
      />
    </div>
  );
}
