// Access requests in the detail panel of a connection: approval status,
// "Request access" as the primary action, justification notice.
import { Clock, MessageSquareWarning, MonitorPlay, ShieldCheck } from 'lucide-react';
import { canUsePSM } from '../api';
import type { AccessRequest, Connection } from '../api';
import { t } from '../i18n';
import { approvalOf, approvalState, canRequestAccess, formatDate, needsAccessRequest } from './access';
import { AccessBadge } from './AccessRequestsPanel';
import './access.css';

/** What the detail panel can do with access requests. */
export interface AccessActions {
  /** Most relevant request of a connection (from the last list read). */
  requestFor: (c: Connection) => AccessRequest | undefined;
  request: (c: Connection) => void;
  showRequests: () => void;
  psm: (c: Connection) => void;
}

/**
 * The connection cannot be opened before an approval: the portal says so
 * and no approved request is known yet (the portal's status may lag). A
 * vaulted account only once the vault said the approval is for connecting
 * (approvalScope "connect"): the portal does not tell it from an approval for
 * showing the password (until the vault answers, Open stays and a refused
 * connection offers the request).
 */
export function accessGated(c: Connection, a: AccessActions | undefined): boolean {
  return !!a && (c.accessMethod !== 'vaulted' || c.approvalScope === 'connect') && needsAccessRequest(c) && a.requestFor(c)?.status !== 'approved';
}

/** Primary action of a gated connection: request access, or follow the pending request. */
export function AccessPrimaryButton({ c, a }: { c: Connection; a: AccessActions }) {
  const pending = approvalState(c.approvalStatus) === 'pending' || a.requestFor(c)?.status === 'pending';
  return pending ? (
    <button type="button" className="btn primary" onClick={a.showRequests}>
      <Clock size={16} /> {t('access.my_requests')}
    </button>
  ) : (
    <button type="button" className="btn primary" onClick={() => a.request(c)}>
      <ShieldCheck size={16} /> {t('access.request_access')}
    </button>
  );
}

/** Approval status (badge) and the justification notice of a connection. */
export function AccessNotices({ c, a }: { c: Connection; a: AccessActions }) {
  const portal = approvalOf(c);
  const r = a.requestFor(c);
  const gated = accessGated(c, a);
  let badge = null;
  if (portal !== 'none' || r) {
    const status = r && r.status !== 'canceled' && r.status !== 'unknown' ? r.status : portal;
    const label = status === 'approved' && r?.to ? t('access.status_approved_until', { date: formatDate(r.to) }) : undefined;
    badge = (
      <div className="access-status">
        <span className="muted">{t('access.approval')}</span>
        <AccessBadge status={status === 'none' ? 'unknown' : status} label={label} />
        {r && (
          <button type="button" className="link-btn" onClick={a.showRequests}>
            {t('access.my_requests')}
          </button>
        )}
      </div>
    );
  }
  const psm = canUsePSM(c);
  const request = !gated && canRequestAccess(c) && portal !== 'none';
  return (
    <>
      {badge}
      {c.source === 'pam' && c.requireReason && (
        <div className="access-notice" role="note">
          <MessageSquareWarning size={16} />
          <span className="access-notice-text">
            <strong>{t('access.reason_notice_title')}</strong>
            {psm ? t('access.reason_notice_psm') : t('access.reason_notice')}
          </span>
          <span className="access-notice-actions">
            {psm && (
              <button type="button" className="btn small" onClick={() => a.psm(c)}>
                <MonitorPlay size={14} /> {t('app.open_through_psm')}
              </button>
            )}
            {request && (
              <button type="button" className="btn small" onClick={() => a.request(c)}>
                <ShieldCheck size={14} /> {t('access.request_access')}
              </button>
            )}
          </span>
        </div>
      )}
    </>
  );
}
