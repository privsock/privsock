import { useEffect } from 'react';
import { createRoot } from 'react-dom/client';
import '@xterm/xterm/css/xterm.css';
import './styles.css';
import App from './App';
import { ToastProvider } from './components/Toasts';
import { AskProvider } from './components/Ask';
import ViewerRoot from './rdp/ViewerRoot';
import DetachedTerminal from './terminal/DetachedTerminal';
import DetachedDb from './db/DetachedDb';
import DbTab from './db/DbTab';
import { api, AppState, ViewerInfo } from './api';
import { setLanguage, t } from './i18n';
import { setPlatform } from './shortcuts';

const root = createRoot(document.getElementById('root')!);

/** Development mode: a database tab on a local server (tools/devpg), with its optional walkthrough. */
function DevRoot({ autopilot }: { autopilot: boolean }) {
  useEffect(() => {
    if (autopilot) void import('./db/devAutopilot').then((m) => m.runAutopilot());
  }, []);
  return (
    <div className="app" style={{ position: 'relative' }}>
      <DbTab tabId="dev" connectionId="dev:local" title="dev" active onStatus={() => {}} onOpenPsql={() => {}} />
    </div>
  );
}

/**
 * Root of a window: the main one, or a detached session (remote desktop,
 * terminal, database tab); the development modes instead of the main window.
 */
function Root({ info, state }: { info: ViewerInfo | null; state: AppState | null }) {
  const q = new URLSearchParams(location.search);
  if (!info && (q.get('viewer') || q.get('detached'))) {
    // The session of a detached window ended before it opened.
    return (
      <div className="splash">
        <span className="muted">{t('app.detached_session_gone')}</span>
      </div>
    );
  }
  if (info?.kind === 'ssh') return <DetachedTerminal info={info} />;
  if (info?.kind === 'db') return <DetachedDb info={info} />;
  if (info?.url) return <ViewerRoot info={info} />;
  if (state?.dbDev) return <DevRoot autopilot={!!state.dbDevAutopilot} />;
  if (state?.benchUrl) {
    return <ViewerRoot bench info={{ kind: 'rdp', sessionId: 'bench', url: state.benchUrl, protocol: 'rdp', title: t('app.test_bench'), width: 1344, height: 800 }} />;
  }
  return <App />;
}

// The same frontend serves the main window and the detached windows. The
// language and the platform are known before the first render.
Promise.all([api.viewerInfo().catch(() => null), api.state().catch(() => null)])
  .then(([info, state]) => {
    if (state?.language) setLanguage(state.language);
    if (state?.os) setPlatform(state.os);
    root.render(
      // No StrictMode: its double effects would open every session twice in dev.
      <ToastProvider>
        <AskProvider>
          <Root info={info} state={state} />
        </AskProvider>
      </ToastProvider>,
    );
  });
