import { useEffect, useRef, useState } from 'react';
import { api, errorMessage, isDatabase, ViewerInfo } from '../api';
import { useAsk } from '../components/Ask';
import { ClosedBanner } from '../components/ClosedBanner';
import { confirmCloseSession } from '../components/confirmClose';
import { DetachActions } from '../components/DetachActions';
import SessionBar from '../components/SessionBar';
import { useWindowSettings } from '../components/useWindowSettings';
import { t } from '../i18n';
import { asProtocol } from '../protocols';
import { decodeBase64, joinStream, subscribeStream } from './sshStream';
import { resolveTerminalTheme } from './themes';
import { useXterm } from './useXterm';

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
  const settings = useWindowSettings();
  const [status, setStatus] = useState<'connecting' | 'connected' | 'closed'>('connecting');
  const [message, setMessage] = useState('');
  const protocol = asProtocol(info.protocol);
  const kind = protocol && isDatabase(protocol) ? 'psql' : 'ssh';
  // The terminal, once the settings are known; this window drives the session's size.
  const { term, fit, created } = useXterm(host, id, settings);

  useEffect(() => {
    const xt = term.current;
    const f = fit.current;
    if (!created || !xt || !f) return;
    const join = joinStream((b) => xt.write(b));
    const off = subscribeStream(id, {
      data: join.data,
      closed: (reason) => {
        xt.write(`\r\n\x1b[2m— ${reason} —\x1b[0m\r\n`);
        setStatus('closed');
        setMessage(reason);
      },
    });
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
      off();
    };
  }, [created]); // eslint-disable-line react-hooks/exhaustive-deps

  const disconnect = async () => {
    if (status === 'connected' && !(await confirmCloseSession(ask, settings, info.title))) return;
    // The backend closes this window with the session.
    api.sshClose(id);
  };

  return (
    <div className="viewer-root" style={{ background: settings ? resolveTerminalTheme(settings).background : undefined }}>
      <SessionBar kind={kind} status={status} protocol={protocol} title={info.title}>
        <DetachActions detached onAttach={() => api.sessionAttach(id)} onClose={disconnect} />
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
