import { t } from '../../i18n';
import { Advanced, SettingsTabProps } from './common';

/** Settings → Databases: PostgreSQL defaults, proxy encryption, command-line clients. */
export default function DbSettings({ s, set }: SettingsTabProps) {
  return (
    <>
      <h4>PostgreSQL</h4>
      <div className="form-grid">
        <label className="field">
          <span>{t('dialogs.database_opened_by_default')}</span>
          <input value={s.dbDefaultDatabase} onChange={(e) => set('dbDefaultDatabase', e.target.value)} placeholder="postgres" spellCheck={false} />
        </label>
        <label className="field">
          <span>{t('dialogs.rows_kept_per_result')}</span>
          <input type="number" min={10} value={s.dbMaxRows} onChange={(e) => set('dbMaxRows', parseInt(e.target.value) || 500)} />
        </label>
      </div>
      <Advanced>
      <div className="field">
        <span>{t('dialogs.proxy_connection_encryption')}</span>
        <div className="segmented">
          <button className={s.dbSslMode !== 'require' ? 'on' : ''} onClick={() => set('dbSslMode', 'verify-full')}>{t('dialogs.verified_tls')}</button>
          <button className={s.dbSslMode === 'require' ? 'on' : ''} onClick={() => set('dbSslMode', 'require')}>{t('dialogs.tls_without_verification')}</button>
        </div>
      </div>
      <p className="hint">{t('dialogs.pam_database_proxy_presents')}</p>
      <h4>{t('dialogs.command_line')}</h4>
      <label className="field">
        <span>{t('dialogs.psql_client')}</span>
        <input className="mono" value={s.psqlPath} onChange={(e) => set('psqlPath', e.target.value)} placeholder="psql" spellCheck={false} />
      </label>
      <p className="hint">{t('dialogs.psql_16_or_later')}</p>
      <label className="field">
        <span>{t('dialogs.mysql_client')}</span>
        <input className="mono" value={s.mysqlPath || ''} onChange={(e) => set('mysqlPath', e.target.value)} placeholder="mysql" spellCheck={false} />
      </label>
      <p className="hint">{t('dialogs.mysql_client_hint')}</p>
      <label className="field">
        <span>{t('dialogs.oracle_client')}</span>
        <input className="mono" value={s.oraclePath || ''} onChange={(e) => set('oraclePath', e.target.value)} placeholder="sqlplus" spellCheck={false} />
      </label>
      <p className="hint">{t('dialogs.oracle_client_hint')}</p>
      </Advanced>
    </>
  );
}
