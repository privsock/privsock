import { useEffect, useRef, useState } from 'react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import { Loader2, RotateCw, ShieldCheck, Unplug } from 'lucide-react';
import { BrowserOpenURL } from '../../wailsjs/runtime/runtime';
import { api, errorMessage, Settings } from '../api';
import { t } from '../i18n';

// One global listener per event, dispatched to the terminals by tab id.
type Handler = { data: (b: Uint8Array) => void; closed: (reason: string) => void };
const handlers = new Map<string, Handler>();
let wired = false;
function wire() {
  if (wired) return;
  wired = true;
  api.on('ssh:data', (id: string, b64: string) => {
    const bin = atob(b64);
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    handlers.get(id)?.data(bytes);
  });
  api.on('ssh:closed', (id: string, reason: string) => handlers.get(id)?.closed(reason));
}

const darkTheme = {
  background: '#14161b',
  foreground: '#d8dee9',
  cursor: '#5eb1ff',
  selectionBackground: '#2c4a6e',
  black: '#1d2026', red: '#f2777a', green: '#99cc99', yellow: '#ffcc66',
  blue: '#6699cc', magenta: '#cc99cc', cyan: '#66cccc', white: '#d3d0c8',
  brightBlack: '#5c6370', brightRed: '#ff8a8d', brightGreen: '#b5e8b5', brightYellow: '#ffd98a',
  brightBlue: '#8cbcf0', brightMagenta: '#e0b3e0', brightCyan: '#8ae6e6', brightWhite: '#ffffff',
};

const lightTheme = {
  background: '#fbfcfd',
  foreground: '#24292f',
  cursor: '#0969da',
  selectionBackground: '#b6d7ff',
  black: '#24292f', red: '#cf222e', green: '#116329', yellow: '#9a6700',
  blue: '#0969da', magenta: '#8250df', cyan: '#1b7c83', white: '#6e7781',
  brightBlack: '#57606a', brightRed: '#a40e26', brightGreen: '#1a7f37', brightYellow: '#633c01',
  brightBlue: '#218bff', brightMagenta: '#a475f9', brightCyan: '#3192aa', brightWhite: '#8c959f',
};

type Status = 'connecting' | 'connected' | 'closed' | 'error';

interface Props {
  tabId: string;
  connectionId: string;
  title: string;
  active: boolean;
  settings: Settings;
  onStatus: (tabId: string, status: Status) => void;
  /** Starts another program than ssh (psql); defaults to the SSH session. */
  start?: (cols: number, rows: number) => Promise<unknown>;
  /** Text of the connection overlay. */
  connectingText?: string;
}

export default function TerminalTab({ tabId, connectionId, title, active, settings, onStatus, start, connectingText }: Props) {
  const host = useRef<HTMLDivElement>(null);
  const term = useRef<Terminal | null>(null);
  const fit = useRef<FitAddon | null>(null);
  const [status, setStatus] = useState<Status>('connecting');
  const [message, setMessage] = useState('');
  const [attempt, setAttempt] = useState(0);

  const update = (s: Status, msg = '') => {
    setStatus(s);
    setMessage(msg);
    onStatus(tabId, s);
  };

  // Create the terminal once.
  useEffect(() => {
    wire();
    const t = new Terminal({
      fontFamily: settings.terminalFont,
      fontSize: settings.terminalFontSize || 14,
      cursorBlink: true,
      allowProposedApi: true,
      scrollback: 10000,
      theme: settings.theme === 'light' ? lightTheme : darkTheme,
    });
    const f = new FitAddon();
    t.loadAddon(f);
    t.loadAddon(new WebLinksAddon((_e, uri) => BrowserOpenURL(uri)));
    t.open(host.current!);
    term.current = t;
    fit.current = f;
    const dataSub = t.onData((d) => api.sshWrite(tabId, d).catch(() => {}));
    const resizeSub = t.onResize(({ cols, rows }) => api.sshResize(tabId, cols, rows).catch(() => {}));
    const ro = new ResizeObserver(() => {
      if (host.current && host.current.offsetWidth > 0) f.fit();
    });
    ro.observe(host.current!);
    return () => {
      ro.disconnect();
      dataSub.dispose();
      resizeSub.dispose();
      handlers.delete(tabId);
      api.sshClose(tabId);
      t.dispose();
    };
  }, []);

  // Live settings changes.
  useEffect(() => {
    const t = term.current;
    if (!t) return;
    t.options.fontSize = settings.terminalFontSize || 14;
    t.options.fontFamily = settings.terminalFont;
    t.options.theme = settings.theme === 'light' ? lightTheme : darkTheme;
    fit.current?.fit();
  }, [settings.terminalFontSize, settings.terminalFont, settings.theme]);

  // (Re)connect.
  useEffect(() => {
    const xt = term.current!;
    handlers.set(tabId, {
      data: (b) => xt.write(b),
      closed: (reason) => {
        xt.write(`\r\n\x1b[2m— ${reason} —\x1b[0m\r\n`);
        update('closed', reason);
      },
    });
    update('connecting');
    if (attempt > 0) xt.write(`\r\n\x1b[36m${t('terminal.reconnecting')}\x1b[0m\r\n`);
    fit.current?.fit();
    (start ? start(xt.cols, xt.rows) : api.sshStart(tabId, connectionId, xt.cols, xt.rows))
      .then(() => {
        update('connected');
        xt.focus();
      })
      .catch((e) => update('error', errorMessage(e)));
  }, [attempt]);

  useEffect(() => {
    if (active) {
      setTimeout(() => {
        fit.current?.fit();
        term.current?.focus();
      }, 30);
    }
  }, [active]);

  return (
    <div className="terminal-tab" style={{ display: active ? 'flex' : 'none' }}>
      <div className="terminal-host" ref={host} />
      {status === 'connecting' && (
        <div className="terminal-overlay">
          <div className="overlay-card">
            <Loader2 className="spin" size={26} />
            <div>
              <strong>{t('terminal.connecting_to', { name: title })}</strong>
              <p className="muted">
                <ShieldCheck size={13} /> {connectingText || t('terminal.retrieving_pam_mfa_caching')}
              </p>
            </div>
          </div>
        </div>
      )}
      {(status === 'error' || status === 'closed') && (
        <div className={`terminal-banner ${status}`}>
          <Unplug size={16} />
          <span>{status === 'error' ? t('terminal.connection_failed', { message }) : message}</span>
          <button className="btn small" onClick={() => setAttempt((a) => a + 1)}>
            <RotateCw size={14} /> {t('common.reconnect')}
          </button>
        </div>
      )}
    </div>
  );
}
