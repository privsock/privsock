// State of the PAM sessions of the signed-in tenants (account menu, status bar).
//
// The platform token lives about 15 minutes and the backend renews it before
// it expires (checkToken): its expiry is not shown as a countdown, which read
// as "the session ends in 15 minutes". The interface warns only when the
// renewal failed: the PAM session is over and the user must sign in again.
import type { TenantInfo } from '../api';
import { locale, t } from '../i18n';

export type TokenState = 'active' | 'expired';

export const tokenState = (x: TenantInfo): TokenState => (x.sessionExpired ? 'expired' : 'active');

const time = (iso: string) => new Date(iso).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' });

/** The session in words: renewed automatically (last renewal), or expired. */
export function tokenText(x: TenantInfo): string {
  if (x.sessionExpired) return t('app.pam_session_expired');
  if (x.renewedAt && !isNaN(Date.parse(x.renewedAt))) return t('app.token_renewed_at', { time: time(x.renewedAt) });
  return t('app.token_renewed_automatically');
}

/** Same, prefixed with the tenant (several tenants signed in). */
export function tenantTokenText(x: TenantInfo): string {
  if (x.sessionExpired) return t('app.tenant_pam_session_expired', { tenant: x.subdomain || x.key });
  return tokenText(x);
}
