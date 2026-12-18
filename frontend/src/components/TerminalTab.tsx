import { useEffect, useRef, useState } from 'react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import { ExternalLink, Loader2, MonitorUp, Power, ShieldCheck } from 'lucide-react';
import { Browser } from '@wailsio/runtime';
import { api, errorMessage, Protocol, Settings } from '../api';
import { t } from '../i18n';
import { ClosedBanner } from './ClosedBanner';
import { ConnectCard } from './ConnectStepper';
import { connectStages, useTabProgress } from './connectStages';
import { IconButton } from './IconButton';
import SessionBar from './SessionBar';
import { resolveTerminalTheme } from '../terminal/themes';
import { subscribeStream } from '../terminal/sshStream';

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
  /** Protocol of the connection (icon colour of command-line client tabs). */
  protocol?: Protocol;
  /** Shown in its own window: the tab shows a notice and stops driving the terminal size. */
  detached?: boolean;
  onDetach?: () => void;
  onAttach?: () => void;
  /** Disconnect (the caller asks first when connected, and closes the tab). */
  onClose?: () => void;
  /** Its tile is the focused one (default true): only then does it take the keyboard focus. */
  focused?: boolean;
}

/** Creates an xterm terminal with the settings of the application. */
export function createTerminal(settings: Settings) {
  const xt = new Terminal({
    fontFamily: settings.terminalFont,
    fontSize: settings.terminalFontSize || 14,
    cursorBlink: true,
    allowProposedApi: true,
    scrollback: 10000,
    theme: resolveTerminalTheme(settings),
  });
  const fit = new FitAddon();
  xt.loadAddon(fit);
  xt.loadAddon(new WebLinksAddon((_e, uri) => Browser.OpenURL(uri)));
  return { xt, fit };
}

export default function TerminalTab({ tabId, connectionId, title, active, settings, onStatus, start, connectingText, protocol, detached, onDetach, onAttach, onClose, focused = true }: Props) {
  const focusedRef = useRef(focused);
  focusedRef.current = focused;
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
  // While detached, the detached window drives the session's size.
  const detachedRef = useRef(!!detached);
  detachedRef.current = !!detached;

  const update = (s: Status, msg = '') => {
    setStatus(s);
    setMessage(msg);
    onStatus(tabId, s);
  };

  // Unmounted (tab closed): a session whose start answers afterwards is closed then.
  const gone = useRef(false);

  // Create the terminal once.
  useEffect(() => {
    gone.current = false;
    const { xt, fit: f } = createTerminal(settings);
    xt.open(host.current!);
    term.current = xt;
    fit.current = f;
    const dataSub = xt.onData((d) => api.sshWrite(tabId, d).catch(() => {}));
    const resizeSub = xt.onResize(({ cols, rows }) => {
      if (!detachedRef.current) api.sshResize(tabId, cols, rows).catch(() => {});
    });
    const ro = new ResizeObserver(() => {
      if (host.current && host.current.offsetWidth > 0) f.fit();
    });
    ro.observe(host.current!);
    return () => {
      ro.disconnect();
      dataSub.dispose();
      resizeSub.dispose();
      gone.current = true;
      api.sshClose(tabId).catch(() => {});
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
    if (!detachedRef.current) fit.current?.fit();
  }, [settings.terminalFontSize, settings.terminalFont, settings.theme, settings.terminalTheme, settings.terminalThemes]);

  // (Re)connect. The output keeps coming while the session is detached: the
  // tab's terminal is complete when it shows the session again.
  useEffect(() => {
    const xt = term.current!;
    // The session may end before its start answers (ssh:closed first): it stays closed.
    let ended = false;
    const off = subscribeStream(tabId, {
      data: (b) => {
        xt.write(b);
        if (!readyRef.current) {
          readyRef.current = true;
          setReady(true);
        }
      },
      closed: (reason) => {
        ended = true;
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
        // Closed meanwhile: the backend registered the session only now, so it is closed now.
        if (gone.current) return void api.sshClose(tabId).catch(() => {});
        if (ended) return;
        update('connected');
        if (focusedRef.current) xt.focus();
      })
      .catch((e) => {
        if (gone.current || ended) return;
        const msg = errorMessage(e);
        connectStages.fail({ tabId }, msg);
        update('error', msg);
      });
    return off;
  }, [attempt]);

  // Shown again (tab activated, or re-attached): fit, and take the size
  // back from the detached window.
  const wasDetached = useRef(false);
  useEffect(() => {
    if (detached) {
      wasDetached.current = true;
      return;
    }
    const reattached = wasDetached.current;
    wasDetached.current = false;
    if (!active && !reattached) return;
    const id = setTimeout(() => {
      const xt = term.current;
      if (active) fit.current?.fit();
      if (xt) api.sshResize(tabId, xt.cols, xt.rows).catch(() => {});
      if (active && focusedRef.current) xt?.focus();
    }, 30);
    return () => clearTimeout(id);
  }, [active, detached]);

  // Its tile focused (keyboard shortcut, click in its tab bar): the terminal takes the keys.
  useEffect(() => {
    if (!focused || !active || detached) return;
    const id = setTimeout(() => term.current?.focus(), 30);
    return () => clearTimeout(id);
  }, [focused]);

  const connected = status === 'connected';
  return (
    <div className="terminal-tab" style={{ display: active ? 'flex' : 'none', background: resolveTerminalTheme(settings).background }}>
      <SessionBar kind={start ? 'psql' : 'ssh'} status={status} protocol={protocol} title={title}>
        {detached ? (
          onAttach && <IconButton icon={<MonitorUp size={16} />} label={t('rdp.reattach')} onClick={onAttach} />
        ) : (
          onDetach && <IconButton icon={<ExternalLink size={16} />} label={t('common.detach')} onClick={onDetach} disabled={!connected} />
        )}
        {onClose && <IconButton icon={<Power size={16} />} label={t('rdp.disconnect')} danger onClick={onClose} />}
      </SessionBar>
      <div className="terminal-body">
        <div className="terminal-host" ref={host} style={detached ? { visibility: 'hidden' } : undefined} />
        {detached && (
          <div className="rdp-detached terminal-detached">
            <ExternalLink size={20} />
            <strong>{t('rdp.session_displayed_in_separate')}</strong>
            <span className="muted">{t('rdp.connection_stays_open_in')}</span>
            {onAttach && (
              <button className="btn primary" onClick={onAttach}>
                <MonitorUp size={16} /> {t('rdp.reattach_to_tab')}
              </button>
            )}
          </div>
        )}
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
        {!detached && (status === 'closed' || (start && status === 'error')) && (
          <ClosedBanner
            className={status}
            message={status === 'error' ? t('terminal.connection_failed', { message }) : message}
            retryLabel={t('common.reconnect')}
            onRetry={() => setAttempt((a) => a + 1)}
          />
        )}
      </div>
    </div>
  );
}
