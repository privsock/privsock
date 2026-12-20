// Connection of a database tab: opens the engine tab (or, from a detached
// window, attaches to it), asks for the Oracle service name, keeps the server
// information and the databases the explorer listed.
import { useEffect, useState } from 'react';
import { errorMessage } from '../api';
import { useAsk } from '../components/Ask';
import { connectStages } from '../components/connectStages';
import { t } from '../i18n';
import { Database, dbapi, ServerInfo } from './dbapi';

export type Status = 'connecting' | 'connected' | 'closed';

export function useDbConnection({
  tabId,
  connectionId,
  inWindow,
  onStatus,
}: {
  tabId: string;
  connectionId: string;
  /** Detached window: attaches to the engine tab instead of opening one (first attempt). */
  inWindow: boolean;
  onStatus: (tabId: string, status: string) => void;
}) {
  const ask = useAsk();
  const [status, setStatus] = useState<Status>('connecting');
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  const [server, setServer] = useState<ServerInfo | null>(null);
  const [databases, setDatabases] = useState<Database[]>([]);
  const [protocol, setProtocol] = useState('');
  const [service, setService] = useState('');

  const markConnected = (info: ServerInfo) => {
    setServer(info);
    setStatus('connected');
    onStatus(tabId, 'connected');
  };

  const markClosed = (msg: string) => {
    setServer(null);
    setStatus('closed');
    setError(msg);
    onStatus(tabId, 'closed');
  };

  /** Asks for the Oracle service name and remembers it; false when canceled. */
  const askService = async (initial: string): Promise<boolean> => {
    const v = await ask.prompt({ title: t('db.oracle_service_title'), label: t('db.oracle_service_label'), initial, placeholder: 'FREEPDB1', confirmLabel: t('db.connect') });
    const name = v?.trim();
    if (!name) return false;
    await dbapi.setService(connectionId, name);
    setService(name);
    return true;
  };

  useEffect(() => {
    let cancelled = false;
    setStatus('connecting');
    setError('');
    onStatus(tabId, 'connecting');
    connectStages.reset({ tabId });
    const fail = (e: unknown) => {
      if (cancelled) return;
      const msg = errorMessage(e);
      connectStages.fail({ tabId }, msg);
      markClosed(msg);
    };
    (async () => {
      // Oracle needs a service name, asked the first time.
      const target = await dbapi.target(connectionId).catch(() => ({ protocol: '', service: '' }));
      if (cancelled) return;
      setProtocol(target.protocol);
      setService(target.service);
      // A detached window attaches to the engine tab already connected.
      if (inWindow && attempt === 0) {
        const info = await dbapi.info(tabId);
        if (cancelled) return;
        markConnected(info);
        return;
      }
      if (target.protocol === 'oracle' && !target.service && !(await askService(''))) {
        fail(t('db.oracle_service_required'));
        return;
      }
      if (cancelled) return;
      const info = await dbapi.open(tabId, connectionId);
      if (cancelled) return;
      markConnected(info);
    })().catch(fail);
    return () => {
      cancelled = true;
    };
  }, [tabId, connectionId, attempt]);

  // The engine tab closes with the tab of the main window (a detached
  // window gives it back instead).
  useEffect(() => () => void (!inWindow && dbapi.close(tabId)), [tabId]);

  const retry = () => setAttempt((a) => a + 1);

  return { status, error, server, databases, setDatabases, protocol, service, askService, retry, markConnected, markClosed };
}
