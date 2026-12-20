import { useRef } from 'react';
import { RefreshCw, X } from 'lucide-react';
import type { AccessRequest, AccessRequestList, Connection } from '../api';
import { useAsk } from '../components/Ask';
import { Modal } from '../components/Modal';
import { locale, t } from '../i18n';
import { formatDate, formatDetails, formatPeriod, accessStatusLabel, statusTone } from './access';
import './access.css';

export function AccessBadge({ status, label }: { status: Parameters<typeof statusTone>[0]; label?: string }) {
  return <span className={`access-badge tone-${statusTone(status)}`}>{label ?? accessStatusLabel(status)}</span>;
}

/** Requests that can still be canceled. */
const cancelable = (r: AccessRequest) => r.status === 'pending' || r.status === 'approved';

function RequestRow({ r, conn, several, onCancel, onOpen }: { r: AccessRequest; conn?: Connection; several: boolean; onCancel: () => void; onOpen?: () => void }) {
  const details = formatDetails(r.details);
  const raw = [r.state, r.result].filter((x) => x && x.toUpperCase() !== 'UNKNOWN').join(' · ');
  return (
    <li className="access-row">
      <div className="access-row-head">
        <AccessBadge status={r.status} />
        {onOpen ? (
          <button type="button" className="link-btn access-row-target" onClick={onOpen}>
            {conn?.name || r.target}
          </button>
        ) : (
          <span className="access-row-target">{conn?.name || r.target || r.id}</span>
        )}
        <span className="muted access-row-sub">
          {[r.account, conn && r.target !== conn.name ? r.target : '', r.source === 'zsp' ? t('access.source_zsp') : t('access.source_vault'), several ? r.tenant : '']
            .filter(Boolean)
            .join(' · ')}
        </span>
        {cancelable(r) && (
          <button type="button" className="btn small" onClick={onCancel}>
            <X size={14} /> {t('access.cancel_request')}
          </button>
        )}
      </div>
      <dl className="kv access-kv">
        {(r.from || r.to) && (
          <div className="kv-row">
            <dt>{t('access.period')}</dt>
            <dd>{formatPeriod(r)}</dd>
          </div>
        )}
        {r.reason && (
          <div className="kv-row">
            <dt>{t('access.reason')}</dt>
            <dd>{r.reason}</dd>
          </div>
        )}
        {r.approvers.length > 0 && (
          <div className="kv-row">
            <dt>{t('access.approvers')}</dt>
            <dd>{r.approvers.join(', ')}</dd>
          </div>
        )}
        {r.created && (
          <div className="kv-row">
            <dt>{t('access.created')}</dt>
            <dd>{formatDate(r.created)}</dd>
          </div>
        )}
        {raw && raw.toLowerCase() !== r.status && (
          <div className="kv-row">
            <dt>{t('access.platform_status')}</dt>
            <dd>{raw}</dd>
          </div>
        )}
      </dl>
      {details.length > 0 && (
        <details className="access-details">
          <summary>{t('access.details')}</summary>
          <dl className="kv access-kv">
            {details.map((d) => (
              <div key={d.key} className="kv-row">
                <dt>{d.label}</dt>
                <dd>{d.value}</dd>
              </div>
            ))}
          </dl>
        </details>
      )}
    </li>
  );
}

/**
 * "My access requests": the user's requests of every signed-in tenant, with
 * their status, period and target; pending and approved ones can be
 * canceled. The list is refreshed by its owner (every 30 s while open).
 */
export default function AccessRequestsPanel({
  list,
  loading,
  updatedAt,
  connections,
  onRefresh,
  onCancel,
  onOpenConnection,
  onClose,
}: {
  list: AccessRequestList | null;
  loading: boolean;
  updatedAt: Date | null;
  connections: Connection[];
  onRefresh: () => void;
  onCancel: (r: AccessRequest, reason: string) => Promise<void>;
  onOpenConnection?: (id: string) => void;
  onClose: () => void;
}) {
  const ask = useAsk();
  const reasonRef = useRef('');
  const several = new Set(list?.requests.map((r) => r.tenant)).size > 1;

  const cancel = async (r: AccessRequest) => {
    reasonRef.current = '';
    const target = connections.find((c) => c.id === r.connectionId)?.name || r.target || r.id;
    const ok = await ask.confirm({
      title: t('access.cancel_request'),
      message: (
        <>
          <p>{t('access.cancel_confirm', { target })}</p>
          {/* Only the access requests service takes a reason. */}
          {r.source === 'zsp' && (
            <label className="field">
              <span>{t('access.cancel_reason')}</span>
              <input onChange={(e) => (reasonRef.current = e.target.value)} spellCheck={false} />
            </label>
          )}
        </>
      ),
      confirmLabel: t('access.cancel_request'),
      danger: true,
    });
    if (ok) await onCancel(r, reasonRef.current.trim());
  };

  return (
    <Modal title={t('access.my_requests')} size="lg" onClose={onClose} closeOnBackdrop>
      <div className="access-toolbar">
        <span className="muted">{updatedAt ? t('access.updated_at', { time: updatedAt.toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit', second: '2-digit' }) }) : ''}</span>
        <span className="spacer" />
        <button type="button" className="btn small" onClick={onRefresh} disabled={loading}>
          <RefreshCw size={14} className={loading ? 'spin' : ''} /> {t('common.refresh')}
        </button>
      </div>
      {list?.errors.map((e) => (
        <div key={e} className="alert error" role="alert">
          {t('access.list_failed')} — {e}
        </div>
      ))}
      {!list ? (
        <p className="muted">{t('access.loading')}</p>
      ) : list.requests.length === 0 ? (
        <p className="muted">{t('access.empty')}</p>
      ) : (
        <ul className="access-list">
          {list.requests.map((r) => {
            const conn = connections.find((c) => c.id === r.connectionId);
            return (
              <RequestRow
                key={`${r.tenant}:${r.source}:${r.id}`}
                r={r}
                conn={conn}
                several={several}
                onCancel={() => cancel(r)}
                onOpen={conn && onOpenConnection ? () => onOpenConnection(conn.id) : undefined}
              />
            );
          })}
        </ul>
      )}
    </Modal>
  );
}
