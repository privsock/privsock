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
            t('{count} élément(s) copié(s) dans la session', { count: r.count }),
            t('Disponible(s) dans {share} ({dir})', { share: r.share, dir: r.dir }),
          ),
        )
        .catch((e) => toast('error', t('Copie vers la session impossible'), errorMessage(e)));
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
      <button className="btn small ghost" title={t('Envoyer Ctrl+Alt+Suppr')} onClick={() => view.current?.ctrlAltDel()} disabled={status !== 'connected'}>
        <Keyboard size={14} /> {t('Ctrl+Alt+Suppr')}
      </button>
      <button
        className={`btn small ghost ${keyboard === 'unicode' ? 'on' : ''}`}
        title={
          keyboard === 'unicode'
            ? t('Clavier caractères : les caractères tapés sont convertis en touches de la disposition du serveur choisie à côté. Cliquer pour envoyer les touches physiques.')
            : t('Touches physiques : la disposition clavier du serveur s’applique. Cliquer pour envoyer les caractères tapés.')
        }
        onClick={() => {
          onKeyboard(keyboard === 'unicode' ? 'scancode' : 'unicode');
          view.current?.focus();
        }}
      >
        <Languages size={14} /> {keyboard === 'unicode' ? t('Clavier : caractères') : t('Clavier : physique')}
      </button>
      {keyboard === 'unicode' && (
        <select
          className="toolbar-select"
          title={t('Disposition clavier de la session distante : les caractères tapés sont convertis en touches de cette disposition.')}
          value={serverLayout}
          onChange={(e) => {
            onServerLayout(Number(e.target.value));
            view.current?.focus();
          }}
        >
          {!layouts.some((l) => l.id === serverLayout) && <option value={serverLayout}>{t('Disposition du serveur…')}</option>}
          {layouts.map((l) => (
            <option key={l.id} value={l.id}>{t('Serveur : {name}', { name: l.name })}</option>
          ))}
        </select>
      )}
      <button className="btn small ghost" title={t('Saisir le texte du presse-papiers dans la session')} onClick={typeClipboard} disabled={status !== 'connected'}>
        <ClipboardType size={14} /> {t('Taper le presse-papiers')}
      </button>
      <button className="btn small ghost" title={t("Ouvrir le dossier d'échange ({share} dans la session)", { share: '\\\\tsclient\\Transferts' })} onClick={() => api.openDropFolder()}>
        <FolderOpen size={14} /> {t("Dossier d'échange")}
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
            <MonitorUp size={14} /> {t('Rattacher')}
          </button>
        ) : (
          <button className="btn small ghost" onClick={p.onDetach}>
            <ExternalLink size={14} /> {t('Détacher')}
          </button>
        )}
        <button className="btn small ghost danger-text" onClick={p.onClose}>
          <Power size={14} /> {t('Déconnecter')}
        </button>
      </RdpToolbar>
      {p.detached ? (
        <div className="rdp-detached">
          <ExternalLink size={28} />
          <strong>{t('Session affichée dans une fenêtre séparée')}</strong>
          <span className="muted">{t('La connexion reste ouverte dans l’application.')}</span>
          <button className="btn primary" onClick={p.onAttach}>
            <MonitorUp size={15} /> {t('Rattacher à l’onglet')}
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
