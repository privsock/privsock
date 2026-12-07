import { FolderOpen, FolderPlus, FolderSearch, RefreshCw, X } from 'lucide-react';
import { api } from '../../api';
import { t } from '../../i18n';
import { resolutionMode } from '../../rdp/resolution';
import { Advanced, markup, SettingsTabProps } from './common';

export interface KeyboardLayouts {
  layouts: { id: number; name: string }[];
  detected: number;
}

interface Props extends SettingsTabProps {
  rdpEmbedded: boolean;
  /** Result of the external client detection. */
  detect: { ok: boolean; text: string } | null;
  runDetect: (path: string) => void;
  kbd: KeyboardLayouts;
}

const klid = (id: number) => `0x${id.toString(16).toUpperCase().padStart(8, '0')}`;

/** Settings → RDP: display engine, PSM, external client, authentication, codec, keyboard, drives, display. */
export default function RdpSettings({ s, set, setS, rdpEmbedded, detect, runDetect, kbd }: Props) {
  const layoutName = (id: number) => kbd.layouts.find((l) => l.id === id)?.name || klid(id);
  const browse = async () => {
    const p = await api.browseFile(t('dialogs.select_freerdp_client'));
    if (p) {
      set('freerdpPath', p);
      runDetect(p);
    }
  };
  // Options of the external client only matter when it is used.
  const external = s.rdpClient === 'external' || !rdpEmbedded;
  return (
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

      {external && (
        <>
          <h4>{t('dialogs.external_freerdp_client')}</h4>
          <label className="field">
            <span>{t('dialogs.client_path_empty_auto')}</span>
            <div className="copy-field">
              <input value={s.freerdpPath} onChange={(e) => set('freerdpPath', e.target.value)} placeholder="sdl-freerdp3 / xfreerdp / wfreerdp.exe" spellCheck={false} />
              <button type="button" className="icon-btn" onClick={browse} title={t('dialogs.browse')} aria-label={t('dialogs.browse')}><FolderSearch size={16} /></button>
              <button type="button" className="icon-btn" onClick={() => runDetect(s.freerdpPath)} title={t('dialogs.detect')} aria-label={t('dialogs.detect')}><RefreshCw size={16} /></button>
            </div>
          </label>
          {detect && <div className={`alert ${detect.ok ? 'success' : 'error'}`}>{detect.text}</div>}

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
        </>
      )}
      {!external && (
        <>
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
        </>
      )}
      <h4>{t('dialogs.psm_connections')}</h4>
      <div className="segmented">
        <button className={s.psmMode !== 'rdp' ? 'on' : ''} onClick={() => set('psmMode', 'html5')}>{t('dialogs.psm_html5_gateway')}</button>
        <button className={s.psmMode === 'rdp' ? 'on' : ''} onClick={() => set('psmMode', 'rdp')}>{t('dialogs.psm_rdp_file')}</button>
      </div>
      <p className="hint">{s.psmMode === 'rdp' ? t('dialogs.psm_rdp_file_hint') : t('dialogs.psm_html5_gateway_hint')}</p>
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
            <option key={l.id} value={klid(l.id)}>{l.name}</option>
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
          <button className="icon-btn small" title={t('dialogs.remove')} aria-label={t('dialogs.remove')} onClick={() => set('rdpDrives', (s.rdpDrives || []).filter((_, j) => j !== i))}>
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
        <input type="checkbox" checked={s.rdpDynamicResolution} onChange={(e) => set('rdpDynamicResolution', e.target.checked)} /> {t('dialogs.dynamic_resolution')}
      </label>
      <label className="check">
        <input type="checkbox" checked={s.rdpClipboard} onChange={(e) => set('rdpClipboard', e.target.checked)} /> {t('dialogs.shared_clipboard')}
      </label>

      <Advanced>
        <div className="form-grid">
          <label className="field">
            <span>{t('dialogs.psm_component_rdp')}</span>
            <input className="mono" value={s.psmComponentRdp || ''} onChange={(e) => set('psmComponentRdp', e.target.value)} placeholder="PSM-RDP" spellCheck={false} />
          </label>
          <label className="field">
            <span>{t('dialogs.psm_component_ssh')}</span>
            <input className="mono" value={s.psmComponentSsh || ''} onChange={(e) => set('psmComponentSsh', e.target.value)} placeholder="PSM-SSH" spellCheck={false} />
          </label>
        </div>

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
        <label className="check">
          <input type="checkbox" checked={s.rdpIgnoreCert} onChange={(e) => set('rdpIgnoreCert', e.target.checked)} /> {t('dialogs.ignore_certificate_errors_not')}
        </label>
        <label className="field">
          <span>{t('dialogs.additional_freerdp_arguments')}</span>
          <input className="mono" value={s.freerdpExtraArgs} onChange={(e) => set('freerdpExtraArgs', e.target.value)} placeholder={t('dialogs.freerdp_args_placeholder')} spellCheck={false} />
        </label>
      </Advanced>
    </>
  );
}
