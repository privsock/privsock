import { ArrowLeft, ArrowRight, CheckCircle2, X } from 'lucide-react';
import type { Transfer } from '../api';
import { IconButton } from '../components/IconButton';
import { t } from '../i18n';
import { formatSize } from './format';

/** Transfers of the tab: progress, Cancel while running or queued, Clear completed. */
export default function TransferQueue({ transfers, onCancel, onClear }: { transfers: Transfer[]; onCancel: (id: string) => void; onClear: () => void }) {
  if (!transfers.length) return null;
  const finished = transfers.some((x) => x.state !== 'running' && x.state !== 'queued');
  return (
    <div className="transfer-queue">
      <div className="queue-header">
        <span>{t('sftp.transfers')}</span>
        <span className="spacer" />
        {finished && (
          <button className="btn small ghost" onClick={onClear}>
            {t('sftp.clear_completed')}
          </button>
        )}
      </div>
      <div className="queue-list">
        {transfers.map((tr) => {
          const pct = tr.total ? Math.min(100, (tr.done / tr.total) * 100) : tr.state === 'done' ? 100 : 0;
          return (
            <div key={tr.id} className={`queue-row ${tr.state}`}>
              <span className="queue-dir" title={tr.direction === 'upload' ? t('sftp.upload') : t('sftp.download')}>
                {tr.direction === 'upload' ? <ArrowRight size={14} /> : <ArrowLeft size={14} />}
              </span>
              <span className="queue-name" title={`${tr.label} → ${tr.destDir}`}>
                {tr.label} <span className="muted">→ {tr.destDir}</span>
              </span>
              <span className="queue-progress">
                <span style={{ width: `${pct}%` }} />
              </span>
              <span className="queue-info">
                {tr.state === 'queued' && t('common.pending')}
                {tr.state === 'running' && `${formatSize(tr.done)} / ${formatSize(tr.total)}`}
                {tr.state === 'done' && (
                  <>
                    <CheckCircle2 size={14} /> {formatSize(tr.total)}
                  </>
                )}
                {tr.state === 'error' && <span title={tr.error}>{t('sftp.failed')}</span>}
                {tr.state === 'canceled' && t('sftp.cancelled')}
              </span>
              {(tr.state === 'running' || tr.state === 'queued') && <IconButton small icon={<X size={14} />} label={t('common.cancel')} onClick={() => onCancel(tr.id)} />}
            </div>
          );
        })}
      </div>
    </div>
  );
}
