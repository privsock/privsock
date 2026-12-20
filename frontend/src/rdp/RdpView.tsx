import { forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState } from 'react';
import { FolderDown, RotateCw, Unplug } from 'lucide-react';
import { SessionConnectOverlay } from '../components/ConnectStepper';
import type { Progress } from '../components/connectStages';
import { isFileDrag, useFileDrop } from '../filedrop';
import { t } from '../i18n';
import { EXCHANGE_SHARE } from './exchange';
import { KeyboardMode, KeyboardSender } from './keyboard';
import { cursorStyle, usePointer } from './pointer';
import type { ResolutionMode } from './resolution';
import { ControlMessage, openStream, RdpStream } from './stream';
import { useRdpLayout } from './useRdpLayout';

export type RdpState = 'connecting' | 'connected' | 'closed';

export interface RdpViewHandle {
  ctrlAltDel: () => void;
  typeText: (text: string) => void;
  focus: () => void;
  /** Asks the server again for the resolution of the view (manual refresh). */
  refreshSize: () => void;
}

interface Props {
  url: string;
  title: string;
  active: boolean;
  /** Its tile is the focused one (default true): only then does it take the keyboard focus. */
  focused?: boolean;
  /** Connection steps of the session (connect:stage events), shown while it connects. */
  progress?: Progress;
  onState?: (state: RdpState, message: string) => void;
  onInfo?: (message: string) => void;
  onReconnect?: () => void;
  /** Display statistics every 3 s (benchmark mode). */
  onStats?: (report: string) => void;
  /** Files dropped from the system on the session. */
  onFiles?: (paths: string[]) => void;
  /** How keys are sent (see keyboard.ts). */
  keyboard?: KeyboardMode;
  /** Keyboard layout of the remote session (Windows KLID, 0 = unknown). */
  serverLayout?: number;
  /** Resolution mode (settings): in "auto", logical points without graphics pipeline. */
  resolution?: ResolutionMode;
  /** Whether the server uses the graphics pipeline ("gfx") or legacy bitmap updates. */
  onGraphics?: (graphics: 'gfx' | 'legacy') => void;
  /** What is already known of the server (automatic resolution). */
  initialGraphics?: 'gfx' | 'legacy';
  /** Whether the display control channel (dynamic resolution) is open. */
  onDisplay?: (available: boolean) => void;
}

/**
 * Displays an embedded RDP session: frames arrive on a local WebSocket as
 * RGBA rectangles (stream.ts), keyboard / mouse / resize events are sent back
 * as JSON.
 */
const RdpView = forwardRef<RdpViewHandle, Props>(function RdpView({ url, title, active, focused = true, progress, onState, onInfo, onReconnect, onStats, onFiles, keyboard = 'scancode', serverLayout = 0, resolution = 'auto', onGraphics, initialGraphics, onDisplay }, ref) {
  const container = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const stream = useRef<RdpStream | null>(null);
  const keys = useRef(new KeyboardSender((msg) => send(msg)));
  const [state, setState] = useState<RdpState>('connecting');
  const [message, setMessage] = useState('');
  const [streamLost, setStreamLost] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [dragOver, setDragOver] = useState(false);
  useFileDrop(`rdp:${url}`, onFiles && ((paths) => {
    setDragOver(false);
    onFiles(paths);
  }));
  const callbacks = useRef({ onState, onInfo, onStats, onGraphics, onDisplay });
  callbacks.current = { onState, onInfo, onStats, onGraphics, onDisplay };

  const send = useCallback((msg: object) => stream.current?.send(msg), []);
  const fit = useRdpLayout({ canvas, container, active, resolution, initialGraphics, send });
  const { layout, applySize } = fit;
  const pointer = usePointer({ canvas, remote: fit.remote, scale: fit.scale, send });

  useImperativeHandle(ref, () => ({
    ctrlAltDel: () => send({ t: 'cad' }),
    // With the server layout, as typed keys (the gateway drops Unicode events).
    typeText: (text: string) => keys.current.typeText(text),
    focus: () => canvas.current?.focus(),
    refreshSize: () => {
      layout();
      fit.requestSize(true);
    },
  }));

  // Control messages of the stream.
  const unicodeNoticed = useRef(false);
  const onControl = (m: ControlMessage) => {
    const c = callbacks.current;
    switch (m.t) {
      case 'state':
        setState(m.s);
        setMessage(m.msg || '');
        c.onState?.(m.s, m.msg || '');
        break;
      case 'cursor':
        if (m.kind === 'hidden') canvas.current!.style.cursor = 'none';
        else if (m.kind === 'image' && m.png) canvas.current!.style.cursor = cursorStyle(m.png, m.x, m.y, fit.pixelRatio());
        else canvas.current!.style.cursor = 'default';
        break;
      case 'caps':
        if (m.graphics && m.graphics !== fit.graphics.current) {
          const leftHiDPI = fit.setGraphics(m.graphics);
          c.onGraphics?.(m.graphics);
          if (leftHiDPI) c.onInfo?.(t('rdp.server_does_not_use'));
        }
        if (typeof m.display === 'boolean') c.onDisplay?.(m.display);
        // The capabilities come again on each change: the Unicode notice once per stream.
        if (!m.unicode && !unicodeNoticed.current) {
          unicodeNoticed.current = true;
          c.onInfo?.(t('rdp.server_or_gateway_does'));
        }
        break;
      case 'info':
        c.onInfo?.(m.msg);
        break;
    }
  };
  const onControlRef = useRef(onControl);
  onControlRef.current = onControl;

  // Stream.
  useEffect(() => {
    setStreamLost(false);
    unicodeNoticed.current = false;
    const s = openStream(url, canvas.current!.getContext('2d', { alpha: false })!, {
      onSize: applySize,
      onControl: (m) => onControlRef.current(m),
      // Benchmark console report (not shown in the interface).
      onStats: (report) => callbacks.current.onStats?.(report),
      onLost: () => setStreamLost(true),
    });
    stream.current = s;
    return () => {
      stream.current = null;
      s.close();
    };
  }, [url, attempt, applySize]);

  useEffect(() => {
    if (active && focused) setTimeout(() => canvas.current?.focus(), 30);
  }, [active, state, focused]);

  const onKey = (e: React.KeyboardEvent, down: boolean) => {
    if (!keys.current.handle(e.nativeEvent, down, keyboard)) return;
    e.preventDefault();
    e.stopPropagation();
  };

  // Losing focus while a key is held would leave it stuck on the server.
  const releaseAll = () => keys.current.releaseAll();
  useEffect(() => releaseAll, [keyboard]);
  useEffect(() => keys.current.setLayout(serverLayout), [serverLayout]);

  // Ended before connecting: the step that failed, with Reconnect.
  const failedEarly = state === 'closed' && !!progress?.error;
  return (
    <div
      className="rdp-view"
      ref={container}
      data-drop={onFiles ? `rdp:${url}` : undefined}
      data-file-drop-target={onFiles ? '' : undefined}
      onDragOver={(e) => onFiles && isFileDrag(e) && setDragOver(true)}
      onDragLeave={(e) => !e.currentTarget.contains(e.relatedTarget as Node) && setDragOver(false)}
      onDrop={() => setDragOver(false)}
    >
      {dragOver && (
        <div className="drop-overlay">
          <FolderDown size={20} />
          <strong>{t('rdp.drop_to_copy_into')}</strong>
          <span>
            {(() => {
              const [before, after = ''] = t('rdp.files_will_available_in').split('{dir}');
              return (
                <>
                  {before}
                  <code>{EXCHANGE_SHARE}</code>
                  {after}
                </>
              );
            })()}
          </span>
        </div>
      )}
      <canvas
        ref={canvas}
        className="rdp-canvas"
        tabIndex={0}
        {...pointer}
        onContextMenu={(e) => e.preventDefault()}
        onKeyDown={(e) => onKey(e, true)}
        onKeyUp={(e) => onKey(e, false)}
        onBlur={releaseAll}
        // Shared clipboard: the engine announces the local text, possibly
        // copied elsewhere while the session was not focused.
        onFocus={() => send({ t: 'clip' })}
      />
      <SessionConnectOverlay
        phase={state === 'connecting' ? 'connecting' : failedEarly ? 'failed' : null}
        title={title}
        kind="rdp"
        progress={progress}
        error={message || undefined}
        onRetry={onReconnect}
        retryLabel={t('common.reconnect')}
      />
      {!failedEarly && (state === 'closed' || streamLost) && (
        <div className="terminal-banner rdp-banner error">
          <Unplug size={16} />
          <span>{state === 'closed' ? message || t('rdp.session_ended') : t('rdp.display_stream_interrupted')}</span>
          {state === 'closed' && onReconnect ? (
            <button className="btn small" onClick={onReconnect}>
              <RotateCw size={14} /> {t('common.reconnect')}
            </button>
          ) : (
            state !== 'closed' && (
              <button className="btn small" onClick={() => setAttempt((a) => a + 1)}>
                <RotateCw size={14} /> {t('rdp.restore_display')}
              </button>
            )
          )}
        </div>
      )}
    </div>
  );
});

export default RdpView;
