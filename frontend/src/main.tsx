import { createRoot } from 'react-dom/client';
import '@xterm/xterm/css/xterm.css';
import './styles.css';
import App from './App';
import { ToastProvider } from './components/Toasts';
import { AskProvider } from './components/Ask';
import ViewerRoot from './rdp/ViewerRoot';
import { api } from './api';

const root = createRoot(document.getElementById('root')!);

// The same frontend serves the main window and detached RDP windows.
api
  .viewerInfo()
  .catch(() => null)
  .then((info) => {
    root.render(
      // No StrictMode: its double effects would open every session twice in dev.
      <ToastProvider>
        <AskProvider>{info?.url ? <ViewerRoot info={info} /> : <App />}</AskProvider>
      </ToastProvider>,
    );
  });
