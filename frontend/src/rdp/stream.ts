// Viewer stream of an embedded RDP session: a local WebSocket bringing the
// frames (binary bundles of RGBA rectangles) and control messages (JSON),
// and taking keyboard / mouse / resize events back as JSON.

import type { RdpState } from './RdpView';

/** Control messages of the stream, handled by the view. */
export type ControlMessage =
  | { t: 'state'; s: RdpState; msg?: string }
  | { t: 'cursor'; kind: 'hidden' | 'image' | 'default'; png?: string; x: number; y: number }
  | { t: 'caps'; graphics?: 'gfx' | 'legacy'; display?: boolean; unicode?: boolean }
  | { t: 'info'; msg: string };

interface StreamCallbacks {
  /** New size of the remote desktop, applied in the drawing frame (before the bundles after it). */
  onSize: (w: number, h: number) => void;
  onControl: (m: ControlMessage) => void;
  /** Display statistics every 3 s (benchmark console report). */
  onStats: (report: string) => void;
  /** The stream closed by itself (not by close()). */
  onLost: () => void;
}

export interface RdpStream {
  /** Sends an event (dropped while the socket is not open). */
  send: (msg: object) => void;
  close: () => void;
}

/**
 * Draws a bundle: every rectangle of one frame (kind 1: RGBA pixels,
 * otherwise a fill colour), after a one-byte header. Returns the number of
 * rectangles drawn.
 */
function drawBundle(ctx: CanvasRenderingContext2D, buf: ArrayBuffer): number {
  const view = new DataView(buf);
  let rects = 0;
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
    rects++;
  }
  return rects;
}

/**
 * Opens the stream and draws its frames on ctx. A bundle holds every
 * rectangle of one frame: bundles, size changes and ping answers are
 * processed in arrival order at the next animation frame, so a frame is never
 * shown half painted. Drawn bytes are acknowledged (flow control: the server
 * keeps at most 4 MB in flight).
 */
export function openStream(url: string, ctx: CanvasRenderingContext2D, cb: StreamCallbacks): RdpStream {
  const sock = new WebSocket(url);
  sock.binaryType = 'arraybuffer';
  let closed = false;

  let drawn = 0;
  let acked = 0;
  const ack = () => {
    if (drawn !== acked && sock.readyState === WebSocket.OPEN) {
      acked = drawn;
      sock.send(JSON.stringify({ t: 'ack', b: drawn }));
    }
  };

  // Statistics: rectangles drawn, bytes, main-thread time spent drawing.
  let statFrames = 0, statRects = 0, statBytes = 0, statDrawMs = 0, statStart = performance.now();
  const statTimer = window.setInterval(() => {
    const secs = (performance.now() - statStart) / 1000;
    cb.onStats(
      `${Math.round(statFrames / secs)} frames/s, ${Math.round(statRects / secs)} rect/s, ` +
        `${(statBytes / secs / 1e6).toFixed(1)} MB/s, drawing ${Math.round(statDrawMs / secs)} ms/s`,
    );
    statFrames = statRects = statBytes = statDrawMs = 0;
    statStart = performance.now();
  }, 3000);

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
        statRects += drawBundle(ctx, it.bundle);
        drawn += it.bundle.byteLength;
        statBytes += it.bundle.byteLength;
        statFrames++;
      } else if ('size' in it) {
        cb.onSize(it.size[0], it.size[1]);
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
    if (m.t === 'size') enqueue({ size: [m.w, m.h] });
    else if (m.t === 'ping') enqueue({ pong: m.ts });
    else cb.onControl(m);
  };
  sock.onclose = () => {
    if (!closed) cb.onLost();
  };

  return {
    send: (msg) => {
      if (!closed && sock.readyState === WebSocket.OPEN) sock.send(JSON.stringify(msg));
    },
    close: () => {
      closed = true;
      if (raf) cancelAnimationFrame(raf);
      window.clearInterval(statTimer);
      sock.close();
    },
  };
}
