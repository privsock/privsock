// Development aid (PRIVSOCK_DB_DEV_AUTOPILOT): drives the database tab like a user
// — expand the tree, open table data, run a query in a console, open a role
// and a DDL — and reports each step on the application's standard output, so
// that the whole UI can be checked against a local server (tools/devpg).
import { api } from '../api';
import { t } from '../i18n';
import { groupLabel } from './explorer-model';

const log = (msg: string) => api.benchReport(`autopilot: ${msg}`);
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

async function waitFor<T>(find: () => T | null | undefined, what: string, timeout = 10000): Promise<T> {
  const end = Date.now() + timeout;
  for (;;) {
    const v = find();
    if (v) return v;
    if (Date.now() > end) throw new Error(`not found: ${what}`);
    await sleep(100);
  }
}

// Exact label, or its prefix followed by "(" (functions show their arguments).
const row = (label: string) =>
  [...document.querySelectorAll<HTMLElement>('.db-row')].find((r) => {
    const text = r.querySelector('.db-row-label')?.textContent || '';
    return text === label || text.startsWith(label + '(');
  });

function mouse(el: Element, type: string, extra: MouseEventInit = {}) {
  el.dispatchEvent(new MouseEvent(type, { bubbles: true, cancelable: true, view: window, button: 0, ...extra }));
}

async function expand(label: string) {
  const r = await waitFor(() => row(label), label);
  if (r.getAttribute('aria-expanded') === 'true') return;
  mouse(r.querySelector('.db-chevron')!, 'mousedown');
  await waitFor(() => row(label)?.getAttribute('aria-expanded') === 'true', `${label} expanded`);
}

async function open(label: string) {
  const r = await waitFor(() => row(label), label);
  mouse(r, 'mousedown');
  mouse(r, 'dblclick', { detail: 2 });
}

async function step(name: string, pause = 3500) {
  log(name);
  await sleep(pause);
}

export async function runAutopilot() {
  try {
    await sleep(2500);
    await expand('shop');
    await waitFor(() => row('public'), 'public');
    await expand('public');
    await expand(groupLabel('tables'));
    await step('tree expanded');

    await open('orders');
    await waitFor(() => document.querySelector('.rg-row'), 'grid');
    await step('data of orders');

    // "Open in console" of the data editor: a console with its SELECT.
    const consoleLabel = t('db.open_in_console');
    const consoleBtn = await waitFor(
      () => [...document.querySelectorAll<HTMLButtonElement>('.dbe button')].find((b) => b.textContent?.trim() === consoleLabel),
      consoleLabel,
    );
    consoleBtn.click();
    const content = await waitFor(() => document.querySelector<HTMLElement>('.db-page:not([style*="none"]) .cm-content'), 'SQL editor', 15000);
    const { EditorView } = await import('@codemirror/view');
    const view = EditorView.findFromDOM(content)!;
    const sql = "SELECT c.name, count(o.*) AS orders, sum(o.amount) AS total\nFROM customers c JOIN orders o ON o.customer_id = c.id\nGROUP BY c.name ORDER BY total DESC LIMIT 20;\nRAISE_ERROR_HERE;";
    view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: sql }, selection: { anchor: 10 } });
    view.focus();
    content.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', code: 'Enter', metaKey: true, ctrlKey: !navigator.platform.startsWith('Mac'), bubbles: true, cancelable: true }));
    await step('query executed', 4000);

    view.dispatch({ selection: { anchor: sql.length - 3 } });
    content.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', code: 'Enter', metaKey: true, ctrlKey: !navigator.platform.startsWith('Mac'), bubbles: true, cancelable: true }));
    await step('error shown', 4000);

    await expand(t('db.roles'));
    await open('analyst');
    await step('role analyst');

    await expand(groupLabel('functions'));
    await open('order_count');
    await step('DDL of order_count');
    log('done');
  } catch (e) {
    log(`failed: ${e instanceof Error ? e.message : String(e)}`);
  }
}
