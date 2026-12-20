import { useEffect, useState } from 'react';
import { api, FileSide, Transfer } from '../api';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';

const pending = (x: Transfer) => x.state === 'running' || x.state === 'queued';

/**
 * Transfer queue of a tab, from the backend's progress events; onDone(side,
 * dir) is told when a copy into a folder ends (its pane may need a refresh).
 */
export function useTransfers(tabId: string, onDone: (side: FileSide, destDir: string) => void) {
  const toast = useToast();
  const [transfers, setTransfers] = useState<Transfer[]>([]);

  // Transfer progress; the destination pane is refreshed when a copy ends.
  useEffect(
    () =>
      api.on('xfer:update', (tr: Transfer) => {
        if (tr.tabId !== tabId) return;
        setTransfers((list) => {
          const i = list.findIndex((x) => x.id === tr.id);
          if (i < 0) return [tr, ...list];
          const n = list.slice();
          n[i] = tr;
          return n;
        });
        if (tr.state === 'done' || tr.state === 'error') onDone(tr.direction === 'upload' ? 'remote' : 'local', tr.destDir);
        if (tr.state === 'error') toast('error', t('sftp.transfer', { label: tr.label }), tr.error);
      }),
    [tabId, onDone, toast],
  );

  return {
    transfers,
    /** Running or queued. */
    running: transfers.filter(pending).length,
    clearFinished: () => setTransfers((l) => l.filter(pending)),
  };
}
