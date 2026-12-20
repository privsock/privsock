import { useRef, useState } from 'react';
import { ConnectCard } from '../components/ConnectStepper';
import { useTabProgress } from '../components/connectStages';
import { DetachActions, DetachedNotice } from '../components/DetachActions';
import { useDropToSession, useServerLayout } from './hooks';
import type { KeyboardMode } from './keyboard';
import { RdpToolbar } from './RdpToolbar';
import RdpView, { RdpState, RdpViewHandle } from './RdpView';
import type { ResolutionMode } from './resolution';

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
        <DetachActions detached={p.detached} onDetach={p.onDetach} onAttach={p.onAttach} detachDisabled={pending} onClose={p.onClose} />
      </RdpToolbar>
      {pending ? (
        <div className="rdp-view">
          <ConnectCard title={p.title} kind="rdp" progress={progress} />
        </div>
      ) : p.detached ? (
        <DetachedNotice onAttach={p.onAttach} />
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
