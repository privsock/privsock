import { useEffect, useRef, useState } from 'react';
import { MonitorUp, Power } from 'lucide-react';
import type { Terminal } from '@xterm/xterm';
import type { FitAddon } from '@xterm/addon-fit';
import { api, errorMessage, isDatabase, Protocol, Settings, ViewerInfo } from '../api';
import { useAsk } from '../components/Ask';
import { ClosedBanner } from '../components/ClosedBanner';
import { confirmCloseSession } from '../components/confirmClose';
import { IconButton } from '../components/IconButton';
import SessionBar from '../components/SessionBar';
import { createTerminal } from '../components/TerminalTab';
import { t } from '../i18n';
import { decodeBase64, joinStream, subscribeStream } from './sshStream';
import { resolveTerminalTheme } from './themes';

const PROTOCOLS: readonly Protocol[] = ['rdp', 'ssh', 'postgres', 'mysql', 'oracle'];

/**
 * Root of a detached terminal window (SSH, or a database command-line
 * client): a terminal bound to the session that keeps running in the
 * backend. It shows the recent output (scrollback) then the live output, and
 * drives the session's size while shown. Closing the window gives the
 * session back to its tab.
 */
export default function DetachedTerminal({ info }: { info: ViewerInfo }) {
  const id = info.sessionId;
  const ask = useAsk();
  const host = useRef<HTMLDivElement>(null);
  const term = useRef<Terminal | null>(null);
  const fit = useRef<FitAddon | null>(null);
  const [settings, setSettings] = useState<Settings | null>(null);
  const [status, setStatus] = useState<'connecting' | 'connected' | 'closed'>('connecting');
  const [message, setMessage] = useState('');
  const protocol = PROTOCOLS.find((p) => p === info.protocol);
  const kind = protocol && isDatabase(protocol) ? 'psql' : 'ssh';

  useEffect(() => {
    api.settings().then(setSettings).catch(() => {});
    const off = api.on('settings:changed', () => api.settings().then(setSettings).catch(() => {}));
    return off;
  }, []);
  useEffect(() => {
    document.documentElement.dataset.theme = settings?.theme || 'dark';
    const xt = term.current;
    if (xt && settings) {
      xt.options.fontSize = settings.terminalFontSize || 14;
      xt.options.fontFamily = settings.terminalFont;
      xt.options.theme = resolveTerminalTheme(settings);
      fit.current?.fit();
    }
  }, [settings]);

  // The terminal, once the settings are known.
  const ready = !!settings;
  useEffect(() => {
    if (!settings || !host.current) return;
    const { xt, fit: f } = createTerminal(settings);
    xt.open(host.current);
    term.current = xt;
    fit.current = f;
    const join = joinStream((b) => xt.write(b));
    const off = subscribeStream(id, {
      data: join.data,
      closed: (reason) => {
        xt.write(`\r\n\x1b[2m— ${reason} —\x1b[0m\r\n`);
        setStatus('closed');
        setMessage(reason);
      },
    });
    const dataSub = xt.onData((d) => api.sshWrite(id, d).catch(() => {}));
    const resizeSub = xt.onResize(({ cols, rows }) => api.sshResize(id, cols, rows).catch(() => {}));
    const ro = new ResizeObserver(() => {
      if (host.current && host.current.offsetWidth > 0) f.fit();
    });
    ro.observe(host.current);
    let alive = true;
    api
      .sshScrollback(id)
      .then((sb) => {
        if (!alive) return;
        join.start(decodeBase64(sb.data), sb.end);
        f.fit();
        // This window shows the session: it drives its size.
        api.sshResize(id, xt.cols, xt.rows).catch(() => {});
        setStatus((s) => (s === 'closed' ? s : 'connected'));
        xt.focus();
      })
      .catch((e) => {
        if (!alive) return;
        join.start(new Uint8Array(), 0);
        setStatus('closed');
        setMessage(errorMessage(e));
      });
    return () => {
      alive = false;
      ro.disconnect();
      dataSub.dispose();
      resizeSub.dispose();
      off();
      xt.dispose();
    };
  }, [ready]); // eslint-disable-line react-hooks/exhaustive-deps

  const disconnect = async () => {
    if (status === 'connected' && !(await confirmCloseSession(ask, settings, info.title))) return;
    // The backend closes this window with the session.
    api.sshClose(id);
  };

  return (
    <div className="viewer-root" style={{ background: settings ? resolveTerminalTheme(settings).background : undefined }}>
      <SessionBar kind={kind} status={status} protocol={protocol} title={info.title}>
        <IconButton icon={<MonitorUp size={16} />} label={t('rdp.reattach')} onClick={() => api.sessionAttach(id)} />
        <IconButton icon={<Power size={16} />} label={t('rdp.disconnect')} danger onClick={disconnect} />
      </SessionBar>
      <div className="terminal-body">
        <div className="terminal-host" ref={host} />
        {status === 'closed' && (
          <ClosedBanner className="closed" message={message || t('ssh.session_ended_detached')} retryLabel={t('rdp.reattach_to_tab')} onRetry={() => api.sessionAttach(id)} />
        )}
      </div>
    </div>
  );
}
