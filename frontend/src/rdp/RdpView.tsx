import { forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState } from 'react';
import { FolderDown, RotateCw, Unplug } from 'lucide-react';
import { ConnectCard } from '../components/ConnectStepper';
import type { Progress } from '../components/connectStages';
import { isFileDrag, useFileDrop } from '../filedrop';
import { t } from '../i18n';
import { buttonFlags, PTR_FLAGS_DOWN, PTR_FLAGS_MOVE, WheelAccumulator } from './keymap';
import { EXCHANGE_SHARE } from './exchange';
import { KeyboardMode, KeyboardSender } from './keyboard';
import type { ResolutionMode } from './resolution';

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
 * CSS cursor for a server pointer image. On a HiDPI session Windows draws it
 * at its display scale: declared as a high density image so it keeps its
 * normal size (hotspot in CSS pixels), plain image as a fallback.
 */
function cursorStyle(png: string, x: number, y: number, dpr: number): string {
  const url = `url(data:image/png;base64,${png})`;
  const plain = `${url} ${x} ${y}, auto`;
  if (dpr <= 1) return plain;
  const hd = `-webkit-image-set(${url} ${dpr}x) ${Math.round(x / dpr)} ${Math.round(y / dpr)}, auto`;
  return CSS.supports('cursor', hd) ? hd : plain;
}

/**
 * Displays an embedded RDP session: frames arrive on a local WebSocket as
 * RGBA rectangles, keyboard / mouse / resize events are sent back as JSON.
 */
const RdpView = forwardRef<RdpViewHandle, Props>(function RdpView({ url, title, active, focused = true, progress, onState, onInfo, onReconnect, onStats, onFiles, keyboard = 'scancode', serverLayout = 0, resolution = 'auto', onGraphics, initialGraphics, onDisplay }, ref) {
  const container = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const ws = useRef<WebSocket | null>(null);
  const remote = useRef({ w: 0, h: 0 });
  const scale = useRef(1);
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
  const callbacks = useRef({ onState, onInfo, onStats, onGraphics, onDisplay, resolution });
  callbacks.current = { onState, onInfo, onStats, onGraphics, onDisplay, resolution };

  const send = useCallback((msg: object) => {
    if (ws.current?.readyState === WebSocket.OPEN) ws.current.send(JSON.stringify(msg));
  }, []);

  // Resolution: physical pixels (drawn 1:1 on device pixels) or logical
  // points, from the setting and what is known of the server, at any time:
  // the server simply follows the size requested (display control channel).
  const resolutionRef = useRef(resolution);
  resolutionRef.current = resolution;
  const graphics = useRef<'gfx' | 'legacy' | undefined>(initialGraphics);
  const wantHiDPI = () =>
    resolutionRef.current === 'hidpi' || (resolutionRef.current === 'auto' && graphics.current !== 'legacy');
  const pixelRatio = () => (wantHiDPI() ? window.devicePixelRatio || 1 : 1);

  // Asks the server for the resolution of the container (physical pixels in
  // HiDPI); force: even if the desktop already has that size.
  const requestSize = (force = false) => {
    const box = container.current;
    if (!box || !active) return;
    const dpr = pixelRatio();
    const w = Math.floor(box.clientWidth * dpr) & ~1;
    const h = Math.floor(box.clientHeight * dpr) & ~1;
    if (w < 200 || h < 200) return;
    if (force || w !== remote.current.w || h !== remote.current.h) send({ t: 'resize', w, h, sc: Math.round(dpr * 100) });
  };
  const requestSizeRef = useRef(requestSize);
  requestSizeRef.current = requestSize;

  // Fit the remote desktop in the container, one remote pixel per device pixel
  // at most (never upscale: keep it crisp), aligned on the device pixel grid.
  const layout = useCallback(() => {
    const c = canvas.current;
    const box = container.current;
    if (!c || !box || !remote.current.w) return;
    const dpr = pixelRatio();
    const s = Math.min(1 / dpr, box.clientWidth / remote.current.w, box.clientHeight / remote.current.h);
    scale.current = s;
    const w = remote.current.w * s;
    const h = remote.current.h * s;
    const snap = (v: number) => Math.round(v * dpr) / dpr;
    c.style.width = `${snap(w)}px`;
    c.style.height = `${snap(h)}px`;
    c.style.left = `${snap((box.clientWidth - w) / 2)}px`;
    c.style.top = `${snap((box.clientHeight - h) / 2)}px`;
  }, []);

  useImperativeHandle(ref, () => ({
    ctrlAltDel: () => send({ t: 'cad' }),
    // With the server layout, as typed keys (the gateway drops Unicode events).
    typeText: (text: string) => keys.current.typeText(text),
    focus: () => canvas.current?.focus(),
    refreshSize: () => {
      layout();
      requestSizeRef.current(true);
    },
  }));

  // Stream.
  useEffect(() => {
    const sock = new WebSocket(url);
    sock.binaryType = 'arraybuffer';
    ws.current = sock;
    setStreamLost(false);
    const ctx = canvas.current!.getContext('2d', { alpha: false })!;

    // Flow control: acknowledge drawn bytes (the server keeps at most 4 MB in flight).
    let drawn = 0;
    let acked = 0;
    const ack = () => {
      if (drawn !== acked && sock.readyState === WebSocket.OPEN) {
        acked = drawn;
        sock.send(JSON.stringify({ t: 'ack', b: drawn }));
      }
    };
    // The capabilities come again on each change: the Unicode notice once per stream.
    let unicodeNoticed = false;
    // Statistics: rectangles drawn, bytes, main-thread time spent drawing.
    let statFrames = 0, statRects = 0, statBytes = 0, statDrawMs = 0, statStart = performance.now();
    const statTimer = window.setInterval(() => {
      const secs = (performance.now() - statStart) / 1000;
      // Benchmark console report (not shown in the interface).
      callbacks.current.onStats?.(
        `${Math.round(statFrames / secs)} frames/s, ${Math.round(statRects / secs)} rect/s, ` +
          `${(statBytes / secs / 1e6).toFixed(1)} MB/s, drawing ${Math.round(statDrawMs / secs)} ms/s`,
      );
      statFrames = statRects = statBytes = statDrawMs = 0;
      statStart = performance.now();
    }, 3000);

    const applySize = (w: number, h: number) => {
      remote.current = { w, h };
      canvas.current!.width = w;
      canvas.current!.height = h;
      layout();
    };

    // A bundle holds every rectangle of one frame: drawn together on the next
    // display frame, so a frame is never shown half painted.
    const drawBundle = (buf: ArrayBuffer) => {
      const view = new DataView(buf);
      for (let i = 1; i + 9 <= buf.byteLength; ) {
        const kind = view.getUint8(i);
        const x = view.getUint16(i + 1, true);
        const y = view.getUint16(i + 3, true);
        const w = view.getUint16(i + 5, true);
        const h = view.getUint16(i + 7, true);
        i += 9;
        if (kind === 1) {
          ctx.putImageData(new ImageData(new Uint8ClampedArray(buf, i, w * h * 4), w, h), x, y);
          i += w * h * 4;
        } else {
          ctx.fillStyle = `rgb(${view.getUint8(i)},${view.getUint8(i + 1)},${view.getUint8(i + 2)})`;
          ctx.fillRect(x, y, w, h);
          i += 4;
        }
        statRects++;
      }
    };

    // Items are processed in arrival order at the next animation frame.
    type Item = { bundle: ArrayBuffer } | { size: [number, number] } | { pong: number };
    let queue: Item[] = [];
    let raf = 0;
    const present = () => {
      raf = 0;
      const t0 = performance.now();
      const items = queue;
      queue = [];
      for (const it of items) {
        if ('bundle' in it) {
          drawBundle(it.bundle);
          drawn += it.bundle.byteLength;
          statBytes += it.bundle.byteLength;
          statFrames++;
        } else if ('size' in it) {
          applySize(it.size[0], it.size[1]);
        } else {
          // Answered once everything before it is on screen: display latency.
          sock.send(JSON.stringify({ t: 'pong', ts: it.pong }));
        }
      }
      statDrawMs += performance.now() - t0;
      ack();
    };
    const enqueue = (it: Item) => {
      queue.push(it);
      if (!raf) raf = requestAnimationFrame(present);
    };

    sock.onmessage = (ev) => {
      if (typeof ev.data !== 'string') {
        enqueue({ bundle: ev.data as ArrayBuffer });
        return;
      }
      const m = JSON.parse(ev.data);
      switch (m.t) {
        case 'size':
          enqueue({ size: [m.w, m.h] });
          break;
        case 'ping':
          enqueue({ pong: m.ts });
          break;
        case 'state':
          setState(m.s);
          setMessage(m.msg || '');
          callbacks.current.onState?.(m.s, m.msg || '');
          break;
        case 'cursor':
          if (m.kind === 'hidden') canvas.current!.style.cursor = 'none';
          else if (m.kind === 'image' && m.png) canvas.current!.style.cursor = cursorStyle(m.png, m.x, m.y, pixelRatio());
          else canvas.current!.style.cursor = 'default';
          break;
        case 'caps':
          if (m.graphics && m.graphics !== graphics.current) {
            const before = wantHiDPI();
            graphics.current = m.graphics;
            callbacks.current.onGraphics?.(m.graphics);
            if (before !== wantHiDPI()) {
              layout();
              requestSizeRef.current();
              if (before) {
                callbacks.current.onInfo?.(
                  t('rdp.server_does_not_use'),
                );
              }
            }
          }
          if (typeof m.display === 'boolean') callbacks.current.onDisplay?.(m.display);
          if (!m.unicode && !unicodeNoticed) {
            unicodeNoticed = true;
            callbacks.current.onInfo?.(t('rdp.server_or_gateway_does'));
          }
          break;
        case 'info':
          callbacks.current.onInfo?.(m.msg);
          break;
      }
    };
    sock.onclose = () => {
      if (ws.current === sock) setStreamLost(true);
    };
    return () => {
      if (raf) cancelAnimationFrame(raf);
      window.clearInterval(statTimer);
      ws.current = null;
      sock.close();
    };
  }, [url, attempt, layout]);

  // Resolution setting changed (settings, or a detached window): follow it.
  const firstResolution = useRef(true);
  useEffect(() => {
    if (firstResolution.current) {
      firstResolution.current = false;
      return;
    }
    layout();
    requestSizeRef.current();
  }, [resolution, layout]);

  // Container size: re-fit, and ask the server for a matching resolution.
  useEffect(() => {
    const box = container.current!;
    let timer: number | undefined;
    const ro = new ResizeObserver(() => {
      layout();
      window.clearTimeout(timer);
      timer = window.setTimeout(() => requestSizeRef.current(), 600);
    });
    ro.observe(box);
    return () => {
      ro.disconnect();
      window.clearTimeout(timer);
    };
  }, [active, layout, send]);

  useEffect(() => {
    if (active && focused) setTimeout(() => canvas.current?.focus(), 30);
  }, [active, state, focused]);

  // Position on the remote desktop (kept inside it: a button may be released outside the view).
  const position = (e: { clientX: number; clientY: number }) => {
    const r = canvas.current!.getBoundingClientRect();
    const clamp = (v: number, max: number) => (max > 0 ? Math.max(0, Math.min(max - 1, v)) : v);
    return {
      x: clamp(Math.round((e.clientX - r.left) / scale.current), remote.current.w),
      y: clamp(Math.round((e.clientY - r.top) / scale.current), remote.current.h),
    };
  };

  // Buttons pressed on the view: released on the server even when the
  // pointer is released outside it (a drag leaving the view), or when the
  // window loses the focus.
  const held = useRef(new Set<number>());
  const onMouseButton = (e: React.MouseEvent, down: boolean) => {
    const flag = buttonFlags[e.button];
    if (flag === undefined) return;
    e.preventDefault();
    if (down) {
      canvas.current?.focus();
      held.current.add(e.button);
    } else held.current.delete(e.button);
    send({ t: 'm', f: flag | (down ? PTR_FLAGS_DOWN : 0), ...position(e) });
  };
  useEffect(() => {
    const up = (e: MouseEvent) => {
      // Released on the view: already sent by its own handler.
      if (!held.current.delete(e.button)) return;
      send({ t: 'm', f: buttonFlags[e.button], ...position(e) });
    };
    const blur = () => {
      const r = canvas.current?.getBoundingClientRect();
      const at = { clientX: r?.left ?? 0, clientY: r?.top ?? 0 };
      for (const b of held.current) send({ t: 'm', f: buttonFlags[b], ...position(at) });
      held.current.clear();
    };
    window.addEventListener('mouseup', up);
    window.addEventListener('blur', blur);
    return () => {
      window.removeEventListener('mouseup', up);
      window.removeEventListener('blur', blur);
    };
  }, [send]);

  // Trackpads send many small wheel events: added up into notches.
  const wheel = useRef(new WheelAccumulator());

  const onKey = (e: React.KeyboardEvent, down: boolean) => {
    if (!keys.current.handle(e.nativeEvent, down, keyboard)) return;
    e.preventDefault();
    e.stopPropagation();
  };

  // Losing focus while a key is held would leave it stuck on the server.
  const releaseAll = () => keys.current.releaseAll();
  useEffect(() => releaseAll, [keyboard]);
  useEffect(() => keys.current.setLayout(serverLayout), [serverLayout]);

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
        // Sent right away: the engine merges moves queued between two
        // iterations of the session loop.
        onMouseMove={(e) => send({ t: 'm', f: PTR_FLAGS_MOVE, ...position(e) })}
        onMouseDown={(e) => onMouseButton(e, true)}
        onMouseUp={(e) => onMouseButton(e, false)}
        onContextMenu={(e) => e.preventDefault()}
        onWheel={(e) => {
          const horizontal = Math.abs(e.deltaX) > Math.abs(e.deltaY);
          const at = position(e);
          for (const f of wheel.current.push(horizontal ? -e.deltaX : e.deltaY, e.deltaMode, horizontal, e.timeStamp)) send({ t: 'm', f, ...at });
        }}
        onKeyDown={(e) => onKey(e, true)}
        onKeyUp={(e) => onKey(e, false)}
        onBlur={releaseAll}
        // Shared clipboard: the engine announces the local text, possibly
        // copied elsewhere while the session was not focused.
        onFocus={() => send({ t: 'clip' })}
      />
      {state === 'connecting' && <ConnectingOverlay title={title} progress={progress} />}
      {state === 'closed' && progress?.error ? (
        // Ended before connecting: the step that failed, with Reconnect.
        <ConnectCard title={title} kind="rdp" progress={progress} error={message || undefined} onRetry={onReconnect} retryLabel={t('common.reconnect')} />
      ) : (state === 'closed' || streamLost) && (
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

/** Card shown over a remote desktop while it connects: the connection steps. */
export function ConnectingOverlay({ title, progress }: { title: string; progress?: Progress }) {
  return <ConnectCard title={title} kind="rdp" progress={progress} />;
}
