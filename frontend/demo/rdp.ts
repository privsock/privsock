// Embedded RDP in the demo: the session's WebSocket stream is replaced by a
// fake one (ws://demo.rdp/...) that speaks the viewer protocol of
// frontend/src/rdp/RdpView.tsx (JSON messages + one binary bundle of RGBA
// rectangles) and sends a generic, drawn remote desktop: a wallpaper, two
// windows and a taskbar. Deliberately no real operating system logo.
import { now } from './scene';

type Ctx = CanvasRenderingContext2D;

function roundRect(ctx: Ctx, x: number, y: number, w: number, h: number, r: number) {
  ctx.beginPath();
  ctx.moveTo(x + r, y);
  ctx.arcTo(x + w, y, x + w, y + h, r);
  ctx.arcTo(x + w, y + h, x, y + h, r);
  ctx.arcTo(x, y + h, x, y, r);
  ctx.arcTo(x, y, x + w, y, r);
  ctx.closePath();
}

function windowFrame(ctx: Ctx, s: number, x: number, y: number, w: number, h: number, title: string, dark: boolean) {
  ctx.save();
  ctx.shadowColor = 'rgba(0,0,0,0.35)';
  ctx.shadowBlur = 40 * s;
  ctx.shadowOffsetY = 12 * s;
  roundRect(ctx, x, y, w, h, 8 * s);
  ctx.fillStyle = dark ? '#1c1f26' : '#f7f8fa';
  ctx.fill();
  ctx.restore();
  ctx.save();
  roundRect(ctx, x, y, w, h, 8 * s);
  ctx.clip();
  ctx.fillStyle = dark ? '#252932' : '#eceff3';
  ctx.fillRect(x, y, w, 34 * s);
  ctx.fillStyle = dark ? '#e6e8ec' : '#262a31';
  ctx.font = `${12.5 * s}px -apple-system, "Segoe UI", system-ui, sans-serif`;
  ctx.textBaseline = 'middle';
  ctx.fillText(title, x + 14 * s, y + 17 * s);
  // Window buttons: minimise, maximise, close (generic glyphs).
  ctx.strokeStyle = dark ? '#aeb4bf' : '#5b616b';
  ctx.lineWidth = 1.2 * s;
  const bx = x + w - 108 * s;
  const cy = y + 17 * s;
  ctx.beginPath();
  ctx.moveTo(bx + 14 * s, cy);
  ctx.lineTo(bx + 24 * s, cy);
  ctx.stroke();
  ctx.strokeRect(bx + 50 * s, cy - 5 * s, 10 * s, 10 * s);
  ctx.beginPath();
  ctx.moveTo(bx + 86 * s, cy - 5 * s);
  ctx.lineTo(bx + 96 * s, cy + 5 * s);
  ctx.moveTo(bx + 96 * s, cy - 5 * s);
  ctx.lineTo(bx + 86 * s, cy + 5 * s);
  ctx.stroke();
  ctx.restore();
}

/** Draws the fictional remote desktop at w × h physical pixels (s = scale factor). */
export function drawDesktop(ctx: Ctx, w: number, h: number, s: number) {
  // Wallpaper: calm diagonal gradient with soft light blobs.
  const g = ctx.createLinearGradient(0, 0, w, h);
  g.addColorStop(0, '#1d2b53');
  g.addColorStop(0.55, '#2a4c7d');
  g.addColorStop(1, '#5b7fa8');
  ctx.fillStyle = g;
  ctx.fillRect(0, 0, w, h);
  const blob = (x: number, y: number, r: number, c: string) => {
    const rg = ctx.createRadialGradient(x, y, 0, x, y, r);
    rg.addColorStop(0, c);
    rg.addColorStop(1, 'rgba(0,0,0,0)');
    ctx.fillStyle = rg;
    ctx.fillRect(0, 0, w, h);
  };
  blob(w * 0.82, h * 0.18, w * 0.45, 'rgba(140,180,255,0.35)');
  blob(w * 0.15, h * 0.95, w * 0.5, 'rgba(110,90,200,0.30)');
  // Gentle waves.
  ctx.save();
  for (let i = 0; i < 4; i++) {
    ctx.beginPath();
    const y0 = h * (0.58 + i * 0.07);
    ctx.moveTo(0, y0);
    for (let x = 0; x <= w; x += 8 * s) ctx.lineTo(x, y0 + Math.sin(x / (w / 2.2) + i * 0.9) * h * 0.05);
    ctx.lineTo(w, h);
    ctx.lineTo(0, h);
    ctx.closePath();
    ctx.fillStyle = `rgba(255,255,255,${0.035 + i * 0.012})`;
    ctx.fill();
  }
  ctx.restore();

  const font = (px: number, weight = 400) => `${weight} ${px * s}px -apple-system, "Segoe UI", system-ui, sans-serif`;
  const mono = (px: number) => `${px * s}px "SF Mono", Menlo, Consolas, monospace`;

  // Desktop icons (generic shapes).
  const icons: [string, string][] = [['Computer', '#8fb3ff'], ['Admin tools', '#7fd6c2'], ['Logs', '#f2c46b'], ['Transferts', '#c3a3f7']];
  icons.forEach(([label, color], i) => {
    const x = 28 * s;
    const y = (28 + i * 92) * s;
    roundRect(ctx, x + 10 * s, y, 44 * s, 44 * s, 10 * s);
    ctx.fillStyle = color;
    ctx.fill();
    ctx.fillStyle = 'rgba(255,255,255,0.55)';
    roundRect(ctx, x + 20 * s, y + 12 * s, 24 * s, 18 * s, 3 * s);
    ctx.fill();
    ctx.fillStyle = '#fff';
    ctx.font = font(12);
    ctx.textAlign = 'center';
    ctx.textBaseline = 'top';
    ctx.shadowColor = 'rgba(0,0,0,0.5)';
    ctx.shadowBlur = 4 * s;
    ctx.fillText(label, x + 32 * s, y + 52 * s);
    ctx.shadowBlur = 0;
    ctx.textAlign = 'left';
  });

  const tb = 48 * s; // taskbar height
  // Window 1: services console.
  const w1x = Math.round(w * 0.14);
  const w1y = Math.round(h * 0.07);
  const w1w = Math.round(w * 0.56);
  const w1h = Math.round(h * 0.6);
  windowFrame(ctx, s, w1x, w1y, w1w, w1h, 'Services', false);
  ctx.save();
  roundRect(ctx, w1x, w1y, w1w, w1h, 8 * s);
  ctx.clip();
  // Sidebar of the console.
  ctx.fillStyle = '#eef1f5';
  ctx.fillRect(w1x, w1y + 34 * s, 180 * s, w1h);
  ctx.font = font(12.5);
  ctx.textBaseline = 'middle';
  ['Overview', 'Services', 'Scheduled tasks', 'Event viewer', 'Storage', 'Certificates'].forEach((item, i) => {
    const y = w1y + (62 + i * 30) * s;
    if (i === 1) {
      ctx.fillStyle = '#dbe6fb';
      roundRect(ctx, w1x + 8 * s, y - 13 * s, 164 * s, 26 * s, 5 * s);
      ctx.fill();
    }
    ctx.fillStyle = i === 1 ? '#1d4fb8' : '#3a4049';
    ctx.fillText(item, w1x + 22 * s, y);
  });
  // Table of services.
  const tx = w1x + 196 * s;
  // Only the columns that fit the window (a narrow tile hides the last ones),
  // each cell clipped to its column: no overlapping text.
  const tw = w1w - 212 * s;
  const minW = [150, 95, 115, 125].map((x) => x * s);
  let n = 1;
  while (n < minW.length && minW.slice(0, n + 1).reduce((a, b) => a + b, 0) <= tw) n++;
  const colsTotal = minW.slice(0, n).reduce((a, b) => a + b, 0);
  const widths = minW.slice(0, n).map((x) => (x * tw) / colsTotal);
  const cols = widths.map((_, i) => tx + widths.slice(0, i).reduce((a, b) => a + b, 0));
  const cell = (text: string, j: number, x: number, y: number) => {
    ctx.save();
    ctx.beginPath();
    ctx.rect(cols[j], y - 14 * s, widths[j] - 10 * s, 28 * s);
    ctx.clip();
    ctx.fillText(text, x, y);
    ctx.restore();
  };
  ctx.font = font(12, 600);
  ctx.fillStyle = '#5b616b';
  ['Name', 'Status', 'Startup type', 'Log on as'].slice(0, n).forEach((hd, i) => cell(hd, i, cols[i], w1y + 58 * s));
  ctx.fillStyle = '#e1e4e9';
  ctx.fillRect(tx, w1y + 72 * s, w1w - 212 * s, 1 * s);
  const rows: [string, string, string, string][] = [
    ['Billing API', 'Running', 'Automatic', 'svc-billing'],
    ['Billing scheduler', 'Running', 'Automatic', 'svc-billing'],
    ['Background jobs', 'Running', 'Delayed start', 'Local System'],
    ['Certificate renewal', 'Stopped', 'Manual', 'Local System'],
    ['Event log', 'Running', 'Automatic', 'Local Service'],
    ['Index service', 'Stopped', 'Disabled', 'Local System'],
    ['Metrics agent', 'Running', 'Automatic', 'svc-metrics'],
    ['Print queue', 'Stopped', 'Manual', 'Local System'],
    ['Remote management', 'Running', 'Automatic', 'Network Service'],
    ['Time synchronisation', 'Running', 'Automatic', 'Local Service'],
    ['Update orchestrator', 'Running', 'Delayed start', 'Local System'],
    ['Web server', 'Running', 'Automatic', 'Local System'],
  ];
  rows.forEach((r, i) => {
    const y = w1y + (92 + i * 28) * s;
    if (y > w1y + w1h - 20 * s) return;
    if (i === 0) {
      ctx.fillStyle = '#e7effd';
      ctx.fillRect(tx - 6 * s, y - 13 * s, w1w - 200 * s, 26 * s);
    }
    ctx.font = font(12.5);
    r.slice(0, n).forEach((v, j) => {
      if (j === 1) {
        ctx.fillStyle = v === 'Running' ? '#1f9d63' : '#9aa0a8';
        ctx.beginPath();
        ctx.arc(cols[1] + 4 * s, y, 3.5 * s, 0, Math.PI * 2);
        ctx.fill();
        ctx.fillStyle = '#2b3038';
        cell(v, 1, cols[1] + 14 * s, y);
      } else {
        ctx.fillStyle = '#2b3038';
        cell(v, j, cols[j], y);
      }
    });
  });
  ctx.restore();

  // Window 2: command shell.
  const w2w = Math.round(w * 0.42);
  const w2h = Math.round(h * 0.4);
  const w2x = Math.round(w * 0.52);
  const w2y = Math.round(h - tb - w2h - 36 * s);
  windowFrame(ctx, s, w2x, w2y, w2w, w2h, 'Administrator: Command shell', true);
  ctx.save();
  roundRect(ctx, w2x, w2y, w2w, w2h, 8 * s);
  ctx.clip();
  ctx.font = mono(12.5);
  ctx.textBaseline = 'top';
  const shell: [string, string][] = [
    ['#9fb4d8', 'PS C:\\Users\\adm-ops> Get-Service Billing*'],
    ['#d7dbe2', ''],
    ['#d7dbe2', 'Status   Name               DisplayName'],
    ['#d7dbe2', '------   ----               -----------'],
    ['#7fd6a4', 'Running  BillingApi         Billing API'],
    ['#7fd6a4', 'Running  BillingScheduler   Billing scheduler'],
    ['#d7dbe2', ''],
    ['#9fb4d8', 'PS C:\\Users\\adm-ops> Test-NetConnection pg-orders -Port 5432'],
    ['#d7dbe2', 'ComputerName     : pg-orders.data.acme.example.com'],
    ['#d7dbe2', 'RemotePort       : 5432'],
    ['#7fd6a4', 'TcpTestSucceeded : True'],
    ['#d7dbe2', ''],
    ['#9fb4d8', 'PS C:\\Users\\adm-ops> _'],
  ];
  shell.forEach(([c, line], i) => {
    const y = w2y + (48 + i * 19) * s;
    if (y > w2y + w2h - 20 * s) return;
    ctx.fillStyle = c;
    ctx.fillText(line, w2x + 16 * s, y);
  });
  ctx.restore();

  // Taskbar.
  ctx.fillStyle = 'rgba(22,26,36,0.82)';
  ctx.fillRect(0, h - tb, w, tb);
  ctx.fillStyle = 'rgba(255,255,255,0.08)';
  ctx.fillRect(0, h - tb, w, 1 * s);
  const apps = ['#e9edf3', '#8fb3ff', '#f2c46b', '#7fd6c2', '#c3a3f7', '#f59ab8'];
  const total = apps.length * 40 * s;
  apps.forEach((c, i) => {
    const x = w / 2 - total / 2 + i * 40 * s;
    const y = h - tb + 8 * s;
    if (i === 1 || i === 3) {
      ctx.fillStyle = 'rgba(255,255,255,0.10)';
      roundRect(ctx, x, y, 32 * s, 32 * s, 6 * s);
      ctx.fill();
      ctx.fillStyle = '#9fc0ff';
      roundRect(ctx, x + 11 * s, y + 29 * s, 10 * s, 2.5 * s, 1.25 * s);
      ctx.fill();
    }
    ctx.fillStyle = c;
    if (i === 0) {
      // Launcher: a simple ring, no vendor logo.
      ctx.lineWidth = 3 * s;
      ctx.strokeStyle = c;
      ctx.beginPath();
      ctx.arc(x + 16 * s, y + 16 * s, 8 * s, 0, Math.PI * 2);
      ctx.stroke();
    } else {
      roundRect(ctx, x + 7 * s, y + 7 * s, 18 * s, 18 * s, 4 * s);
      ctx.fill();
    }
  });
  const d = new Date(now);
  const pad = (n: number) => String(n).padStart(2, '0');
  ctx.fillStyle = '#e9edf3';
  ctx.font = font(12);
  ctx.textAlign = 'right';
  ctx.textBaseline = 'middle';
  ctx.fillText('09:42', w - 18 * s, h - tb / 2 - 8 * s);
  ctx.fillText(`${pad(d.getDate())}/${pad(d.getMonth() + 1)}/${d.getFullYear()}`, w - 18 * s, h - tb / 2 + 9 * s);
  ctx.textAlign = 'left';
}

/** One bundle of the viewer protocol: a header byte, then one RGBA rectangle with the whole desktop. */
function bundle(w: number, h: number, s: number): ArrayBuffer {
  const c = document.createElement('canvas');
  c.width = w;
  c.height = h;
  const ctx = c.getContext('2d')!;
  drawDesktop(ctx, w, h, s);
  const px = ctx.getImageData(0, 0, w, h).data;
  const buf = new ArrayBuffer(1 + 9 + px.length);
  const v = new DataView(buf);
  v.setUint8(0, 0);
  v.setUint8(1, 1);
  v.setUint16(2, 0, true);
  v.setUint16(4, 0, true);
  v.setUint16(6, w, true);
  v.setUint16(8, h, true);
  new Uint8Array(buf, 10).set(px);
  return buf;
}

class FakeRdpSocket {
  static CONNECTING = 0;
  static OPEN = 1;
  static CLOSING = 2;
  static CLOSED = 3;
  readyState = 0;
  binaryType = 'arraybuffer';
  onopen: ((ev: unknown) => void) | null = null;
  onmessage: ((ev: { data: unknown }) => void) | null = null;
  onclose: ((ev: unknown) => void) | null = null;
  onerror: ((ev: unknown) => void) | null = null;
  private size = { w: 0, h: 0 };

  constructor(url: string) {
    const u = new URL(url.replace(/^ws:/, 'http:'));
    this.size = { w: Number(u.searchParams.get('w')) || 2560, h: Number(u.searchParams.get('h')) || 1600 };
    setTimeout(() => {
      this.readyState = 1;
      this.onopen?.({});
      this.json({ t: 'caps', display: true, unicode: true });
      this.frame(this.size.w, this.size.h);
      setTimeout(() => this.json({ t: 'state', s: 'connected' }), 120);
    }, 300);
  }

  private json(m: object) {
    this.onmessage?.({ data: JSON.stringify(m) });
  }

  private frame(w: number, h: number) {
    this.size = { w, h };
    this.json({ t: 'size', w, h });
    this.onmessage?.({ data: bundle(w, h, window.devicePixelRatio || 1) });
  }

  send(raw: string) {
    try {
      const m = JSON.parse(raw);
      if (m.t === 'resize' && (m.w !== this.size.w || m.h !== this.size.h)) this.frame(m.w, m.h);
    } catch {
      /* binary or unknown: ignored */
    }
  }

  close() {
    this.readyState = 3;
  }

  addEventListener() {}
  removeEventListener() {}
}

/** Routes ws://demo.rdp/ URLs to the fake stream, anything else to the real WebSocket. */
export function installFakeRdp() {
  const Real = window.WebSocket;
  const Demo = function (this: unknown, url: string, protocols?: string | string[]) {
    if (String(url).startsWith('ws://demo.rdp/')) return new FakeRdpSocket(String(url));
    return new Real(url, protocols);
  } as unknown as typeof WebSocket;
  Object.assign(Demo, { CONNECTING: 0, OPEN: 1, CLOSING: 2, CLOSED: 3 });
  window.WebSocket = Demo;
}
