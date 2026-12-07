// Expiry of the platform tokens of the signed-in tenants (account menu, status bar).
import { useEffect, useState } from 'react';
import type { TenantInfo } from '../api';
import { locale, t } from '../i18n';

/** Below this, the expiry is shown as a warning. */
export const TOKEN_WARN_MS = 15 * 60_000;

export type TokenState = 'ok' | 'soon' | 'expired' | 'unknown';

export function tokenState(expiresAt: string, now: number): TokenState {
  const at = Date.parse(expiresAt);
  if (!expiresAt || isNaN(at)) return 'unknown';
  if (at <= now) return 'expired';
  return at - now < TOKEN_WARN_MS ? 'soon' : 'ok';
}

const minutesLeft = (expiresAt: string, now: number) => Math.max(1, Math.ceil((Date.parse(expiresAt) - now) / 60_000));

/** Expiry of a token in words: valid until, expiring in n min, expired. */
export function tokenText(x: TenantInfo, now: number): string {
  switch (tokenState(x.expiresAt, now)) {
    case 'expired':
      return t('app.token_expired');
    case 'soon':
      return t('app.token_expires_in', { n: minutesLeft(x.expiresAt, now) });
    case 'ok':
      return t('app.token_valid_until', { time: new Date(x.expiresAt).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' }) });
    default:
      return '';
  }
}

/** Same, prefixed with the tenant (several tenants signed in). */
export function tenantTokenText(x: TenantInfo, now: number): string {
  const tenant = x.subdomain || x.key;
  switch (tokenState(x.expiresAt, now)) {
    case 'expired':
      return t('app.tenant_token_expired', { tenant });
    case 'soon':
      return t('app.tenant_token_expires_in', { tenant, n: minutesLeft(x.expiresAt, now) });
    default:
      return tokenText(x, now);
  }
}

/** Current time, refreshed every interval (expiry countdowns). */
export function useNow(intervalMs = 30_000): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), intervalMs);
    return () => window.clearInterval(id);
  }, [intervalMs]);
  return now;
}
