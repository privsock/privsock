import { useEffect, useRef, useState } from 'react';
import type { Settings, ViewerInfo } from '../api';
import { api } from '../api';
import RdpView, { RdpViewHandle } from './RdpView';
import { RdpToolbar, useDropToSession } from './RdpTab';

/** Root of a detached RDP window (second process of the application). */
export default function ViewerRoot({ info, bench }: { info: ViewerInfo; bench?: boolean }) {
  const view = useRef<RdpViewHandle | null>(null);
  const [status, setStatus] = useState('connecting');
  const [settings, setSettings] = useState<Settings | null>(null);
  const dropFiles = useDropToSession();

  useEffect(() => {
    api.settings().then(setSettings).catch(() => {});
  }, []);
  useEffect(() => {
    document.documentElement.dataset.theme = settings?.theme || 'dark';
  }, [settings?.theme]);

  return (
    <div className="viewer-root">
      <RdpToolbar title={info.title} status={status} view={view} />
      <RdpView ref={view} url={info.url} title={info.title} active onState={(s) => setStatus(s)} onStats={bench ? (r) => api.benchReport(r) : undefined} onFiles={bench ? undefined : dropFiles} />
    </div>
  );
}
