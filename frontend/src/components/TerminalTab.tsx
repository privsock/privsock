import { useEffect, useRef, useState } from 'react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import { Loader2, ShieldCheck } from 'lucide-react';
import { Browser } from '@wailsio/runtime';
import { api, errorMessage, Settings } from '../api';
import { t } from '../i18n';
import { ClosedBanner } from './ClosedBanner';
import { ConnectCard } from './ConnectStepper';
import { connectStages, useTabProgress } from './connectStages';
import { resolveTerminalTheme } from '../terminal/themes';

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
  // SSH: connection steps, shown until the session is done or prints something
  // (with OpenSSH, the client authenticates after it started).
  const progress = useTabProgress(tabId);
  const [ready, setReady] = useState(false);
  const readyRef = useRef(false);

  const update = (s: Status, msg = '') => {
    setStatus(s);
    setMessage(msg);
    onStatus(tabId, s);
  };

  // Create the terminal once.
  useEffect(() => {
    wire();
    const xt = new Terminal({
      fontFamily: settings.terminalFont,
      fontSize: settings.terminalFontSize || 14,
      cursorBlink: true,
      allowProposedApi: true,
      scrollback: 10000,
      theme: resolveTerminalTheme(settings),
    });
    const f = new FitAddon();
    xt.loadAddon(f);
    xt.loadAddon(new WebLinksAddon((_e, uri) => Browser.OpenURL(uri)));
    xt.open(host.current!);
    term.current = xt;
    fit.current = f;
    const dataSub = xt.onData((d) => api.sshWrite(tabId, d).catch(() => {}));
    const resizeSub = xt.onResize(({ cols, rows }) => api.sshResize(tabId, cols, rows).catch(() => {}));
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
      xt.dispose();
    };
  }, []);

  // Live settings changes.
  useEffect(() => {
    const xt = term.current;
    if (!xt) return;
    xt.options.fontSize = settings.terminalFontSize || 14;
    xt.options.fontFamily = settings.terminalFont;
    xt.options.theme = resolveTerminalTheme(settings);
    fit.current?.fit();
  }, [settings.terminalFontSize, settings.terminalFont, settings.theme, settings.terminalTheme, settings.terminalThemes]);

  // (Re)connect.
  useEffect(() => {
    const xt = term.current!;
    handlers.set(tabId, {
      data: (b) => {
        xt.write(b);
        if (!readyRef.current) {
          readyRef.current = true;
          setReady(true);
        }
      },
      closed: (reason) => {
        xt.write(`\r\n\x1b[2m— ${reason} —\x1b[0m\r\n`);
        update('closed', reason);
      },
    });
    update('connecting');
    connectStages.reset({ tabId });
    readyRef.current = false;
    setReady(false);
    if (attempt > 0) xt.write(`\r\n\x1b[36m${t('terminal.reconnecting')}\x1b[0m\r\n`);
    fit.current?.fit();
    (start ? start(xt.cols, xt.rows) : api.sshStart(tabId, connectionId, xt.cols, xt.rows))
      .then(() => {
        update('connected');
        xt.focus();
      })
      .catch((e) => {
        const msg = errorMessage(e);
        connectStages.fail({ tabId }, msg);
        update('error', msg);
      });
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
    <div className="terminal-tab" style={{ display: active ? 'flex' : 'none', background: resolveTerminalTheme(settings).background }}>
      <div className="terminal-host" ref={host} />
      {/* SSH: the connection steps, then the failed step with Reconnect. */}
      {!start && (status === 'connecting' || (status === 'connected' && !ready && progress?.stage !== 'done')) && <ConnectCard title={title} kind="ssh" progress={progress} />}
      {!start && status === 'error' && (
        <ConnectCard title={title} kind="ssh" progress={progress} error={message} onRetry={() => setAttempt((a) => a + 1)} retryLabel={t('common.reconnect')} />
      )}
      {/* Command-line client (psql…): started locally, a simple notice. */}
      {start && status === 'connecting' && (
        <div className="terminal-overlay">
          <div className="overlay-card">
            <Loader2 className="spin" size={20} />
            <div>
              <strong>{t('terminal.connecting_to', { name: title })}</strong>
              <p className="muted">
                <ShieldCheck size={14} /> {connectingText || t('terminal.retrieving_pam_mfa_caching')}
              </p>
            </div>
          </div>
        </div>
      )}
      {(status === 'closed' || (start && status === 'error')) && (
        <ClosedBanner
          className={status}
          message={status === 'error' ? t('terminal.connection_failed', { message }) : message}
          retryLabel={t('common.reconnect')}
          onRetry={() => setAttempt((a) => a + 1)}
        />
      )}
    </div>
  );
}
