// Captures the website screenshots from the demo build of the interface
// (frontend/vite.demo.config.ts: the real React frontend with a fictional
// backend, no PAM platform involved). WebKit, the engine of the macOS
// application's WKWebView; 1440 × 900 window at device scale factor 2, dark and
// light themes; WebP files in website/assets/screens/ (<scene>-<theme>.webp, and an
// 800 px wide <scene>-<theme>-thumb.webp for the gallery).
//
//   website/screenshots/capture.sh                   # builds, serves, captures, stops
//   DEMO_URL=http://localhost:5199/ node capture.mjs [scene…] [--theme dark|light]
//
// Each scene loads ?demo=<setup>&theme=<theme> (initial state served by
// frontend/demo/backend.ts) then drives the interface with clicks.
import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium, webkit } from 'playwright';

const here = dirname(fileURLToPath(import.meta.url));
const BASE = process.env.DEMO_URL || 'http://localhost:5199/';
const OUT = process.env.SCREENS_DIR || join(here, '..', 'assets', 'screens');
const WIDTH = 1440;
const HEIGHT = 900;
const QUALITY = Number(process.env.WEBP_QUALITY || 80);

// ------------------------------------------------------------------ helpers

const conn = (name) => `.tree-row.conn[title^="${name}."]`;
const pause = (page, ms) => page.waitForTimeout(ms);

/** Opens a connection of the tree (double-click) and waits for its tab. */
async function open(page, name, ms = 900) {
  await page.dblclick(conn(name));
  await pause(page, ms);
}

async function select(page, name) {
  await page.click(conn(name));
  await pause(page, 250);
}

/** Back to the home lists: the home tab, clicked again to clear the selection. */
async function home(page) {
  await page.click('[data-tab="dashboard"]');
  await pause(page, 150);
  await page.click('[data-tab="dashboard"]');
  await pause(page, 300);
}

/** Clicks a visible menu item by its text. */
async function menuItem(page, text) {
  await page.locator('[role="menu"] [role="menuitem"], .context-menu button, .menu button').filter({ hasText: text }).first().click();
}

/** Expands a node of the database explorer (by its label). */
async function expandDb(page, label) {
  const row = page.locator('.db-row').filter({ hasText: new RegExp(`^${label}`) }).first();
  await row.locator('.db-chevron, .chevron, button').first().click().catch(() => row.dblclick());
  await pause(page, 300);
}

// ------------------------------------------------------------------ scenes

/** name → { setup: ?demo= value, run: clicks before the capture, alt: text of the website }. */
const scenes = {
  login: {
    setup: 'login',
    run: async (page) => {
      await page.fill('input[type="email"], input[autocomplete="username"], input >> nth=0', 'alex.morgan@acme.example.com');
      await page.locator('input').first().blur();
      await pause(page, 200);
    },
  },
  home: {
    setup: 'home',
    run: async (page) => {
      await open(page, 'jump-win01', 1400);
      await open(page, 'web01');
      await open(page, 'pg-orders');
      await home(page);
    },
  },
  'connection-menu': {
    setup: 'home',
    keepPointer: true,
    run: async (page) => {
      await open(page, 'web01');
      await select(page, 'jump-win01');
      await page.click('.detail-actions [aria-label="More actions"]');
      await pause(page, 300);
      await page.locator('[role="menuitem"]', { hasText: 'Add to view' }).first().hover();
      await pause(page, 500);
    },
  },
  rdp: {
    setup: 'home',
    run: async (page) => {
      await open(page, 'web01');
      await open(page, 'jump-win01', 1800);
    },
  },
  tiles: {
    setup: 'home',
    run: async (page) => {
      // A remote desktop on the left, a terminal on the right (tab menu → Split right).
      await open(page, 'jump-win01', 1800);
      await open(page, 'web01', 1200);
      await page.locator('[role="tab"][aria-selected="true"]').last().click({ button: 'right' });
      await pause(page, 250);
      await menuItem(page, 'Split right');
      await pause(page, 600);
      // The left tile shows the remote desktop, not the dashboard.
      await page.locator('[role="tab"]').filter({ hasText: 'jump-win01' }).first().click();
      await pause(page, 1600);
    },
  },
  psm: {
    setup: 'home',
    run: async (page) => {
      // A vaulted account through PSM: the HTML5 gateway (a static page of the demo) in its session window.
      await open(page, 'web01');
      await page.click(conn('fileserver01'), { button: 'right' });
      await pause(page, 200);
      await menuItem(page, 'Open through PSM');
      await page.waitForSelector('.psm-tab .session-icon.status-connected', { timeout: 5000 });
      await pause(page, 900);
    },
  },
  ssh: {
    setup: 'home',
    run: async (page) => {
      await open(page, 'jump-win01', 1200);
      await open(page, 'web01', 1200);
    },
  },
  sftp: {
    setup: 'home',
    run: async (page) => {
      await open(page, 'web01');
      await page.click(conn('web01'), { button: 'right' });
      await pause(page, 200);
      await menuItem(page, 'File transfer');
      await pause(page, 1200);
      // A selection in each pane.
      await page.locator('.file-row', { hasText: 'release-1.18.2.tar.gz' }).first().click().catch(() => {});
      await pause(page, 200);
    },
  },
  'db-console': {
    setup: 'home',
    run: async (page) => {
      await open(page, 'pg-orders', 1200);
      await dbConsole(page);
    },
  },
  'db-editor': {
    setup: 'home',
    run: async (page) => {
      await open(page, 'pg-orders', 1200);
      await dbTree(page);
      await page.locator('.db-row', { hasText: /^customers/ }).first().dblclick();
      await pause(page, 900);
      await page.locator('.rg-body .rg-row').nth(6).locator('.rg-gutter').click();
      await pause(page, 300);
    },
  },
  views: {
    setup: 'views',
    run: async (page) => {
      // Sessions opened from the view (rows: double-click), then the home lists.
      for (const name of ['web01', 'pg-orders']) {
        await page.locator('.sidebar [title], .sidebar li').filter({ hasText: new RegExp(`^${name}`) }).first().dblclick();
        await pause(page, 900);
      }
      await home(page);
    },
  },
  'access-requests': {
    setup: 'home',
    run: async (page) => {
      await page.click('.avatar-btn');
      await pause(page, 250);
      await menuItem(page, 'access requests');
      await pause(page, 900);
    },
  },
  'access-request-dialog': {
    setup: 'home',
    run: async (page) => {
      await select(page, 'dc02');
      await page.locator('.detail-actions button', { hasText: 'Request access' }).first().click();
      await pause(page, 600);
      await page.locator('.modal textarea').first().fill('Group policy review after the domain functional level upgrade (CHG-1190)').catch(() => {});
      await pause(page, 200);
    },
  },
  notifications: {
    setup: 'home',
    run: async (page) => {
      await open(page, 'web01');
      await page.click('.notices-btn');
      await pause(page, 500);
    },
  },
  stepper: {
    setup: 'stepper',
    run: async (page) => {
      await open(page, 'web01');
      await open(page, 'dc01', 1100);
    },
  },
  detached: {
    setup: 'detached',
    query: '&viewer=rdp-7',
    viewport: { width: 1280, height: 800 },
    ready: '.rdp-canvas',
    run: async (page) => {
      await pause(page, 1500);
    },
  },
  settings: {
    setup: 'home',
    run: async (page) => {
      await page.click('[aria-label="Settings"]');
      await pause(page, 400);
      await page.locator('.modal button, .modal [role="tab"]').filter({ hasText: /^RDP/ }).first().click();
      await pause(page, 400);
    },
  },
};

/** Explorer of pg-orders: orders → sales → tables. */
async function dbTree(page) {
  for (const label of ['orders', 'sales', 'Tables']) await expandDb(page, label);
}

async function dbConsole(page) {
  await dbTree(page);
  await page.locator('[aria-label^="New SQL console"]').first().click();
  await pause(page, 800);
  const editor = page.locator('.cm-content').first();
  await editor.click();
  const sql = readFileSync(join(here, 'console.sql'), 'utf8').trim();
  await page.keyboard.insertText(sql);
  await page.locator('.btn.small.primary[title^="Execute"]').first().click();
  await pause(page, 900);
}

// ------------------------------------------------------------------ capture

/** Encodes a PNG screenshot as WebP (width: resized, for the gallery thumbnails). */
async function toWebp(png, file, encoder, width = 0, quality = QUALITY) {
  if (!encoder.cwebp) {
    const b64 = await encoder.page.evaluate(
      async ({ b64, q, width }) => {
        const img = new Image();
        img.src = `data:image/png;base64,${b64}`;
        await img.decode();
        const c = document.createElement('canvas');
        c.width = width || img.naturalWidth;
        c.height = Math.round((c.width / img.naturalWidth) * img.naturalHeight);
        const ctx = c.getContext('2d');
        ctx.imageSmoothingQuality = 'high';
        ctx.drawImage(img, 0, 0, c.width, c.height);
        return c.toDataURL('image/webp', q / 100).split(',')[1];
      },
      { b64: png.toString('base64'), q: quality, width },
    );
    writeFileSync(file, Buffer.from(b64, 'base64'));
    return;
  }
  const tmp = mkdtempSync(join(tmpdir(), 'privsock-shot-'));
  try {
    const src = join(tmp, 'shot.png');
    writeFileSync(src, png);
    const resize = width ? ['-resize', String(width), '0'] : [];
    execFileSync('cwebp', ['-quiet', '-q', String(quality), '-m', '6', '-sharp_yuv', ...resize, src, '-o', file]);
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
}

const args = process.argv.slice(2);
const themeArg = args.includes('--theme') ? args[args.indexOf('--theme') + 1] : '';
const only = args.filter((a, i) => !a.startsWith('--') && args[i - 1] !== '--theme');
const themes = themeArg ? [themeArg] : ['dark', 'light'];
const names = only.length ? only : Object.keys(scenes);
const unknown = names.filter((n) => !scenes[n]);
if (unknown.length) {
  console.error(`unknown scene(s): ${unknown.join(', ')}; known: ${Object.keys(scenes).join(', ')}`);
  process.exit(2);
}

mkdirSync(OUT, { recursive: true });
const browser = await webkit.launch();
let hasCwebp = false;
try {
  execFileSync('cwebp', ['-version'], { stdio: 'ignore' });
  hasCwebp = true;
} catch {
  /* encoded by Chromium instead */
}
const encoderBrowser = hasCwebp ? null : await chromium.launch();
const encoder = { cwebp: hasCwebp, page: encoderBrowser ? await encoderBrowser.newPage() : null };

let failures = 0;
for (const name of names) {
  for (const theme of themes) {
    const context = await browser.newContext({ viewport: scenes[name].viewport || { width: WIDTH, height: HEIGHT }, deviceScaleFactor: 2, colorScheme: theme, locale: 'en-GB' });
    const page = await context.newPage();
    const errors = [];
    page.on('pageerror', (e) => errors.push(e.message));
    try {
      await page.goto(`${BASE}?demo=${scenes[name].setup}&theme=${theme}${scenes[name].query || ''}`);
      await page.waitForSelector(scenes[name].ready || '.app, .login-screen', { timeout: 15000 });
      await pause(page, 700);
      await scenes[name].run(page);
      if (!scenes[name].keepPointer) await page.mouse.move(2, (scenes[name].viewport || { height: HEIGHT }).height - 2);
      await page.evaluate(() => {
        document.documentElement.dataset.demoCapture = '';
        document.querySelectorAll('.toasts, .toast-stack').forEach((t) => t.remove());
        (document.activeElement instanceof HTMLElement) && document.activeElement.matches('.cm-content, input, textarea:not(.xterm-helper-textarea)') && document.activeElement.blur();
      });
      await pause(page, 250);
      const file = join(OUT, `${name}-${theme}.webp`);
      const png = await page.screenshot({ type: 'png' });
      await toWebp(png, file, encoder);
      await toWebp(png, join(OUT, `${name}-${theme}-thumb.webp`), encoder, 800, 82);
      console.log(`${name}-${theme}.webp  ${Math.round(statSync(file).size / 1024)} KB${errors.length ? `  (page errors: ${errors.join(' | ')})` : ''}`);
    } catch (e) {
      failures++;
      console.error(`${name}-${theme}: ${e.message}`);
      await page.screenshot({ path: join(tmpdir(), `privsock-failed-${name}-${theme}.png`) }).catch(() => {});
    }
    await context.close();
  }
}
await browser.close();
await encoderBrowser?.close();
if (failures) {
  console.error(`${failures} capture(s) failed (screens of the failures in ${tmpdir()})`);
  process.exit(1);
}
if (!existsSync(OUT)) process.exit(1);
