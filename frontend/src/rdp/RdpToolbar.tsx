import { ClipboardType, FolderOpen, Keyboard, Languages, RefreshCw } from 'lucide-react';
import { api } from '../api';
import type { MenuItem } from '../components/ContextMenu';
import { IconButton } from '../components/IconButton';
import { menu, sep } from '../components/menu';
import SessionBar from '../components/SessionBar';
import { t } from '../i18n';
import { EXCHANGE_SHARE } from './exchange';
import { useKeyboardInfo } from './hooks';
import type { KeyboardMode } from './keyboard';
import { supportedLayouts } from './layouts';
import type { RdpViewHandle } from './RdpView';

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
  const unicode = keyboard === 'unicode';
  const keyboardMenu = menu(
    {
      label: t('rdp.keyboard_physical_keys'),
      hint: t('rdp.keyboard_physical_keys_hint'),
      checked: keyboard === 'scancode',
      onClick: () => setMode('scancode'),
    },
    {
      label: t('rdp.keyboard_typed_characters'),
      hint: t('rdp.keyboard_typed_characters_hint'),
      checked: unicode,
      onClick: () => setMode('unicode'),
    },
    unicode && sep,
    unicode && {
      label: t('rdp.server_layout_heading'),
      hint: layouts.some((l) => l.id === serverLayout) ? undefined : t('rdp.server_layout_other'),
      disabled: true,
    },
    ...(unicode ? layouts : []).map((l) => ({
      label: l.name,
      checked: l.id === serverLayout,
      indent: true,
      title: t('rdp.keyboard_layout_remote_session'),
      onClick: () => pickLayout(l.id),
    })),
  );

  const items = (): MenuItem[] => [
    {
      label: t('rdp.keyboard'),
      icon: <Languages size={14} />,
      hint: unicode ? t('rdp.keyboard_mode_characters') : t('rdp.keyboard_mode_physical'),
      submenu: keyboardMenu,
    },
    sep,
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
    <SessionBar kind="rdp" status={status} title={title} menu={items}>
      <IconButton icon={<Keyboard size={16} />} label={t('rdp.send_ctrl_alt_del')} onClick={() => view.current?.ctrlAltDel()} disabled={!connected} />
      {children}
    </SessionBar>
  );
}
