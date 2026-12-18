import { useCallback, useEffect, useRef, useState } from 'react';
import { Maximize2, Minimize2 } from 'lucide-react';
import { Window } from '@wailsio/runtime';
import type { Settings, ViewerInfo } from '../api';
import { api } from '../api';
import { IconButton } from '../components/IconButton';
import { t } from '../i18n';
import RdpView, { RdpViewHandle } from './RdpView';
import type { KeyboardMode } from './keyboard';
import { resolutionMode } from './resolution';
import { RdpToolbar, useDropToSession, useServerLayout } from './RdpTab';
import { shortcutLabel } from '../shortcuts';

/** Root of a detached RDP window (a window of the application on the same session). */
export default function ViewerRoot({ info, bench }: { info: ViewerInfo; bench?: boolean }) {
  const view = useRef<RdpViewHandle | null>(null);
  const [status, setStatus] = useState('connecting');
  const [settings, setSettings] = useState<Settings | null>(null);
  const [fullscreen, setFullscreen] = useState(false);
  const [keyboard, setKeyboard] = useState<KeyboardMode>('scancode');
  const [display, setDisplay] = useState<boolean | undefined>(undefined);
  const dropFiles = useDropToSession();
  const [serverLayout, setServerLayout] = useServerLayout(settings ? settings.rdpKeyboardLayout || '' : undefined);

  // The settings, then their changes (theme, resolution…: settings:changed);
  // the keyboard mode is the session's own once chosen.
  useEffect(() => {
    let first = true;
    const load = () =>
      api
        .settings()
        .then((s) => {
          setSettings(s);
          if (first) setKeyboard(s.rdpKeyboard === 'unicode' ? 'unicode' : 'scancode');
          first = false;
        })
        .catch(() => {});
    load();
    return api.on('settings:changed', load);
  }, []);
  useEffect(() => {
    document.documentElement.dataset.theme = settings?.theme || 'dark';
  }, [settings?.theme]);

  const toggleFullscreen = useCallback(async () => {
    if (await Window.IsFullscreen()) Window.UnFullscreen();
    else Window.Fullscreen();
    view.current?.focus();
  }, []);

  // The window can also leave full screen by itself (macOS green button,
  // Mission Control…): follow its real state.
  useEffect(() => {
    const sync = () => Window.IsFullscreen().then(setFullscreen).catch(() => {});
    window.addEventListener('resize', sync);
    sync();
    return () => window.removeEventListener('resize', sync);
  }, []);

  // Ctrl+Alt+Enter toggles full screen (caught before the session sees it).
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
    <RdpToolbar title={info.title} status={status} view={view} keyboard={keyboard} onKeyboard={setKeyboard} serverLayout={serverLayout} onServerLayout={setServerLayout} display={display}>
      <IconButton
        icon={fullscreen ? <Minimize2 size={16} /> : <Maximize2 size={16} />}
        label={fullscreen ? t('rdp.exit_full_screen') : t('common.full_screen')}
        shortcut={shortcutLabel('Ctrl+Alt+Enter')}
        onClick={toggleFullscreen}
      />
    </RdpToolbar>
  );

  return (
    <div className={`viewer-root ${fullscreen ? 'fullscreen' : ''}`}>
      {/* In full screen the toolbar slides in when the pointer reaches the top edge. */}
      {fullscreen ? <div className="viewer-hover-bar">{toolbar}</div> : toolbar}
      <RdpView ref={view} url={info.url} title={info.title} active onState={(s) => setStatus(s)} onStats={bench ? (r) => api.benchReport(r) : undefined} onFiles={bench ? undefined : dropFiles} onDisplay={setDisplay} keyboard={keyboard} serverLayout={serverLayout} resolution={resolutionMode(settings)} />
    </div>
  );
}
