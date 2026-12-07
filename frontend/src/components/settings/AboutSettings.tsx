import { t } from '../../i18n';

/** Settings → About. */
export default function AboutSettings({ version }: { version: string }) {
  return (
    <div className="about">
      <h3>Privilege Socket <span className="muted">{version}</span></h3>
      <p>{t("dialogs.rdp_and_ssh_connection")}</p>
      <ul>
        <li>{t('dialogs.mfa_authentication_federated_idp')}</li>
        <li>{t('dialogs.machine_inventory_from_pam')}</li>
        <li>{t('dialogs.mfa_caching_password_and')}</li>
        <li>{t('dialogs.remote_desktop_via_freerdp')}</li>
      </ul>
      <p className="muted">{t('dialogs.built_with_wails_and')}</p>
      <p className="muted">
        © 2026 Jérôme Coste (Kalybus)
        <br />
        {t('dialogs.license_notice')}
      </p>
    </div>
  );
}
