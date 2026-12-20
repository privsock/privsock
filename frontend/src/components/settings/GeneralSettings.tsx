import { FolderOpen, FileArchive, Trash2 } from 'lucide-react';
import { api, errorMessage } from '../../api';
import { LANGUAGES, t } from '../../i18n';
import { useToast } from '../Toasts';
import type { Settings } from '../../api';
import { Advanced, SettingsTabProps } from './common';

/** Settings → General: appearance, tray, PAM tenant, diagnostics. */
export default function GeneralSettings({ s, set }: SettingsTabProps) {
  return (
    <>
      <h4>{t('dialogs.appearance')}</h4>
      <label className="field">
        <span>{t('dialogs.language')}</span>
        <select value={s.language || ''} onChange={(e) => set('language', e.target.value)}>
          <option value="">{t('dialogs.system_language')}</option>
          {LANGUAGES.map((l) => (
            <option key={l.code} value={l.code}>{l.label}</option>
          ))}
        </select>
      </label>
      <div className="field">
        <span>{t('dialogs.theme')}</span>
        <div className="segmented">
          <button className={s.theme === 'dark' ? 'on' : ''} onClick={() => set('theme', 'dark')}>{t('dialogs.dark')}</button>
          <button className={s.theme === 'light' ? 'on' : ''} onClick={() => set('theme', 'light')}>{t('dialogs.light')}</button>
        </div>
      </div>
      <label className="field">
        <span>{t('dialogs.group_pam_machines_by')}</span>
        <select value={s.groupBy} onChange={(e) => set('groupBy', e.target.value as Settings['groupBy'])}>
          <option value="domain">{t('common.domain')}</option>
          <option value="platform">{t('dialogs.platform_os')}</option>
          <option value="access">{t("dialogs.access_method_vaulted_zsp")}</option>
          <option value="network">{t('dialogs.pam_network')}</option>
          <option value="none">{t('dialogs.no_grouping')}</option>
        </select>
      </label>
      <label className="check">
        <input type="checkbox" checked={!!s.closeToTray} onChange={(e) => set('closeToTray', e.target.checked)} /> {t('dialogs.close_to_tray')}
      </label>
      {s.closeToTray && (
        <label className="check sub">
          <input type="checkbox" checked={!s.trayNoticeDismissed} onChange={(e) => set('trayNoticeDismissed', !e.target.checked)} /> {t('dialogs.tray_notice')}
        </label>
      )}
      <label className="check">
        <input type="checkbox" checked={!!s.confirmCloseSession} onChange={(e) => set('confirmCloseSession', e.target.checked)} /> {t('dialogs.confirm_close_session')}
      </label>
      <Advanced>
      <h4>{t('dialogs.pam_tenant')}</h4>
      <label className="field">
        <span>{t('dialogs.tenant_subdomain_optional')}</span>
        <input value={s.tenantSubdomain} onChange={(e) => set('tenantSubdomain', e.target.value)} spellCheck={false} />
      </label>
      <label className="field">
        <span>{t("common.identity_service_url_optional")}</span>
        <input value={s.identityUrl} onChange={(e) => set('identityUrl', e.target.value)} placeholder={t('common.identity_url_placeholder')} spellCheck={false} />
      </label>

      <DiagnosticsSection s={s} set={set} />
      </Advanced>
    </>
  );
}

/** Diagnostic logs: the option, the logs folder, clearing them, the report. */
function DiagnosticsSection({ s, set }: Pick<SettingsTabProps, 's' | 'set'>) {
  const toast = useToast();
  return (
    <>
      <h4>{t('dialogs.diagnostics')}</h4>
      <label className="check">
        <input type="checkbox" checked={!!s.diagnostics} onChange={(e) => set('diagnostics', e.target.checked)} />{' '}
        {t('dialogs.enable_diagnostic_logs_embedded')}
      </label>
      <p className="hint">
        {t('dialogs.enable_to_reproduce_problem')}
      </p>
      <div className="drive-row">
        <button className="btn small" onClick={() => api.openLogsFolder()}>
          <FolderOpen size={14} /> {t('dialogs.open_folder')}
        </button>
        <button
          className="btn small"
          onClick={() =>
            api
              .clearLogs()
              .then(() => toast('success', t('dialogs.logs_cleared')))
              .catch((e) => toast('error', t('dialogs.diagnostics'), errorMessage(e)))
          }
        >
          <Trash2 size={14} /> {t('dialogs.clear_logs')}
        </button>
        <button
          className="btn small"
          onClick={() =>
            api
              .createDiagnosticReport()
              .then((path) => path && toast('success', t('dialogs.diagnostic_report_created'), path))
              .catch((e) => toast('error', t('dialogs.diagnostics'), errorMessage(e)))
          }
        >
          <FileArchive size={14} /> {t('dialogs.create_report')}
        </button>
      </div>
    </>
  );
}
