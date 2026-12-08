import { useEffect, useRef, useState } from 'react';
import { ExternalLink, Power, RotateCw, ShieldAlert } from 'lucide-react';
import { api, errorMessage, Protocol } from '../api';
import { ConnectCard } from '../components/ConnectStepper';
import { connectStages, useTabProgress } from '../components/connectStages';
import { IconButton } from '../components/IconButton';
import SessionBar from '../components/SessionBar';
import { t } from '../i18n';
import { takePsmRequest } from './psmRequests';

/**
 * Sandbox of the gateway frame: its own (remote) origin, scripts, forms,
 * pointer lock, popups (still sandboxed), dialogs and downloads; never
 * allow-top-navigation*: the gateway cannot navigate the application away.
 */
export const PSM_SANDBOX = 'allow-scripts allow-same-origin allow-forms allow-pointer-lock allow-popups allow-modals allow-downloads';
/** Features an HTML5 remote desktop client needs. */
export const PSM_ALLOW = 'clipboard-read; clipboard-write; fullscreen';

/**
 * Whether the frame still shows its initial empty document (its load event
 * may come after the request is posted, depending on the engine). The gateway
 * page is another origin: reading its location throws, and nothing else of
 * the frame is ever read.
 */
function isBlank(f: HTMLIFrameElement | null): boolean {
  try {
    return f?.contentWindow?.location.href === 'about:blank';
  } catch {
    return false;
  }
}

/** Name of the gateway frame of a tab (target of the posted form). */
export const psmFrameName = (tabId: string) => `psm-frame-${tabId.replace(/[^\w-]/g, '_')}`;

export interface PsmTabProps {
  tabId: string;
  connectionId: string;
  title: string;
  /** Protocol of the target (icon colour). */
  protocol?: Protocol;
  status: string;
  /** The HTML5 gateway; undefined while the PSM connection is asked. */
  url?: string;
  /** The gateway lets the application frame its pages (false: notice and browser fallback). */
  framed?: boolean;
  /** Connection attempt: each one brings a new one-time request, posted once. */
  attempt: number;
  /** Shown in its tile. */
  active: boolean;
  /** Its tile is focused: the gateway frame takes the keyboard. */
  focused: boolean;
  onStatus: (tabId: string, status: string) => void;
  /** A new PSM connection in this tab (the request is one-time: no plain reload). */
  onReload: () => void;
  onClose: () => void;
}

/**
 * PSM session tab: the platform's HTML5 gateway in a sandboxed frame. The
 * one-time request is posted once to the frame by a hidden form built on the
 * spot (then removed: the token never stays in the DOM nor in a state). The
 * frame is a remote origin: the application never reads it, and the Wails
 * runtime ignores messages of child frames (see AGENTS.md).
 */
export default function PsmTab(p: PsmTabProps) {
  const progress = useTabProgress(p.tabId);
  const frame = useRef<HTMLIFrameElement>(null);
  const formHost = useRef<HTMLDivElement>(null);
  // Attempt whose request was posted (load events before it: the empty frame).
  const posted = useRef(0);
  const [lost, setLost] = useState(false);
  const [browser, setBrowser] = useState<{ opened?: boolean; error?: string }>({});
  const latest = useRef(p);
  latest.current = p;
  const name = psmFrameName(p.tabId);
  const showFrame = !!p.url && p.framed === true;

  // Posts the gateway request of this attempt to the frame, once.
  useEffect(() => {
    setLost(false);
    setBrowser({});
    if (!showFrame || posted.current === p.attempt) return;
    const req = takePsmRequest(p.tabId);
    if (!req || !formHost.current) {
      setLost(true);
      return;
    }
    posted.current = p.attempt;
    const form = document.createElement('form');
    form.method = 'post';
    form.action = req.url;
    form.target = name;
    form.hidden = true;
    const field = document.createElement('input');
    field.type = 'hidden';
    field.name = 'PSMGWRequest';
    field.value = req.token;
    form.appendChild(field);
    formHost.current.appendChild(form);
    try {
      // The entry list is built synchronously: the token can go right after.
      form.submit();
    } finally {
      field.value = '';
      form.remove();
    }
  }, [p.attempt, showFrame]);

  // The gateway page loaded (not the empty frame): the session is shown.
  const onLoad = () => {
    const cur = latest.current;
    if (posted.current !== cur.attempt || cur.status === 'connected' || isBlank(frame.current)) return;
    connectStages.handle({ tabId: cur.tabId, connectionId: cur.connectionId, stage: 'done' });
    cur.onStatus(cur.tabId, 'connected');
  };

  // Shown in the focused tile: the gateway frame takes the keyboard.
  useEffect(() => {
    if (!p.focused || !p.active || !showFrame) return;
    const id = setTimeout(() => frame.current?.focus(), 30);
    return () => clearTimeout(id);
  }, [p.focused, p.active, showFrame, p.attempt]);

  // A click into the gateway frame focuses its tile: not every engine reports
  // it as a focus of the frame element, but the window always loses the focus
  // to the frame (the tile listens to focusin).
  useEffect(() => {
    if (!showFrame) return;
    const onBlur = () => {
      const f = frame.current;
      if (f && document.activeElement === f) f.dispatchEvent(new FocusEvent('focusin', { bubbles: true }));
    };
    window.addEventListener('blur', onBlur);
    return () => window.removeEventListener('blur', onBlur);
  }, [showFrame]);

  const openInBrowser = async () => {
    try {
      await api.psmOpenInBrowser(p.tabId);
      setBrowser({ opened: true });
    } catch (e) {
      setBrowser({ error: errorMessage(e) || t('common.error') });
    }
  };

  return (
    <div className="psm-tab" style={{ display: p.active ? 'flex' : 'none' }}>
      <SessionBar kind="psm" status={p.status} protocol={p.protocol} title={p.title}>
        <IconButton icon={<RotateCw size={16} />} label={t('psm.reload')} onClick={p.onReload} disabled={p.status === 'connecting'} />
        <IconButton icon={<Power size={16} />} label={t('rdp.disconnect')} danger onClick={p.onClose} />
      </SessionBar>
      <div className="psm-body">
        <div ref={formHost} hidden />
        {showFrame && (
          <iframe
            key={p.attempt}
            ref={frame}
            name={name}
            title={t('psm.frame_title', { name: p.title })}
            className="psm-frame"
            sandbox={PSM_SANDBOX}
            referrerPolicy="no-referrer"
            allow={PSM_ALLOW}
            allowFullScreen
            onLoad={onLoad}
          />
        )}
        {p.url && p.framed === false && (
          <div className="rdp-detached psm-notice" role="status">
            <ShieldAlert size={20} />
            <strong>{t('psm.framing_refused')}</strong>
            <span className="muted">{t('psm.framing_refused_detail')}</span>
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
                <button className="btn small" onClick={p.onReload}>
                  <RotateCw size={14} /> {t('psm.reload')}
                </button>
              </>
            )}
          </div>
        )}
        {lost && (
          <div className="rdp-detached psm-notice" role="status">
            <strong>{t('psm.request_used')}</strong>
            <button className="btn primary" onClick={p.onReload}>
              <RotateCw size={16} /> {t('psm.reload')}
            </button>
          </div>
        )}
        {!lost && (p.status === 'connecting' || p.status === 'error') && (
          <ConnectCard title={p.title} kind="psm" progress={progress} onRetry={p.status === 'error' ? p.onReload : undefined} retryLabel={t('common.reconnect')} />
        )}
      </div>
    </div>
  );
}
