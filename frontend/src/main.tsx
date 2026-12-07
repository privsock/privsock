import { createRoot } from 'react-dom/client';
import '@xterm/xterm/css/xterm.css';
import './styles.css';
import App from './App';
import { ToastProvider } from './components/Toasts';
import { AskProvider } from './components/Ask';
import ViewerRoot from './rdp/ViewerRoot';
import DetachedTerminal from './terminal/DetachedTerminal';
import DetachedDb from './db/DetachedDb';
import { api, ViewerInfo } from './api';
import { setLanguage, t } from './i18n';
import { setPlatform } from './shortcuts';

const root = createRoot(document.getElementById('root')!);

/** Root of a window: the main one, or a detached session (remote desktop, terminal, database tab). */
function Root({ info }: { info: ViewerInfo | null }) {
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
          <Root info={info} />
        </AskProvider>
      </ToastProvider>,
    );
  });
