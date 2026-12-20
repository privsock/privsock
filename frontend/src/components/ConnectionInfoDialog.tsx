// PAM connection strings of a connection, and its MFA caching secret.
import { ReactNode, useState } from 'react';
import { Eye, EyeOff, KeyRound, Loader2, RefreshCw } from 'lucide-react';
import { api, Connection, errorMessage, isDatabase } from '../api';
import { t } from '../i18n';
import { CopyButton } from './CopyButton';
import { IconButton } from './IconButton';
import { Modal } from './Modal';
import { useToast } from './Toasts';
import { useAsync, useLatestRequest } from './useAsync';

function CopyField({ label, value, secret }: { label: string; value: string; secret?: boolean }) {
  const [shown, setShown] = useState(!secret);
  return (
    <label className="field">
      <span>{label}</span>
      <div className="copy-field">
        <input readOnly value={shown ? value : '•'.repeat(Math.min(value.length, 32))} className="mono" />
        {secret && <IconButton icon={shown ? <EyeOff size={16} /> : <Eye size={16} />} label={shown ? t('dialogs.hide') : t('common.show')} onClick={() => setShown(!shown)} />}
        <CopyButton text={value} title={t('common.copy')} />
      </div>
    </label>
  );
}

/**
 * MFA caching secret of a connection, for another client: RDP password
 * (DPA-RDP), SSH key export, database token (DPA-DB); Oracle: the wallet is
 * handled by the application. Fetched only on an explicit click, kept in this
 * component only (gone when the dialog closes), never logged.
 */
function MfaSecretSection({ conn }: { conn: Connection }) {
  const [secret, setSecret] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const toast = useToast();
  // Only the latest request is shown; none after the dialog closed.
  const latest = useLatestRequest();
  const db = conn.protocol === 'postgres' || conn.protocol === 'mysql';

  const fetchSecret = async () => {
    const req = latest.begin();
    setBusy(true);
    setError('');
    try {
      const v = conn.protocol === 'rdp' ? await api.connectionMfaPassword(conn.id) : await api.connectionMfaDbToken(conn.id);
      if (req.current()) setSecret(v);
    } catch (e) {
      if (req.current()) setError(errorMessage(e));
    } finally {
      if (req.current()) setBusy(false);
    }
  };

  const saveKey = async () => {
    setError('');
    try {
      const path = await api.saveConnectionMfaKey(conn.id);
      if (path) toast('success', t('dialogs.ssh_key_saved'), path);
    } catch (e) {
      setError(errorMessage(e));
    }
  };

  let body: ReactNode;
  if (conn.protocol === 'ssh') {
    body = (
      <>
        <p className="muted">{t('dialogs.mfa_ssh_key_hint')}</p>
        <button type="button" className="btn" onClick={saveKey}>
          <KeyRound size={16} /> {t('dialogs.export_ssh_key')}
        </button>
      </>
    );
  } else if (conn.protocol === 'oracle') {
    body = <p className="muted">{t('dialogs.mfa_oracle_wallet_note')}</p>;
  } else {
    const label = db ? t('dialogs.mfa_db_token_label') : t('dialogs.mfa_caching_password_dpa');
    body = (
      <>
        <p className="muted">{db ? t('dialogs.mfa_db_token_hint') : t('dialogs.rdp_password_generated_by')}</p>
        {secret ? (
          <CopyField label={label} value={secret} secret />
        ) : (
          <button type="button" className="btn" onClick={fetchSecret} disabled={busy}>
            {busy ? <Loader2 size={16} className="spin" /> : <KeyRound size={16} />} {db ? t('dialogs.mfa_get_db_token') : t('dialogs.mfa_get_password')}
          </button>
        )}
        {secret && (
          <button type="button" className="btn small ghost" onClick={fetchSecret} disabled={busy}>
            <RefreshCw size={14} className={busy ? 'spin' : ''} /> {db ? t('dialogs.mfa_new_db_token') : t('common.new_password')}
          </button>
        )}
      </>
    );
  }
  return (
    <section className="mfa-section" aria-label={t('dialogs.mfa_caching_section')}>
      <h4>{t('dialogs.mfa_caching_section')}</h4>
      {body}
      {error && <div className="alert error">{error}</div>}
    </section>
  );
}

/** PAM connection strings of a connection (gateway, user string, command line), then its MFA caching secret. */
export default function ConnectionInfoDialog({ conn, onClose }: { conn: Connection; onClose: () => void }) {
  const { data: info, error } = useAsync(() => api.connectionInfo(conn.id), [conn.id]);
  return (
    <Modal
      title={t('dialogs.pam_connection', { name: conn.name })}
      onClose={onClose}
      closeOnBackdrop
      footer={<button className="btn primary" onClick={onClose}>{t('common.close')}</button>}
    >
      {!info && !error && <div className="center-pad"><Loader2 className="spin" /></div>}
      {error && <div className="alert error">{error}</div>}
      {info && (
        <>
          <p className="muted">
            {info.protocol === 'ssh'
              ? t('dialogs.use_these_settings_with')
              : info.protocol === 'postgres'
                ? t('dialogs.use_these_settings_with_postgresql')
                : info.protocol === 'mysql'
                  ? t('dialogs.use_these_settings_with_mysql')
                  : info.protocol === 'oracle'
                    ? t('dialogs.use_these_settings_with_oracle')
                    : t('dialogs.use_these_settings_with_rdp')}
          </p>
          {isDatabase(info.protocol) ? (
            <CopyField
              label={info.protocol === 'mysql' ? t('dialogs.pam_mysql_proxy') : info.protocol === 'oracle' ? t('dialogs.pam_oracle_proxy') : t('dialogs.pam_postgresql_proxy')}
              value={`${info.host}:${info.port}`}
            />
          ) : info.protocol === 'ssh' ? (
            <CopyField label={t('dialogs.pam_ssh_gateway')} value={info.port ? `${info.host}:${info.port}` : info.host} />
          ) : (
            <>
              {info.gateway && <CopyField label={t('dialogs.remote_desktop_gateway_rd')} value={info.gateway} />}
              <CopyField label={t('dialogs.computer')} value={info.host} />
            </>
          )}
          <CopyField label={t("dialogs.username_connection_string")} value={info.username} />
          <CopyField label={t('dialogs.command_line')} value={info.command} />
        </>
      )}
      <MfaSecretSection conn={conn} />
    </Modal>
  );
}
