import { useCallback, useEffect, useRef, useState } from 'react';
import { ClipboardType, ExternalLink, FolderOpen, Keyboard, Languages, MonitorUp, Power, RefreshCw } from 'lucide-react';
import { api, errorMessage } from '../api';
import type { MenuItem } from '../components/ContextMenu';
import { IconButton } from '../components/IconButton';
import SessionBar from '../components/SessionBar';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import RdpView, { ConnectingOverlay, RdpState, RdpViewHandle } from './RdpView';
import { useTabProgress } from '../components/connectStages';
import type { KeyboardMode } from './keyboard';
import { supportedLayouts } from './layouts';
import type { ResolutionMode } from './resolution';
import { EXCHANGE_SHARE } from './exchange';

interface ToolbarProps {
  title: string;
  status: string;
  view: React.RefObject<RdpViewHandle | null>;
  keyboard: KeyboardMode;
  onKeyboard: (mode: KeyboardMode) => void;
  serverLayout: number;
  onServerLayout: (id: number) => void;
  /** Dynamic resolution (display control channel) available; undefined while unknown. */
  display?: boolean;
  /** Icon actions after Ctrl+Alt+Del (detach, disconnect, full screen…). */
  children?: React.ReactNode;
}

type KeyboardInfo = { layouts: { id: number; name: string }[]; detected: number };
let keyboardInfo: Promise<KeyboardInfo> | null = null;

/** Keyboard layouts known by the application (names in the current language). */
export function useKeyboardInfo(): KeyboardInfo | null {
  const [info, setInfo] = useState<KeyboardInfo | null>(null);
  useEffect(() => {
    let live = true;
    const p = (keyboardInfo ??= api.keyboardInfo());
    p.then((k) => live && setInfo(k)).catch(() => {
      // Asked again by the next one (a failed answer is not kept).
      if (keyboardInfo === p) keyboardInfo = null;
    });
    return () => {
      live = false;
    };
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
 * the session as EXCHANGE_SHARE.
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

/**
 * Session bar shared by the tab and the detached window: Ctrl+Alt+Del and the
 * caller's actions as icon buttons; keyboard mode, server layout, resolution,
 * type clipboard and exchange folder in the "⋯" menu.
 */
export function RdpToolbar({ title, status, view, keyboard, onKeyboard, serverLayout, onServerLayout, display, children }: ToolbarProps) {
  const info = useKeyboardInfo();
  const layouts = (info?.layouts || []).filter((l) => supportedLayouts.includes(l.id));
  const connected = status === 'connected';
  const typeClipboard = async () => {
    const text = await api.clipboardText();
    if (text) view.current?.typeText(text);
    view.current?.focus();
  };
  const setMode = (mode: KeyboardMode) => {
    if (mode !== keyboard) onKeyboard(mode);
    view.current?.focus();
  };
  const pickLayout = (id: number) => {
    onServerLayout(id);
    view.current?.focus();
  };
  const refreshSize = () => {
    view.current?.refreshSize();
    view.current?.focus();
  };
  const exchangeTitle = t('rdp.open_exchange_folder_in', { share: EXCHANGE_SHARE });

  // Keyboard mode: an explicit choice between the two modes, each with what
  // it means; the server layout next to them in characters mode.
  const keyboardMenu: MenuItem[] = [
    {
      label: t('rdp.keyboard_physical_keys'),
      hint: t('rdp.keyboard_physical_keys_hint'),
      checked: keyboard === 'scancode',
      onClick: () => setMode('scancode'),
    },
    {
      label: t('rdp.keyboard_typed_characters'),
      hint: t('rdp.keyboard_typed_characters_hint'),
      checked: keyboard === 'unicode',
      onClick: () => setMode('unicode'),
    },
    ...(keyboard === 'unicode'
      ? [
          { separator: true, label: '' },
          {
            label: t('rdp.server_layout_heading'),
            hint: layouts.some((l) => l.id === serverLayout) ? undefined : t('rdp.server_layout_other'),
            disabled: true,
          },
          ...layouts.map((l) => ({
            label: l.name,
            checked: l.id === serverLayout,
            indent: true,
            title: t('rdp.keyboard_layout_remote_session'),
            onClick: () => pickLayout(l.id),
          })),
        ]
      : []),
  ];

  const menu = (): MenuItem[] => [
    {
      label: t('rdp.keyboard'),
      icon: <Languages size={14} />,
      hint: keyboard === 'unicode' ? t('rdp.keyboard_mode_characters') : t('rdp.keyboard_mode_physical'),
      submenu: keyboardMenu,
    },
    { separator: true, label: '' },
    {
      label: t('rdp.refresh_resolution'),
      icon: <RefreshCw size={14} />,
      title: display === false ? t('rdp.resolution_unavailable') : t('rdp.refresh_resolution_title'),
      hint: display === false ? t('rdp.resolution_unavailable') : undefined,
      onClick: refreshSize,
      disabled: !connected || display === false,
    },
    { label: t('rdp.type_clipboard'), icon: <ClipboardType size={14} />, title: t('rdp.type_clipboard_text_into'), onClick: typeClipboard, disabled: !connected },
    { label: t('common.exchange_folder'), icon: <FolderOpen size={14} />, title: exchangeTitle, onClick: () => api.openDropFolder() },
  ];

  return (
    <SessionBar kind="rdp" status={status} title={title} menu={menu}>
      <IconButton icon={<Keyboard size={16} />} label={t('rdp.send_ctrl_alt_del')} onClick={() => view.current?.ctrlAltDel()} disabled={!connected} />
      {children}
    </SessionBar>
  );
}

interface Props {
  tabId: string;
  /** Connection opened (its steps follow it until the session exists). */
  connectionId?: string;
  title: string;
  /** Viewer stream; undefined while the session is being opened (MFA caching token). */
  url?: string;
  status: string;
  active: boolean;
  /** Its tile is the focused one (default true). */
  focused?: boolean;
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
  const progress = useTabProgress(p.tabId, p.connectionId);
  const view = useRef<RdpViewHandle | null>(null);
  const dropFiles = useDropToSession();
  const [keyboard, setKeyboard] = useState<KeyboardMode>(p.keyboard);
  const [serverLayout, setServerLayout] = useServerLayout(p.layoutSetting);
  const [display, setDisplay] = useState<boolean | undefined>(undefined);
  const pending = !p.url;
  return (
    <div className="rdp-tab" style={{ display: p.active ? 'flex' : 'none' }}>
      <RdpToolbar title={p.title} status={p.status} view={view} keyboard={keyboard} onKeyboard={setKeyboard} serverLayout={serverLayout} onServerLayout={setServerLayout} display={display}>
        {p.detached ? (
          <IconButton icon={<MonitorUp size={16} />} label={t('rdp.reattach')} onClick={p.onAttach} />
        ) : (
          <IconButton icon={<ExternalLink size={16} />} label={t('common.detach')} onClick={p.onDetach} disabled={pending} />
        )}
        <IconButton icon={<Power size={16} />} label={t('rdp.disconnect')} danger onClick={p.onClose} />
      </RdpToolbar>
      {pending ? (
        <div className="rdp-view">
          <ConnectingOverlay title={p.title} progress={progress} />
        </div>
      ) : p.detached ? (
        <div className="rdp-detached">
          <ExternalLink size={20} />
          <strong>{t('rdp.session_displayed_in_separate')}</strong>
          <span className="muted">{t('rdp.connection_stays_open_in')}</span>
          <button className="btn primary" onClick={p.onAttach}>
            <MonitorUp size={16} /> {t('rdp.reattach_to_tab')}
          </button>
        </div>
      ) : (
        <RdpView
          ref={view}
          url={p.url!}
          title={p.title}
          active={p.active}
          focused={p.focused ?? true}
          progress={progress}
          onState={(s, m) => p.onStatus(p.tabId, s, m)}
          onInfo={p.onInfo}
          onReconnect={p.onReconnect}
          onFiles={dropFiles}
          onDisplay={setDisplay}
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
