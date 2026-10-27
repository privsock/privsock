import { createRoot } from 'react-dom/client';
import '@xterm/xterm/css/xterm.css';
import './styles.css';
import App from './App';
import { ToastProvider } from './components/Toasts';
import { AskProvider } from './components/Ask';
import ViewerRoot from './rdp/ViewerRoot';
import { api } from './api';
import { setLanguage } from './i18n';

const root = createRoot(document.getElementById('root')!);

// The same frontend serves the main window and detached RDP windows. The
// language is known before the first render.
Promise.all([api.viewerInfo().catch(() => null), api.state().catch(() => null)])
  .then(([info, state]) => {
    if (state?.language) setLanguage(state.language);
    root.render(
      // No StrictMode: its double effects would open every session twice in dev.
      <ToastProvider>
        <AskProvider>{info?.url ? <ViewerRoot info={info} /> : <App />}</AskProvider>
      </ToastProvider>,
    );
  });
