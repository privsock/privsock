import { useCallback, useEffect, useRef, useState } from 'react';
import { ClipboardType, ExternalLink, FolderOpen, Keyboard, Languages, MonitorUp, Power } from 'lucide-react';
import { api, errorMessage } from '../api';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import RdpView, { RdpState, RdpViewHandle } from './RdpView';
import type { KeyboardMode } from './keyboard';
import { supportedLayouts } from './layouts';
import type { ResolutionMode } from './resolution';

interface ToolbarProps {
  title: string;
  status: string;
  view: React.RefObject<RdpViewHandle | null>;
  keyboard: KeyboardMode;
  onKeyboard: (mode: KeyboardMode) => void;
  serverLayout: number;
  onServerLayout: (id: number) => void;
  children?: React.ReactNode;
}

type KeyboardInfo = { layouts: { id: number; name: string }[]; detected: number };
let keyboardInfo: Promise<KeyboardInfo> | null = null;

/** Keyboard layouts known by the application (names in the current language). */
export function useKeyboardInfo(): KeyboardInfo | null {
  const [info, setInfo] = useState<KeyboardInfo | null>(null);
  useEffect(() => {
    (keyboardInfo ??= api.keyboardInfo()).then(setInfo).catch(() => {});
  }, []);
  return info;
}

/**
 * Initial layout of the remote session: the one announced in the settings,
 * otherwise the local one (Windows adopts it when installed).
 */
export function initialServerLayout(setting: string, info: KeyboardInfo | null): number {
  if (setting && setting !== 'none') return parseInt(setting, 16) || 0;
  return info?.detected || 0;
}

/** Server layout for "characters" mode: initialised once the layouts are known. */
export function useServerLayout(setting: string | undefined) {
  const info = useKeyboardInfo();
  const [layout, setLayout] = useState(0);
  useEffect(() => {
    if (!layout && info && setting !== undefined) setLayout(initialServerLayout(setting, info));
  }, [info, setting]);
  return [layout, setLayout] as const;
}

/**
 * Copies files dropped on a session into the exchange folder, redirected in
 * the session as \\tsclient\Transferts.
 */
export function useDropToSession() {
  const toast = useToast();
  return useCallback(
    (paths: string[]) => {
      api
        .rdpDropFiles(paths)
        .then((r) =>
          toast(
            'success',
            t('rdp.item_s_copied_to', { count: r.count }),
            t('rdp.available_in', { share: r.share, dir: r.dir }),
          ),
        )
        .catch((e) => toast('error', t('rdp.unable_to_copy_to'), errorMessage(e)));
    },
    [toast],
  );
}

/** Actions shared by the tab and the detached window. */
export function RdpToolbar({ title, status, view, keyboard, onKeyboard, serverLayout, onServerLayout, children }: ToolbarProps) {
  const info = useKeyboardInfo();
  const layouts = (info?.layouts || []).filter((l) => supportedLayouts.includes(l.id));
  const typeClipboard = async () => {
    const text = await api.clipboardText();
    if (text) view.current?.typeText(text);
    view.current?.focus();
  };
  return (
    <div className="rdp-toolbar">
      <span className={`tab-dot status-${status}`} />
      <span className="rdp-title">{title}</span>
      <span className="spacer" />
      <button className="btn small ghost" title={t('rdp.send_ctrl_alt_del')} onClick={() => view.current?.ctrlAltDel()} disabled={status !== 'connected'}>
        <Keyboard size={14} /> {t('rdp.ctrl_alt_del')}
      </button>
      <button
        className={`btn small ghost ${keyboard === 'unicode' ? 'on' : ''}`}
        title={
          keyboard === 'unicode'
            ? t('rdp.characters_keyboard_typed_characters')
            : t('rdp.physical_keys_server_keyboard')
        }
        onClick={() => {
          onKeyboard(keyboard === 'unicode' ? 'scancode' : 'unicode');
          view.current?.focus();
        }}
      >
        <Languages size={14} /> {keyboard === 'unicode' ? t('rdp.keyboard_characters') : t('rdp.keyboard_physical')}
      </button>
      {keyboard === 'unicode' && (
        <select
          className="toolbar-select"
          title={t('rdp.keyboard_layout_remote_session')}
          value={serverLayout}
          onChange={(e) => {
            onServerLayout(Number(e.target.value));
            view.current?.focus();
          }}
        >
          {!layouts.some((l) => l.id === serverLayout) && <option value={serverLayout}>{t('rdp.server_layout')}</option>}
          {layouts.map((l) => (
            <option key={l.id} value={l.id}>{t('rdp.server', { name: l.name })}</option>
          ))}
        </select>
      )}
      <button className="btn small ghost" title={t('rdp.type_clipboard_text_into')} onClick={typeClipboard} disabled={status !== 'connected'}>
        <ClipboardType size={14} /> {t('rdp.type_clipboard')}
      </button>
      <button className="btn small ghost" title={t("rdp.open_exchange_folder_in", { share: '\\\\tsclient\\Transferts' })} onClick={() => api.openDropFolder()}>
        <FolderOpen size={14} /> {t("common.exchange_folder")}
      </button>
      {children}
    </div>
  );
}

interface Props {
  tabId: string;
  title: string;
  url: string;
  status: string;
  active: boolean;
  detached: boolean;
  onStatus: (tabId: string, status: RdpState, message: string) => void;
  onInfo: (message: string) => void;
  onDetach: () => void;
  onAttach: () => void;
  onClose: () => void;
  onReconnect: () => void;
  /** Initial keyboard mode (settings); can be switched per session. */
  keyboard: KeyboardMode;
  /** Layout announced in the settings ("" = local, "none", or a KLID). */
  layoutSetting: string;
  resolution: ResolutionMode;
  onGraphics: (graphics: 'gfx' | 'legacy') => void;
  initialGraphics?: 'gfx' | 'legacy';
}

export default function RdpTab(p: Props) {
  const view = useRef<RdpViewHandle | null>(null);
  const dropFiles = useDropToSession();
  const [keyboard, setKeyboard] = useState<KeyboardMode>(p.keyboard);
  const [serverLayout, setServerLayout] = useServerLayout(p.layoutSetting);
  return (
    <div className="rdp-tab" style={{ display: p.active ? 'flex' : 'none' }}>
      <RdpToolbar title={p.title} status={p.status} view={view} keyboard={keyboard} onKeyboard={setKeyboard} serverLayout={serverLayout} onServerLayout={setServerLayout}>
        {p.detached ? (
          <button className="btn small ghost" onClick={p.onAttach}>
            <MonitorUp size={14} /> {t('rdp.reattach')}
          </button>
        ) : (
          <button className="btn small ghost" onClick={p.onDetach}>
            <ExternalLink size={14} /> {t('common.detach')}
          </button>
        )}
        <button className="btn small ghost danger-text" onClick={p.onClose}>
          <Power size={14} /> {t('rdp.disconnect')}
        </button>
      </RdpToolbar>
      {p.detached ? (
        <div className="rdp-detached">
          <ExternalLink size={28} />
          <strong>{t('rdp.session_displayed_in_separate')}</strong>
          <span className="muted">{t('rdp.connection_stays_open_in')}</span>
          <button className="btn primary" onClick={p.onAttach}>
            <MonitorUp size={15} /> {t('rdp.reattach_to_tab')}
          </button>
        </div>
      ) : (
        <RdpView
          ref={view}
          url={p.url}
          title={p.title}
          active={p.active}
          onState={(s, m) => p.onStatus(p.tabId, s, m)}
          onInfo={p.onInfo}
          onReconnect={p.onReconnect}
          onFiles={dropFiles}
          keyboard={keyboard}
          serverLayout={serverLayout}
          resolution={p.resolution}
          onGraphics={p.onGraphics}
          initialGraphics={p.initialGraphics}
        />
      )}
    </div>
  );
}
