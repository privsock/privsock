import { FormEvent, ReactNode, useEffect, useId, useRef, useState } from 'react';
import { Database as DatabaseIcon, Eye, EyeOff, KeyRound, Loader2, Monitor, RefreshCw, SquareTerminal } from 'lucide-react';
import { api, Connection, ConnectionInfo, Entry, errorMessage, isDatabase, TenantInfo } from '../api';
import { useToast } from './Toasts';
import { defaultPort } from './icons';
import { t } from '../i18n';
import { Modal } from './Modal';
import { CopyButton } from './CopyButton';

function CopyField({ label, value, secret }: { label: string; value: string; secret?: boolean }) {
  const [shown, setShown] = useState(!secret);
  return (
    <label className="field">
      <span>{label}</span>
      <div className="copy-field">
        <input readOnly value={shown ? value : '•'.repeat(Math.min(value.length, 32))} className="mono" />
        {secret && (
          <button
            type="button"
            className="icon-btn"
            onClick={() => setShown(!shown)}
            title={shown ? t('dialogs.hide') : t('common.show')}
            aria-label={shown ? t('dialogs.hide') : t('common.show')}
          >
            {shown ? <EyeOff size={16} /> : <Eye size={16} />}
          </button>
        )}
        <CopyButton text={value} title={t('common.copy')} />
      </div>
    </label>
  );
}

// ------------------------------------------------------------------ MFA caching secrets

/**
 * MFA caching secret of a connection, for another client: RDP password
 * (DPA-RDP), SSH key export, database token (DPA-DB); Oracle: the wallet is
 * handled by the application. Fetched only on an explicit click, kept in this
 * component only (gone when the dialog closes), never logged.
 */
export function MfaSecretSection({ conn }: { conn: Connection }) {
  const [secret, setSecret] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const toast = useToast();
  // Only the latest request is shown; none after the dialog closed.
  const request = useRef(0);
  useEffect(
    () => () => {
      request.current = -1;
    },
    [],
  );
  const db = conn.protocol === 'postgres' || conn.protocol === 'mysql';

  const fetchSecret = async () => {
    const id = ++request.current;
    setBusy(true);
    setError('');
    try {
      const v = conn.protocol === 'rdp' ? await api.connectionMfaPassword(conn.id) : await api.connectionMfaDbToken(conn.id);
      if (request.current === id) setSecret(v);
    } catch (e) {
      if (request.current === id) setError(errorMessage(e));
    } finally {
      if (request.current === id) setBusy(false);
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

// ------------------------------------------------------------------ connection strings

export function ConnectionInfoDialog({ conn, onClose }: { conn: Connection; onClose: () => void }) {
  const [info, setInfo] = useState<ConnectionInfo | null>(null);
  const [error, setError] = useState('');
  useEffect(() => {
    let alive = true;
    api
      .connectionInfo(conn.id)
      .then((i) => alive && setInfo(i))
      .catch((e) => alive && setError(errorMessage(e)));
    return () => {
      alive = false;
    };
  }, [conn.id]);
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

// ------------------------------------------------------------------ local entry editor

/** Tenant as shown to the user: its full domain. */
export const tenantLabel = (x: TenantInfo) => (x.platformDomain ? `${x.subdomain || x.key}.${x.platformDomain}` : x.subdomain || x.key);

export function EntryDialog({ entry, folders, tenants, onClose, onSaved }: { entry: Entry; folders: string[]; tenants: TenantInfo[]; onClose: () => void; onSaved: (e: Entry) => void }) {
  const [e, setE] = useState<Entry>(entry);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const saving = useRef(false);
  const formId = useId();
  const set = <K extends keyof Entry>(k: K, v: Entry[K]) => setE({ ...e, [k]: v });

  // Enter in a field submits; a second submission waits for the first (no duplicate entry).
  const save = async (ev?: FormEvent) => {
    ev?.preventDefault();
    if (saving.current) return;
    saving.current = true;
    setBusy(true);
    setError('');
    try {
      onSaved(await api.saveEntry(e));
    } catch (err) {
      setError(errorMessage(err));
      saving.current = false;
      setBusy(false);
    }
  };

  const protocolButton = (p: Entry['protocol'], icon: React.ReactNode, label: string) => (
    <button type="button" className={e.protocol === p ? 'on' : ''} aria-pressed={e.protocol === p} onClick={() => set('protocol', p)}>
      {icon} {label}
    </button>
  );

  return (
    <Modal
      title={entry.id ? t('dialogs.edit_entry') : t('dialogs.new_entry')}
      onClose={onClose}
      footer={
        <>
          <span className="spacer" />
          <button type="button" className="btn" onClick={onClose}>{t('common.cancel')}</button>
          <button type="submit" form={formId} className="btn primary" disabled={busy}>
            {busy && <Loader2 size={16} className="spin" />} {t('dialogs.save')}
          </button>
        </>
      }
    >
      <form
        id={formId}
        onSubmit={save}
        onKeyDown={(ev) => {
          // Enter in a field submits (implicit submission does not reach the
          // footer button in every engine).
          if (ev.key === 'Enter' && (ev.target as HTMLElement).tagName === 'INPUT' && !ev.nativeEvent.isComposing) {
            ev.preventDefault();
            save();
          }
        }}
      >
        <div className="segmented big">
          {protocolButton('rdp', <Monitor size={16} />, 'RDP')}
          {protocolButton('ssh', <SquareTerminal size={16} />, 'SSH')}
          {protocolButton('postgres', <DatabaseIcon size={16} />, 'PostgreSQL')}
          {protocolButton('mysql', <DatabaseIcon size={16} />, 'MySQL')}
          {protocolButton('oracle', <DatabaseIcon size={16} />, 'Oracle')}
        </div>
        <div className="form-grid">
          <label className="field span2">
            <span>{t('common.name')}</span>
            <input autoFocus value={e.name} onChange={(x) => set('name', x.target.value)} placeholder={t('dialogs.file_server')} />
          </label>
          <label className="field">
            <span>{t('dialogs.target_address')}</span>
            <input value={e.address} onChange={(x) => set('address', x.target.value)} placeholder={t('dialogs.srv01_corp_local_or')} spellCheck={false} />
          </label>
          <label className="field">
            <span>{t('common.port')}</span>
            <input type="number" value={e.port || ''} onChange={(x) => set('port', parseInt(x.target.value) || 0)} placeholder={String(defaultPort(e.protocol))} />
          </label>
          <label className="field">
            <span>{t('common.target_account')} <em className="muted">{t('dialogs.empty_zsp')}</em></span>
            <input value={e.targetUser} onChange={(x) => set('targetUser', x.target.value)} spellCheck={false} />
          </label>
          <label className="field">
            <span>{t('common.domain')}</span>
            <input value={e.domain} onChange={(x) => set('domain', x.target.value)} spellCheck={false} />
          </label>
          <label className="field">
            <span>{t('dialogs.pam_network_name')}</span>
            <input value={e.networkName} onChange={(x) => set('networkName', x.target.value)} spellCheck={false} />
          </label>
          {e.protocol === 'oracle' && (
            <label className="field">
              <span>{t('dialogs.oracle_service')}</span>
              <input value={e.service || ''} onChange={(x) => set('service', x.target.value)} placeholder="FREEPDB1" spellCheck={false} />
            </label>
          )}
          {(tenants.length > 1 || e.tenant) && (
            <label className="field">
              <span>{t('dialogs.pam_tenant')}</span>
              <select value={e.tenant || ''} onChange={(x) => set('tenant', x.target.value)}>
                <option value="">{t('dialogs.tenant_automatic')}</option>
                {tenants.map((x) => <option key={x.key} value={x.key}>{tenantLabel(x)}</option>)}
                {e.tenant && !tenants.some((x) => x.key === e.tenant) && <option value={e.tenant}>{e.tenant}</option>}
              </select>
            </label>
          )}
          <label className="field">
            <span>{t('dialogs.folder')} <em className="muted">{t('dialogs.e_g_prod_linux')}</em></span>
            <input list="folders" value={e.folder} onChange={(x) => set('folder', x.target.value)} />
            <datalist id="folders">{folders.map((f) => <option key={f} value={f} />)}</datalist>
          </label>
          <label className="field span2">
            <span>{t('common.description')}</span>
            <textarea rows={3} value={e.description} onChange={(x) => set('description', x.target.value)} />
          </label>
        </div>
        {error && <div className="alert error">{error}</div>}
      </form>
    </Modal>
  );
}
