import { AlertTriangle } from 'lucide-react';
import type { AppState, Settings } from '../api';
import { t } from '../i18n';
import { tenantTokenText, tokenText } from './tokens';

/**
 * Status bar, kept minimal: active sessions, warnings (PAM session expired —
 * its token could not be renewed —, external RDP client missing), version.
 */
export default function StatusBar({ state, settings, activeCount }: { state: AppState; settings: Settings; activeCount: number }) {
  const expired = state.tenants.filter((x) => x.sessionExpired);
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
      {expired.map((x) => (
        <span key={x.key} className="status-item danger" role="status">
          <AlertTriangle size={14} /> {state.tenants.length > 1 ? tenantTokenText(x) : tokenText(x)}
        </span>
      ))}
      <span className="status-item muted" title={t('app.version_git_commit')}>{state.version}</span>
    </footer>
  );
}
