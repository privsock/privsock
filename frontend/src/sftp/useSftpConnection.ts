import { useEffect, useRef, useState } from 'react';
import { api, errorMessage } from '../api';
import { connectStages, useTabProgress } from '../components/connectStages';
import { useLatestRequest } from '../components/useAsync';

export type SftpStatus = 'connecting' | 'connected' | 'closed';

/**
 * SFTP session of a tab: opened on mount and on each retry (onOpen gets the
 * remote home), with its connection steps; closed when the tab goes.
 */
export function useSftpConnection(tabId: string, connectionId: string, onStatus: (tabId: string, status: string) => void, onOpen: (remoteHome: string) => void) {
  const [status, setStatus] = useState<SftpStatus>('connecting');
  const progress = useTabProgress(tabId);
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);

  // Tab closed: a session whose opening answers afterwards is closed then
  // (the backend registers it only when SFTPOpen returns).
  const gone = useRef(false);
  useEffect(() => {
    gone.current = false;
    return () => {
      gone.current = true;
      api.sftpClose(tabId).catch(() => {});
    };
  }, [tabId]);

  // Connection.
  const latest = useLatestRequest();
  useEffect(() => {
    const req = latest.begin();
    setStatus('connecting');
    onStatus(tabId, 'connecting');
    connectStages.reset({ tabId });
    api
      .sftpOpen(tabId, connectionId)
      .then((info) => {
        if (gone.current) return void api.sftpClose(tabId).catch(() => {});
        if (!req.current()) return;
        setStatus('connected');
        onStatus(tabId, 'connected');
        onOpen(info.remoteHome);
      })
      .catch((e) => {
        if (!req.current()) return;
        const msg = errorMessage(e);
        connectStages.fail({ tabId }, msg);
        setStatus('closed');
        setError(msg);
        onStatus(tabId, 'closed');
      });
    return latest.cancel;
  }, [tabId, connectionId, attempt]);

  return { status, progress, error, retry: () => setAttempt((a) => a + 1) };
}
