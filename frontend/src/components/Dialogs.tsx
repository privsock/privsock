import { ReactNode, useEffect, useState } from 'react';
import { Check, Copy, Database as DatabaseIcon, Eye, EyeOff, FileArchive, FolderOpen, FolderPlus, FolderSearch, Loader2, Monitor, RefreshCw, SquareTerminal, Trash2, X } from 'lucide-react';
import { api, Connection, ConnectionInfo, Entry, errorMessage, Settings, TenantInfo } from '../api';
import { useToast } from './Toasts';
import { defaultPort } from './icons';
import { LANGUAGES, t } from '../i18n';
import { resolutionMode } from '../rdp/resolution';
import TerminalThemeSettings from '../terminal/TerminalThemeSettings';

/** Inserts elements into a translated sentence in place of its {name} placeholders. */
function markup(text: string, nodes: Record<string, ReactNode>): ReactNode {
  return text.split(/(\{\w+\})/).map((part, i) => {
    const m = /^\{(\w+)\}$/.exec(part);
    return m && m[1] in nodes ? <span key={i}>{nodes[m[1]]}</span> : part;
  });
}

export function Modal({ title, onClose, children, footer, wide }: { title: string; onClose: () => void; children: ReactNode; footer?: ReactNode; wide?: boolean }) {
  useEffect(() => {
    const k = (e: KeyboardEvent) => e.key === 'Escape' && onClose();
    window.addEventListener('keydown', k);
    return () => window.removeEventListener('keydown', k);
  }, [onClose]);
  return (
    <div className="modal-backdrop" onMouseDown={onClose}>
      <div className={`modal ${wide ? 'wide' : ''}`} onMouseDown={(e) => e.stopPropagation()}>
        <div className="modal-header">
          <h2>{title}</h2>
          <button className="icon-btn" onClick={onClose}><X size={18} /></button>
        </div>
        <div className="modal-body">{children}</div>
        {footer && <div className="modal-footer">{footer}</div>}
      </div>
    </div>
  );
}

function CopyField({ label, value, secret }: { label: string; value: string; secret?: boolean }) {
  const [shown, setShown] = useState(!secret);
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    await api.copy(value);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  };
  return (
    <label className="field">
      <span>{label}</span>
      <div className="copy-field">
        <input readOnly value={shown ? value : '•'.repeat(Math.min(value.length, 32))} className="mono" />
        {secret && (
          <button type="button" className="icon-btn" onClick={() => setShown(!shown)} title={shown ? t('dialogs.hide') : t('common.show')}>
            {shown ? <EyeOff size={16} /> : <Eye size={16} />}
          </button>
        )}
        <button type="button" className="icon-btn" onClick={copy} title={t('common.copy')}>
          {copied ? <Check size={16} className="ok" /> : <Copy size={16} />}
        </button>
      </div>
    </label>
  );
}

// ------------------------------------------------------------------ MFA caching password

export function MfaPasswordDialog({ tenants, onClose }: { tenants: TenantInfo[]; onClose: () => void }) {
  const [tenant, setTenant] = useState(tenants[0]?.key || '');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const toast = useToast();

  const load = async () => {
    setBusy(true);
    setError('');
    try {
      setPassword(await api.mfaPassword(tenant));
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  useEffect(() => {
    setPassword('');
    load();
  }, [tenant]);

  const saveKey = async () => {
    try {
      const path = await api.saveMfaKey(tenant);
      if (path) toast('success', t('dialogs.ssh_key_saved'), path);
    } catch (e) {
      toast('error', t('dialogs.mfa_caching_ssh_key'), errorMessage(e));
    }
  };

  return (
    <Modal
      title={t('dialogs.pam_mfa_caching_tokens')}
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={saveKey}>{t('dialogs.export_ssh_key')}</button>
          <span className="spacer" />
          <button className="btn" onClick={load} disabled={busy}>
            <RefreshCw size={15} className={busy ? 'spin' : ''} /> {t('common.new_password')}
          </button>
          <button className="btn primary" onClick={onClose}>{t('common.close')}</button>
        </>
      }
    >
      <p className="muted">
        {t("dialogs.rdp_password_generated_by")}
      </p>
      {tenants.length > 1 && (
        <label className="field">
          <span>{t('dialogs.pam_tenant')}</span>
          <select value={tenant} onChange={(e) => setTenant(e.target.value)}>
            {tenants.map((x) => <option key={x.key} value={x.key}>{tenantLabel(x)}</option>)}
          </select>
        </label>
      )}
      {busy && !password && <div className="center-pad"><Loader2 className="spin" /></div>}
      {password && <CopyField label={t('dialogs.mfa_caching_password_dpa')} value={password} secret />}
      {error && <div className="alert error">{error}</div>}
    </Modal>
  );
}

// ------------------------------------------------------------------ connection strings

export function ConnectionInfoDialog({ conn, onClose }: { conn: Connection; onClose: () => void }) {
  const [info, setInfo] = useState<ConnectionInfo | null>(null);
  const [error, setError] = useState('');
  useEffect(() => {
    api.connectionInfo(conn.id).then(setInfo).catch((e) => setError(errorMessage(e)));
  }, [conn.id]);
  return (
    <Modal title={t('dialogs.pam_connection', { name: conn.name })} onClose={onClose} footer={<button className="btn primary" onClick={onClose}>{t('common.close')}</button>}>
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
                  : t('dialogs.use_these_settings_with_rdp')}
          </p>
          {info.protocol === 'postgres' || info.protocol === 'mysql' ? (
            <CopyField label={info.protocol === 'mysql' ? t('dialogs.pam_mysql_proxy') : t('dialogs.pam_postgresql_proxy')} value={`${info.host}:${info.port}`} />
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
    </Modal>
  );
}

// ------------------------------------------------------------------ local entry editor

/** Tenant as shown to the user: its full domain. */
export const tenantLabel = (x: TenantInfo) => (x.platformDomain ? `${x.subdomain || x.key}.${x.platformDomain}` : x.subdomain || x.key);

export function EntryDialog({ entry, folders, tenants, onClose, onSaved }: { entry: Entry; folders: string[]; tenants: TenantInfo[]; onClose: () => void; onSaved: (e: Entry) => void }) {
  const [e, setE] = useState<Entry>(entry);
  const [error, setError] = useState('');
  const set = <K extends keyof Entry>(k: K, v: Entry[K]) => setE({ ...e, [k]: v });

  const save = async () => {
    try {
      onSaved(await api.saveEntry(e));
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  return (
    <Modal
      title={entry.id ? t('dialogs.edit_entry') : t('dialogs.new_entry')}
      onClose={onClose}
      footer={
        <>
          <span className="spacer" />
          <button className="btn" onClick={onClose}>{t('common.cancel')}</button>
          <button className="btn primary" onClick={save}>{t('dialogs.save')}</button>
        </>
      }
    >
      <div className="segmented big">
        <button className={e.protocol === 'rdp' ? 'on' : ''} onClick={() => set('protocol', 'rdp')}>
          <Monitor size={16} /> RDP
        </button>
        <button className={e.protocol === 'ssh' ? 'on' : ''} onClick={() => set('protocol', 'ssh')}>
          <SquareTerminal size={16} /> SSH
        </button>
        <button className={e.protocol === 'postgres' ? 'on' : ''} onClick={() => set('protocol', 'postgres')}>
          <DatabaseIcon size={16} /> PostgreSQL
        </button>
        <button className={e.protocol === 'mysql' ? 'on' : ''} onClick={() => set('protocol', 'mysql')}>
          <DatabaseIcon size={16} /> MySQL
        </button>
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
    </Modal>
  );
}

// ------------------------------------------------------------------ settings

type Tab = 'general' | 'rdp' | 'ssh' | 'db' | 'about';

export function SettingsDialog({ settings, version, rdpEmbedded, onClose, onSaved }: { settings: Settings; version: string; rdpEmbedded: boolean; onClose: () => void; onSaved: (s: Settings) => void }) {
  const [s, setS] = useState<Settings>(settings);
  const [tab, setTab] = useState<Tab>('general');
  const [detect, setDetect] = useState<{ ok: boolean; text: string } | null>(null);
  const [kbd, setKbd] = useState<{ layouts: { id: number; name: string }[]; detected: number }>({ layouts: [], detected: 0 });
  useEffect(() => {
    api.keyboardInfo().then(setKbd).catch(() => {});
  }, []);
  const layoutName = (id: number) => kbd.layouts.find((l) => l.id === id)?.name || `0x${id.toString(16).toUpperCase().padStart(8, '0')}`;
  const set = <K extends keyof Settings>(k: K, v: Settings[K]) => setS({ ...s, [k]: v });
  const toast = useToast();

  const runDetect = async (path: string) => {
    try {
      setDetect({ ok: true, text: await api.detectFreeRDP(path) });
    } catch (e) {
      setDetect({ ok: false, text: errorMessage(e) });
    }
  };
  useEffect(() => {
    runDetect(settings.freerdpPath);
  }, []);

  const save = async () => {
    try {
      await api.saveSettings(s);
      onSaved(s);
    } catch (e) {
      toast('error', t('common.settings'), errorMessage(e));
    }
  };

  const reset = async () => {
    const d = await api.defaultSettings();
    // Custom terminal themes are user content: kept (only the selection is reset).
    setS({ ...d, lastUsername: s.lastUsername, tenantSubdomain: s.tenantSubdomain, identityUrl: s.identityUrl, terminalThemes: s.terminalThemes });
  };

  const browse = async () => {
    const p = await api.browseFile(t('dialogs.select_freerdp_client'));
    if (p) {
      set('freerdpPath', p);
      runDetect(p);
    }
  };

  return (
    <Modal
      wide
      title={t('common.settings')}
      onClose={onClose}
      footer={
        <>
          <button className="btn ghost" onClick={reset}>{t('dialogs.defaults')}</button>
          <span className="spacer" />
          <button className="btn" onClick={onClose}>{t('common.cancel')}</button>
          <button className="btn primary" onClick={save}>{t('dialogs.save')}</button>
        </>
      }
    >
      <div className="settings">
        <nav className="settings-nav">
          {(
            [
              ['general', t('common.general')],
              ['rdp', 'RDP / FreeRDP'],
              ['ssh', t('dialogs.ssh_terminal')],
              ['db', t('common.databases')],
              ['about', t('dialogs.about')],
            ] as [Tab, string][]
          ).map(([k, l]) => (
            <button key={k} className={tab === k ? 'on' : ''} onClick={() => setTab(k)}>{l}</button>
          ))}
        </nav>
        <div className="settings-body">
          {tab === 'general' && (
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
              <h4>{t('dialogs.pam_tenant')}</h4>
              <label className="field">
                <span>{t('dialogs.tenant_subdomain_optional')}</span>
                <input value={s.tenantSubdomain} onChange={(e) => set('tenantSubdomain', e.target.value)} spellCheck={false} />
              </label>
              <label className="field">
                <span>{t("common.identity_service_url_optional")}</span>
                <input value={s.identityUrl} onChange={(e) => set('identityUrl', e.target.value)} placeholder="https://abc1234.id.domaine" spellCheck={false} />
              </label>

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
          )}

          {tab === 'rdp' && (
            <>
              <h4>{t('dialogs.session_display')}</h4>
              <div className="segmented">
                <button className={s.rdpClient !== 'external' && rdpEmbedded ? 'on' : ''} disabled={!rdpEmbedded} onClick={() => set('rdpClient', 'embedded')}>
                  {t("dialogs.in_application_embedded_freerdp")}
                </button>
                <button className={s.rdpClient === 'external' || !rdpEmbedded ? 'on' : ''} onClick={() => set('rdpClient', 'external')}>
                  {t('dialogs.external_freerdp_window')}
                </button>
              </div>
              {!rdpEmbedded && <p className="hint">{markup(t('dialogs.version_was_built_without'), { option: <code>-tags freerdp</code> })}</p>}
              {rdpEmbedded && s.rdpClient !== 'external' && (
                <p className="hint">{t("dialogs.sessions_open_in_tab")}</p>
              )}

              <h4>{t('dialogs.external_freerdp_client')}</h4>
              <label className="field">
                <span>{t('dialogs.client_path_empty_auto')}</span>
                <div className="copy-field">
                  <input value={s.freerdpPath} onChange={(e) => set('freerdpPath', e.target.value)} placeholder="sdl-freerdp3 / xfreerdp / wfreerdp.exe" spellCheck={false} />
                  <button type="button" className="icon-btn" onClick={browse} title={t('dialogs.browse')}><FolderSearch size={16} /></button>
                  <button type="button" className="icon-btn" onClick={() => runDetect(s.freerdpPath)} title={t('dialogs.detect')}><RefreshCw size={16} /></button>
                </div>
              </label>
              {detect && <div className={`alert ${detect.ok ? 'success' : 'error'}`}>{detect.text}</div>}

              <h4>{t('dialogs.pam_authentication')}</h4>
              <div className="field">
                <span>{t('dialogs.connection_mode')}</span>
                <div className="segmented">
                  <button className={s.rdpMode === 'password' ? 'on' : ''} onClick={() => set('rdpMode', 'password')}>{t('dialogs.mfa_caching_password')}</button>
                  <button className={s.rdpMode === 'rdpfile' ? 'on' : ''} onClick={() => set('rdpMode', 'rdpfile')}>{t('dialogs.rdp_file_generated_by')}</button>
                </div>
              </div>
              {s.rdpMode === 'password' ? (
                <div className="form-grid">
                  <label className="field span2">
                    <span>{t('dialogs.pam_rdp_gateway')}</span>
                    <input className="mono" value={s.rdpGatewayHost} onChange={(e) => set('rdpGatewayHost', e.target.value)} spellCheck={false} />
                  </label>
                  <p className="hint span2">
                    {markup(
                      t("dialogs.generated_username_password_mfa"),
                      { format: <code>{t('dialogs.secureaccess_i_you_s')}</code> },
                    )}
                  </p>
                  <label className="check span2">
                    <input type="checkbox" checked={s.rdpElevated} onChange={(e) => set('rdpElevated', e.target.checked)} />
                    {t('dialogs.just_in_time_elevation')}
                  </label>
                </div>
              ) : (
                <label className="check">
                  <input type="checkbox" checked={s.rdpElevated} onChange={(e) => set('rdpElevated', e.target.checked)} />
                  {t('dialogs.request_elevated_privileges_zsp')}
                </label>
              )}

              <h4>{t('dialogs.graphics_codec')}</h4>
              <div className="segmented">
                <button className={s.rdpCodec !== 'h264' ? 'on' : ''} onClick={() => set('rdpCodec', 'rfx')}>{t('dialogs.progressive_remotefx_recommended')}</button>
                <button className={s.rdpCodec === 'h264' ? 'on' : ''} onClick={() => set('rdpCodec', 'h264')}>H.264 / AVC444</button>
              </div>
              <p className="hint">
                {t('dialogs.remotefx_graphics_pipeline_without')}
              </p>
              <label className="check">
                <input type="checkbox" checked={s.rdpLightProfile} onChange={(e) => set('rdpLightProfile', e.target.checked)} />{' '}
                {t('dialogs.lightweight_profile_no_full')}
              </label>
              <label className="check">
                <input type="checkbox" checked={s.rdpNla} onChange={(e) => set('rdpNla', e.target.checked)} /> {t('dialogs.nla_authentication_credssp_disabled')}
              </label>
              <div className="field">
                <span>{t('dialogs.embedded_session_resolution')}</span>
                <div className="segmented">
                  {(['auto', 'hidpi', 'logical'] as const).map((m) => (
                    <button
                      key={m}
                      className={resolutionMode(s) === m ? 'on' : ''}
                      onClick={() => setS({ ...s, rdpResolution: m, rdpNoHiDpi: false })}
                    >
                      {m === 'auto' ? t('dialogs.automatic') : m === 'hidpi' ? t('dialogs.hidpi_sharp') : t('dialogs.logical_smooth')}
                    </button>
                  ))}
                </div>
              </div>
              <p className="hint">
                {t('dialogs.automatic_physical_pixels_sharp')}
              </p>

              <h4>{t('dialogs.keyboard')}</h4>
              <div className="field">
                <span>{t('dialogs.input')}</span>
                <div className="segmented">
                  <button className={s.rdpKeyboard !== 'unicode' ? 'on' : ''} onClick={() => set('rdpKeyboard', 'scancode')}>{t('dialogs.physical_keys')}</button>
                  <button className={s.rdpKeyboard === 'unicode' ? 'on' : ''} onClick={() => set('rdpKeyboard', 'unicode')}>{t('dialogs.characters')}</button>
                </div>
              </div>
              <p className="hint">
                {t('dialogs.physical_keys_keyboard_layout')}
              </p>
              <label className="field">
                <span>{t('dialogs.server_keyboard_layout')}</span>
                <select value={s.rdpKeyboardLayout || ''} onChange={(e) => set('rdpKeyboardLayout', e.target.value)}>
                  <option value="">
                    {kbd.detected ? t('dialogs.computers_layout', { name: layoutName(kbd.detected) }) : t('dialogs.computers_layout_not_detected')}
                  </option>
                  <option value="none">{t('dialogs.none_server_default_layout')}</option>
                  {kbd.layouts.map((l) => (
                    <option key={l.id} value={`0x${l.id.toString(16).toUpperCase().padStart(8, '0')}`}>{l.name}</option>
                  ))}
                </select>
              </label>
              <p className="hint">{t('dialogs.announced_to_windows_which')}</p>

              <h4>{t('dialogs.drives_and_files')}</h4>
              <label className="check">
                <input type="checkbox" checked={s.rdpDropFolder} onChange={(e) => set('rdpDropFolder', e.target.checked)} />{' '}
                {markup(
                  t("dialogs.exchange_folder_files_dragged"),
                  { path: <code>\\tsclient\Transferts</code> },
                )}
              </label>
              {s.rdpDropFolder && (
                <div className="drive-row">
                  <input value={s.rdpDropDir} onChange={(e) => set('rdpDropDir', e.target.value)} placeholder={t('dialogs.pam_transferts_default')} spellCheck={false} />
                  <button className="btn small" onClick={async () => { const p = await api.browseFolder(t("common.exchange_folder")); if (p) set('rdpDropDir', p); }}>
                    <FolderOpen size={14} /> {t('dialogs.browse')}
                  </button>
                </div>
              )}
              <p className="hint">
                {markup(t('dialogs.local_folders_shared_with'), {
                  path: <code>\\tsclient\&lt;{t('dialogs.name')}&gt;</code>,
                })}
              </p>
              {(s.rdpDrives || []).map((d, i) => (
                <div className="drive-row" key={i}>
                  <input className="drive-name" value={d.name} placeholder={t('common.name')} onChange={(e) => set('rdpDrives', (s.rdpDrives || []).map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))} spellCheck={false} />
                  <input value={d.path} placeholder={t('dialogs.folder_path')} onChange={(e) => set('rdpDrives', (s.rdpDrives || []).map((x, j) => (j === i ? { ...x, path: e.target.value } : x)))} spellCheck={false} />
                  <button className="icon-btn small" title={t('dialogs.remove')} onClick={() => set('rdpDrives', (s.rdpDrives || []).filter((_, j) => j !== i))}>
                    <X size={14} />
                  </button>
                </div>
              ))}
              <button
                className="btn small"
                onClick={async () => {
                  const p = await api.browseFolder(t('dialogs.folder_to_share_with'));
                  if (!p) return;
                  const name = p.split(/[\\/]/).filter(Boolean).pop() || t('dialogs.folder');
                  set('rdpDrives', [...(s.rdpDrives || []), { name, path: p }]);
                }}
              >
                <FolderPlus size={14} /> {t('dialogs.add_shared_folder')}
              </button>

              <h4>{t('dialogs.display')}</h4>
              <label className="check">
                <input type="checkbox" checked={s.rdpFullscreen} onChange={(e) => set('rdpFullscreen', e.target.checked)} /> {t('common.full_screen')}
              </label>
              {!s.rdpFullscreen && (
                <div className="form-grid">
                  <label className="field">
                    <span>{t('dialogs.width')}</span>
                    <input type="number" value={s.rdpWidth} onChange={(e) => set('rdpWidth', parseInt(e.target.value) || 0)} />
                  </label>
                  <label className="field">
                    <span>{t('dialogs.height')}</span>
                    <input type="number" value={s.rdpHeight} onChange={(e) => set('rdpHeight', parseInt(e.target.value) || 0)} />
                  </label>
                </div>
              )}
              <label className="check">
                <input type="checkbox" checked={s.rdpDynamicResolution} onChange={(e) => set('rdpDynamicResolution', e.target.checked)} /> {t('dialogs.dynamic_resolution')}
              </label>
              <label className="check">
                <input type="checkbox" checked={s.rdpClipboard} onChange={(e) => set('rdpClipboard', e.target.checked)} /> {t('dialogs.shared_clipboard')}
              </label>
              <label className="check">
                <input type="checkbox" checked={s.rdpIgnoreCert} onChange={(e) => set('rdpIgnoreCert', e.target.checked)} /> {t('dialogs.ignore_certificate_errors_not')}
              </label>
              <label className="field">
                <span>{t('dialogs.additional_freerdp_arguments')}</span>
                <input className="mono" value={s.freerdpExtraArgs} onChange={(e) => set('freerdpExtraArgs', e.target.value)} placeholder="/sound /microphone /drive:home,/Users/moi" spellCheck={false} />
              </label>
            </>
          )}

          {tab === 'db' && (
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
            </>
          )}

          {tab === 'ssh' && (
            <>
              <h4>{t('dialogs.opening_ssh_sessions')}</h4>
              <div className="segmented">
                <button className={s.sshMode === 'embedded' ? 'on' : ''} onClick={() => set('sshMode', 'embedded')}>{t('dialogs.embedded_tab')}</button>
                <button className={s.sshMode === 'external' ? 'on' : ''} onClick={() => set('sshMode', 'external')}>{t('dialogs.external_terminal_openssh')}</button>
              </div>
              {s.sshMode === 'embedded' ? (
                <>
                <div className="field">
                  <span>{t('dialogs.ssh_engine_for_tabs')}</span>
                  <div className="segmented">
                    <button className={s.sshEngine !== 'native' ? 'on' : ''} onClick={() => set('sshEngine', 'openssh')}>{t('dialogs.system_openssh_recommended')}</button>
                    <button className={s.sshEngine === 'native' ? 'on' : ''} onClick={() => set('sshEngine', 'native')}>{t('dialogs.native_go')}</button>
                  </div>
                </div>
                {s.sshEngine !== 'native' && (
                  <label className="field">
                    <span>{t('dialogs.ssh_executable')}</span>
                    <input className="mono" value={s.sshPath} onChange={(e) => set('sshPath', e.target.value)} spellCheck={false} />
                  </label>
                )}
                <div className="form-grid">
                  <label className="field">
                    <span>{t('dialogs.font_size')}</span>
                    <input type="number" min={8} max={32} value={s.terminalFontSize} onChange={(e) => set('terminalFontSize', parseInt(e.target.value) || 14)} />
                  </label>
                  <label className="field">
                    <span>{t('dialogs.font')}</span>
                    <input value={s.terminalFont} onChange={(e) => set('terminalFont', e.target.value)} />
                  </label>
                </div>
                <TerminalThemeSettings s={s} update={(p) => setS((prev) => ({ ...prev, ...p }))} />
                </>
              ) : (
                <>
                  <label className="field">
                    <span>{t('dialogs.ssh_executable')}</span>
                    <input className="mono" value={s.sshPath} onChange={(e) => set('sshPath', e.target.value)} spellCheck={false} />
                  </label>
                  <label className="field">
                    <span>{t('dialogs.custom_terminal_command_empty')}</span>
                    <input className="mono" value={s.sshTerminal} onChange={(e) => set('sshTerminal', e.target.value)} placeholder="wezterm start -- {ssh}" spellCheck={false} />
                  </label>
                  <p className="hint">
                    {markup(t('dialogs.replaced_by_full_ssh'), {
                      ssh: <code>{'{ssh}'}</code>,
                      title: <code>{'{title}'}</code>,
                    })}
                  </p>
                </>
              )}
            </>
          )}

          {tab === 'about' && (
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
          )}
        </div>
      </div>
    </Modal>
  );
}
