import { useCallback, useEffect, useRef, useState } from 'react';
import { Maximize2, Minimize2 } from 'lucide-react';
import { WindowFullscreen, WindowIsFullscreen, WindowUnfullscreen } from '../../wailsjs/runtime/runtime';
import type { Settings, ViewerInfo } from '../api';
import { api } from '../api';
import { t } from '../i18n';
import RdpView, { RdpViewHandle } from './RdpView';
import type { KeyboardMode } from './keyboard';
import { resolutionMode } from './resolution';
import { RdpToolbar, useDropToSession, useServerLayout } from './RdpTab';

/** Root of a detached RDP window (second process of the application). */
export default function ViewerRoot({ info, bench }: { info: ViewerInfo; bench?: boolean }) {
  const view = useRef<RdpViewHandle | null>(null);
  const [status, setStatus] = useState('connecting');
  const [settings, setSettings] = useState<Settings | null>(null);
  const [fullscreen, setFullscreen] = useState(false);
  const [keyboard, setKeyboard] = useState<KeyboardMode>('scancode');
  const dropFiles = useDropToSession();
  const [serverLayout, setServerLayout] = useServerLayout(settings ? settings.rdpKeyboardLayout || '' : undefined);

  useEffect(() => {
    api
      .settings()
      .then((s) => {
        setSettings(s);
        setKeyboard(s.rdpKeyboard === 'unicode' ? 'unicode' : 'scancode');
      })
      .catch(() => {});
  }, []);
  useEffect(() => {
    document.documentElement.dataset.theme = settings?.theme || 'dark';
  }, [settings?.theme]);

  const toggleFullscreen = useCallback(async () => {
    if (await WindowIsFullscreen()) WindowUnfullscreen();
    else WindowFullscreen();
    view.current?.focus();
  }, []);

  // The window can also leave full screen by itself (macOS green button,
  // Mission Control…): follow its real state.
  useEffect(() => {
    const sync = () => WindowIsFullscreen().then(setFullscreen).catch(() => {});
    window.addEventListener('resize', sync);
    sync();
    return () => window.removeEventListener('resize', sync);
  }, []);

  // Ctrl+Alt+Entrée toggles full screen (caught before the session sees it).
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Enter' && e.ctrlKey && e.altKey) {
        e.preventDefault();
        e.stopPropagation();
        toggleFullscreen();
      }
    };
    window.addEventListener('keydown', key, true);
    return () => window.removeEventListener('keydown', key, true);
  }, [toggleFullscreen]);

  const toolbar = (
    <RdpToolbar title={info.title} status={status} view={view} keyboard={keyboard} onKeyboard={setKeyboard} serverLayout={serverLayout} onServerLayout={setServerLayout}>
      <button className="btn small ghost" title={t('Plein écran (Ctrl+Alt+Entrée)')} onClick={toggleFullscreen}>
        {fullscreen ? <Minimize2 size={14} /> : <Maximize2 size={14} />} {fullscreen ? t('Quitter le plein écran') : t('Plein écran')}
      </button>
    </RdpToolbar>
  );

  return (
    <div className={`viewer-root ${fullscreen ? 'fullscreen' : ''}`}>
      {/* In full screen the toolbar slides in when the pointer reaches the top edge. */}
      {fullscreen ? <div className="viewer-hover-bar">{toolbar}</div> : toolbar}
      <RdpView ref={view} url={info.url} title={info.title} active onState={(s) => setStatus(s)} onStats={bench ? (r) => api.benchReport(r) : undefined} onFiles={bench ? undefined : dropFiles} keyboard={keyboard} serverLayout={serverLayout} resolution={resolutionMode(settings)} />
    </div>
  );
}
