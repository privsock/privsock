import { useEffect, useState } from 'react';
import { AppWindow, ExternalLink, Power, RotateCw, ShieldCheck } from 'lucide-react';
import { api, errorMessage, Protocol } from '../api';
import { SessionConnectOverlay } from '../components/ConnectStepper';
import { useTabProgress } from '../components/connectStages';
import { IconButton } from '../components/IconButton';
import SessionBar from '../components/SessionBar';
import { t } from '../i18n';

export interface PsmTabProps {
  tabId: string;
  title: string;
  /** Protocol of the target (icon colour). */
  protocol?: Protocol;
  status: string;
  /** The HTML5 gateway; undefined while the PSM connection is asked. */
  url?: string;
  /** The session shows in its own window (false: the browser is offered). */
  window?: boolean;
  /** Shown in its tile. */
  active: boolean;
  onStatus: (tabId: string, status: string) => void;
  /** A new PSM connection for this tab (the request is one-time: no plain reload). */
  onReload: () => void;
  /** The portal says an approval is required: offered when the connection fails. */
  onRequestAccess?: () => void;
  onClose: () => void;
}

/**
 * PSM session tab. The session itself shows in its own window (a native
 * webview whose main document is the HTML5 gateway: a frame of the
 * application cannot get the gateway's cookies); the tab follows it — Show
 * the window, Reload (a new connection), Disconnect (closes the window) — or,
 * without session windows, offers the browser.
 */
export default function PsmTab(p: PsmTabProps) {
  const progress = useTabProgress(p.tabId);
  const [browser, setBrowser] = useState<{ opened?: boolean; error?: string }>({});
  const shown = p.window === true && p.status === 'connected';
  // Reload asks a new request (one-time): the browser can be offered again.
  useEffect(() => {
    if (p.status === 'connecting') setBrowser({});
  }, [p.status]);

  const showWindow = async () => {
    if (!(await api.psmFocus(p.tabId).catch(() => false))) p.onStatus(p.tabId, 'closed');
  };

  const openInBrowser = async () => {
    try {
      await api.psmOpenInBrowser(p.tabId);
      setBrowser({ opened: true });
    } catch (e) {
      setBrowser({ error: errorMessage(e) || t('common.error') });
    }
  };

  const reload = (
    <button className="btn primary" onClick={p.onReload}>
      <RotateCw size={16} /> {t('psm.reload')}
    </button>
  );

  return (
    <div className="psm-tab" style={{ display: p.active ? 'flex' : 'none' }}>
      <SessionBar kind="psm" status={p.status} protocol={p.protocol} title={p.title}>
        {shown && <IconButton icon={<AppWindow size={16} />} label={t('psm.show_window')} onClick={() => void showWindow()} />}
        <IconButton icon={<RotateCw size={16} />} label={t('psm.reload')} onClick={p.onReload} disabled={p.status === 'connecting'} />
        <IconButton icon={<Power size={16} />} label={t('rdp.disconnect')} danger onClick={p.onClose} />
      </SessionBar>
      <div className="psm-body">
        {shown && (
          <div className="rdp-detached psm-notice" role="status">
            <AppWindow size={20} />
            <strong>{t('psm.window_open')}</strong>
            <span className="muted">{t('psm.window_open_detail')}</span>
            <button className="btn primary" onClick={() => void showWindow()}>
              <AppWindow size={16} /> {t('psm.show_window')}
            </button>
          </div>
        )}
        {p.window === true && p.status === 'closed' && (
          <div className="rdp-detached psm-notice" role="status">
            <strong>{t('psm.window_closed')}</strong>
            {reload}
          </div>
        )}
        {p.url && p.window === false && (
          <div className="rdp-detached psm-notice" role="status">
            <ExternalLink size={20} />
            <strong>{t('psm.browser_only')}</strong>
            <span className="muted">{t('psm.browser_only_detail')}</span>
            {browser.opened ? (
              <span className="muted">{t('psm.opened_in_browser')}</span>
            ) : (
              <button className="btn primary" onClick={openInBrowser}>
                <ExternalLink size={16} /> {t('psm.open_in_browser')}
              </button>
            )}
            {browser.error && (
              <>
                <span className="connect-message">{browser.error}</span>
                {reload}
              </>
            )}
          </div>
        )}
        <SessionConnectOverlay
          phase={p.status === 'connecting' ? 'connecting' : p.status === 'error' ? 'failed' : null}
          title={p.title}
          kind="psm"
          progress={progress}
          onRetry={p.onReload}
          retryLabel={t('common.reconnect')}
        >
          {p.onRequestAccess && (
            <button type="button" className="btn small" onClick={p.onRequestAccess}>
              <ShieldCheck size={14} /> {t('access.request_access')}
            </button>
          )}
        </SessionConnectOverlay>
      </div>
    </div>
  );
}
