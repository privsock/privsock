import { createRoot } from 'react-dom/client';
import '@xterm/xterm/css/xterm.css';
import './styles.css';
import App from './App';
import { ToastProvider } from './components/Toasts';

createRoot(document.getElementById('root')!).render(
  // No StrictMode: its double effects would open every SSH session twice in dev.
  <ToastProvider>
    <App />
  </ToastProvider>,
);
