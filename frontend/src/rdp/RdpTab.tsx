import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Check, ClipboardType, ExternalLink, FolderOpen, Keyboard, Languages, MonitorUp, MoreHorizontal, Power, RefreshCw } from 'lucide-react';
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
  const connected = status === 'connected';
  const typeClipboard = async () => {
    const text = await api.clipboardText();
    if (text) view.current?.typeText(text);
    view.current?.focus();
  };
  const toggleKeyboard = () => {
    onKeyboard(keyboard === 'unicode' ? 'scancode' : 'unicode');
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
  const keyboardTitle = keyboard === 'unicode' ? t('rdp.characters_keyboard_typed_characters') : t('rdp.physical_keys_server_keyboard');
  const keyboardLabel = keyboard === 'unicode' ? t('rdp.keyboard_characters') : t('rdp.keyboard_physical');
  const exchangeTitle = t('rdp.open_exchange_folder_in', { share: '\\\\tsclient\\Transferts' });

  // Narrow window: the session options go into a "…" menu.
  const { bar, options, collapsed } = useCollapse();
  const [menu, setMenu] = useState(false);

  return (
    <div className="rdp-toolbar" ref={bar}>
      <span className={`tab-dot status-${status}`} />
      <span className="rdp-title">{title}</span>
      <span className="spacer" />
      <button className="btn small ghost" title={t('rdp.send_ctrl_alt_del')} onClick={() => view.current?.ctrlAltDel()} disabled={!connected}>
        <Keyboard size={14} /> {t('rdp.ctrl_alt_del')}
      </button>
      {/* Always rendered: measured even when collapsed (hidden, inert). */}
      <div className={`rdp-options ${collapsed ? 'measure' : ''}`} ref={options} inert={collapsed} aria-hidden={collapsed}>
        <button className={`btn small ghost ${keyboard === 'unicode' ? 'on' : ''}`} title={keyboardTitle} onClick={toggleKeyboard}>
          <Languages size={14} /> {keyboardLabel}
        </button>
        {keyboard === 'unicode' && (
          <select
            className="toolbar-select"
            title={t('rdp.keyboard_layout_remote_session')}
            value={serverLayout}
            onChange={(e) => pickLayout(Number(e.target.value))}
          >
            {!layouts.some((l) => l.id === serverLayout) && <option value={serverLayout}>{t('rdp.server_layout')}</option>}
            {layouts.map((l) => (
              <option key={l.id} value={l.id}>{t('rdp.server', { name: l.name })}</option>
            ))}
          </select>
        )}
        <button className="btn small ghost" title={t('rdp.refresh_resolution_title')} onClick={refreshSize} disabled={!connected}>
          <RefreshCw size={14} /> {t('rdp.refresh_resolution')}
        </button>
        <button className="btn small ghost" title={t('rdp.type_clipboard_text_into')} onClick={typeClipboard} disabled={!connected}>
          <ClipboardType size={14} /> {t('rdp.type_clipboard')}
        </button>
        <button className="btn small ghost" title={exchangeTitle} onClick={() => api.openDropFolder()}>
          <FolderOpen size={14} /> {t('common.exchange_folder')}
        </button>
      </div>
      {collapsed && (
        <div className="rdp-more">
          <button className={`btn small ghost ${menu ? 'on' : ''}`} title={t('rdp.session_options')} onClick={() => setMenu((m) => !m)}>
            <MoreHorizontal size={15} />
          </button>
          {menu && (
            <OptionsMenu
              onClose={() => setMenu(false)}
              items={[
                { label: keyboardLabel, icon: <Languages size={14} />, title: keyboardTitle, onClick: toggleKeyboard },
                ...(keyboard === 'unicode'
                  ? layouts.map((l) => ({
                      label: t('rdp.server', { name: l.name }),
                      icon: l.id === serverLayout ? <Check size={14} /> : null,
                      indent: true,
                      onClick: () => pickLayout(l.id),
                    }))
                  : []),
                { separator: true },
                { label: t('rdp.refresh_resolution'), icon: <RefreshCw size={14} />, title: t('rdp.refresh_resolution_title'), onClick: refreshSize, disabled: !connected },
                { label: t('rdp.type_clipboard'), icon: <ClipboardType size={14} />, title: t('rdp.type_clipboard_text_into'), onClick: typeClipboard, disabled: !connected },
                { label: t('common.exchange_folder'), icon: <FolderOpen size={14} />, title: exchangeTitle, onClick: () => api.openDropFolder() },
              ]}
            />
          )}
        </div>
      )}
      {children}
    </div>
  );
}

// Space kept for the session title when deciding to collapse.
const TITLE_MIN = 110;

/**
 * Collapses the options when the toolbar lacks room for them. The options
 * stay in the DOM (hidden when collapsed) so that their width is always known;
 * in the full-screen bar, which is as wide as its content, the room is the
 * window's.
 */
function useCollapse() {
  const bar = useRef<HTMLDivElement>(null);
  const options = useRef<HTMLDivElement>(null);
  const [collapsed, setCollapsed] = useState(false);

  const measure = useCallback(() => {
    const b = bar.current;
    const o = options.current;
    if (!b || !o) return;
    const style = getComputedStyle(b);
    const gap = parseFloat(style.columnGap) || 0;
    let needed = (parseFloat(style.paddingLeft) || 0) + (parseFloat(style.paddingRight) || 0) + TITLE_MIN + o.offsetWidth + gap;
    for (const el of Array.from(b.children) as HTMLElement[]) {
      if (el === o || el.classList.contains('rdp-title') || el.classList.contains('spacer') || el.classList.contains('rdp-more')) continue;
      needed += el.offsetWidth + gap;
    }
    const hover = b.closest('.viewer-hover-bar');
    const room = hover ? (hover.parentElement?.clientWidth ?? window.innerWidth) - 24 : b.clientWidth;
    // A little hysteresis, so that a width at the limit does not flicker.
    setCollapsed((c) => (c ? needed > room - 8 : needed > room));
  }, []);

  useLayoutEffect(measure);
  useEffect(() => {
    const ro = new ResizeObserver(measure);
    if (bar.current) ro.observe(bar.current);
    if (options.current) ro.observe(options.current);
    window.addEventListener('resize', measure);
    return () => {
      ro.disconnect();
      window.removeEventListener('resize', measure);
    };
  }, [measure]);

  return { bar, options, collapsed };
}

interface OptionItem {
  label?: string;
  title?: string;
  icon?: React.ReactNode;
  onClick?: () => void;
  disabled?: boolean;
  separator?: boolean;
  indent?: boolean;
}

/** Drop-down menu of the "…" button, anchored below it. */
function OptionsMenu({ items, onClose }: { items: OptionItem[]; onClose: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const down = (e: MouseEvent) => {
      if (!ref.current?.parentElement?.contains(e.target as Node)) onClose();
    };
    const key = (e: KeyboardEvent) => e.key === 'Escape' && onClose();
    window.addEventListener('mousedown', down);
    window.addEventListener('blur', onClose);
    window.addEventListener('keydown', key);
    return () => {
      window.removeEventListener('mousedown', down);
      window.removeEventListener('blur', onClose);
      window.removeEventListener('keydown', key);
    };
  }, [onClose]);
  return (
    <div className="context-menu rdp-options-menu" ref={ref} role="menu">
      {items.map((it, i) =>
        it.separator ? (
          <div key={i} className="menu-sep" />
        ) : (
          <button
            key={i}
            role="menuitem"
            className={`menu-item ${it.indent ? 'indent' : ''}`}
            title={it.title}
            disabled={it.disabled}
            onClick={() => {
              onClose();
              it.onClick?.();
            }}
          >
            <span className="menu-icon">{it.icon}</span>
            <span className="menu-label">{it.label}</span>
          </button>
        ),
      )}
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
