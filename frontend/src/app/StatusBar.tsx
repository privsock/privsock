import { AlertTriangle } from 'lucide-react';
import type { AppState, Settings } from '../api';
import { t } from '../i18n';
import { tenantTokenText, tokenState, tokenText, useNow } from './tokens';

/**
 * Status bar, kept minimal: active sessions, warnings (token about to expire
 * or expired, external RDP client missing), version.
 */
export default function StatusBar({ state, settings, activeCount }: { state: AppState; settings: Settings; activeCount: number }) {
  const now = useNow();
  const expiring = state.tenants.filter((x) => {
    const st = tokenState(x.expiresAt, now);
    return st === 'soon' || st === 'expired';
  });
  // The external FreeRDP client only matters when it is used instead of the embedded engine.
  const freerdpMissing = (!state.rdpEmbedded || settings.rdpClient === 'external') && !state.freerdp;
  return (
    <footer className="statusbar">
      <span className="status-item">{t('app.active_session_s', { n: activeCount })}</span>
      {freerdpMissing && (
        <span className="status-item warn" title={state.freerdpError}>
          <AlertTriangle size={14} /> {t('app.freerdp_not_found')}
        </span>
      )}
      <span className="spacer" />
      {expiring.map((x) => (
        <span key={x.key} className={`status-item ${tokenState(x.expiresAt, now) === 'expired' ? 'danger' : 'warn'}`} role="status">
          <AlertTriangle size={14} /> {state.tenants.length > 1 ? tenantTokenText(x, now) : tokenText(x, now)}
        </span>
      ))}
      <span className="status-item muted" title={t('app.version_git_commit')}>{state.version}</span>
    </footer>
  );
}
