import { useCallback, useRef } from 'react';
import { ClipboardType, ExternalLink, FolderOpen, Keyboard, MonitorUp, Power } from 'lucide-react';
import { api, errorMessage } from '../api';
import { useToast } from '../components/Toasts';
import RdpView, { RdpState, RdpViewHandle } from './RdpView';

interface ToolbarProps {
  title: string;
  status: string;
  view: React.RefObject<RdpViewHandle | null>;
  children?: React.ReactNode;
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
        .then((r) => toast('success', `${r.count} élément(s) copié(s) dans la session`, `Disponible(s) dans ${r.share} (${r.dir})`))
        .catch((e) => toast('error', 'Copie vers la session impossible', errorMessage(e)));
    },
    [toast],
  );
}

/** Actions shared by the tab and the detached window. */
export function RdpToolbar({ title, status, view, children }: ToolbarProps) {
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
      <button className="btn small ghost" title="Envoyer Ctrl+Alt+Suppr" onClick={() => view.current?.ctrlAltDel()} disabled={status !== 'connected'}>
        <Keyboard size={14} /> Ctrl+Alt+Suppr
      </button>
      <button className="btn small ghost" title="Saisir le texte du presse-papiers dans la session" onClick={typeClipboard} disabled={status !== 'connected'}>
        <ClipboardType size={14} /> Taper le presse-papiers
      </button>
      <button className="btn small ghost" title="Ouvrir le dossier d'échange (\\tsclient\Transferts dans la session)" onClick={() => api.openDropFolder()}>
        <FolderOpen size={14} /> Dossier d'échange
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
}

export default function RdpTab(p: Props) {
  const view = useRef<RdpViewHandle | null>(null);
  const dropFiles = useDropToSession();
  return (
    <div className="rdp-tab" style={{ display: p.active ? 'flex' : 'none' }}>
      <RdpToolbar title={p.title} status={p.status} view={view}>
        {p.detached ? (
          <button className="btn small ghost" onClick={p.onAttach}>
            <MonitorUp size={14} /> Rattacher
          </button>
        ) : (
          <button className="btn small ghost" onClick={p.onDetach}>
            <ExternalLink size={14} /> Détacher
          </button>
        )}
        <button className="btn small ghost danger-text" onClick={p.onClose}>
          <Power size={14} /> Déconnecter
        </button>
      </RdpToolbar>
      {p.detached ? (
        <div className="rdp-detached">
          <ExternalLink size={28} />
          <strong>Session affichée dans une fenêtre séparée</strong>
          <span className="muted">La connexion reste ouverte dans l’application.</span>
          <button className="btn primary" onClick={p.onAttach}>
            <MonitorUp size={15} /> Rattacher à l’onglet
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
        />
      )}
    </div>
  );
}
