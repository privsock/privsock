// Database tab with its real explorer and data editor over a fake engine:
// the connection steps (connect:stage events), a failure and Retry, the
// Oracle service name, then browsing to a table, editing it and detaching.
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { connectStages, listenConnectStages } from '../components/connectStages';
import { t } from '../i18n';
import { asFake, deferred } from '../test/fakeApi';
import type { DbApi, Fake } from '../test/fakeDbApi';
import { eachLanguage, renderUI, resetNotices, tr } from '../test/render';
import { plain } from '../testText';
import DbTab from './DbTab';
import type { Database, Relation, Schema, ServerInfo, TableData } from './dbapi';

vi.mock('../api', async (orig) => {
  const actual = await orig<typeof import('../api')>();
  const { createFakeApi } = await import('../test/fakeApi');
  return { ...actual, api: createFakeApi(actual.api) };
});
const fake = vi.hoisted(() => ({ db: undefined as unknown as Fake<DbApi> }));
vi.mock('./dbapi', async (orig) => {
  const { makeFake } = await import('../test/fakeDbApi');
  fake.db = makeFake<DbApi>('dbapi');
  return { ...(await orig<typeof import('./dbapi')>()), dbapi: fake.db.api };
});
const fapi = asFake(api);

beforeAll(() => {
  if (!globalThis.CSS?.escape) vi.stubGlobal('CSS', { ...globalThis.CSS, escape: (s: string) => s.replace(/["\\]/g, '\\$&') });
  Element.prototype.scrollIntoView ??= function () {};
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
});

const server = (dialect: ServerInfo['dialect'] = 'postgres'): ServerInfo => ({ dialect, version: '17.2', currentUser: 'alice', defaultDatabase: 'shop', superuser: false });
const database = (name: string): Database => ({ name, owner: 'o', encoding: 'UTF8', collation: 'C', sizeBytes: -1, comment: '', allowConn: true });
const schema = (name: string): Schema => ({ name, owner: 'o', comment: '', system: false });
const rel = (name: string): Relation => ({ name, kind: 'table', owner: 'o', comment: '', rowEstimate: -1, sizeBytes: -1 });
const page = (): TableData => ({
  result: {
    command: 'SELECT 2',
    columns: [
      { name: 'id', type: 'int4', numeric: true },
      { name: 'name', type: 'text', numeric: false },
    ],
    rows: [
      ['1', 'alpha'],
      ['2', 'beta'],
    ],
    rowsAffected: 0,
    truncated: false,
    durationMs: 1,
  },
  keyColumns: ['id'],
  hiddenCtid: false,
  editable: true,
  total: 2,
  sql: 'SELECT * FROM public.orders',
});

let offStages: () => void;
let dbm: Record<string, ReturnType<typeof vi.fn>>;
beforeEach(() => {
  resetNotices();
  offStages = listenConnectStages();
  dbm = {
    target: vi.fn().mockResolvedValue({ protocol: 'postgres', service: '' }),
    open: vi.fn().mockResolvedValue(server()),
    close: vi.fn().mockResolvedValue(undefined),
    closeConsole: vi.fn().mockResolvedValue(undefined),
    setService: vi.fn().mockResolvedValue(undefined),
    databases: vi.fn().mockResolvedValue([database('shop')]),
    roles: vi.fn().mockResolvedValue([]),
    schemas: vi.fn().mockResolvedValue([schema('public')]),
    objects: vi.fn().mockResolvedValue({ relations: [rel('orders')], routines: [], types: [] }),
    tableData: vi.fn().mockResolvedValue(page()),
    applyChanges: vi.fn().mockResolvedValue('UPDATE public.orders SET name = $1 WHERE id = $2;'),
  };
  fake.db.reset(dbm as never);
  fapi.dbTabStateSet.mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  offStages();
  connectStages.reset({ tabId: 'db-1' });
});

interface Opts {
  onDetach?: () => Promise<boolean>;
  onDirty?: (d: boolean) => void;
}
function renderTab({ onDetach, onDirty }: Opts = {}) {
  const onStatus = vi.fn();
  const r = renderUI(<DbTab tabId="db-1" connectionId="pam:acme:p1" title="shop-db" active onStatus={onStatus} onOpenPsql={() => {}} onDetach={onDetach} onDirty={onDirty} />);
  return { ...r, onStatus };
}

const stage = (s: string, error?: string) => act(async () => fapi.$bus.emit('connect:stage', { tabId: 'db-1', stage: s, error }));
/** State of each step of the stepper, from its accessible text. */
const steps = () =>
  [...document.querySelectorAll('.stepper .step')].map((li) => {
    const text = li.textContent || '';
    for (const s of ['done', 'current', 'failed', 'todo'] as const) if (text.includes(t(`connect.state_${s}`))) return s;
    return '?';
  });
const card = () => document.querySelector<HTMLElement>('.connect-card');
const footer = () => within(document.querySelector<HTMLElement>('.modal-footer')!);
const field = () => waitFor(() => within(document.querySelector<HTMLElement>('.modal')!).getByRole('textbox'));
const row = (label: string) => screen.getByText(label, { selector: '.db-row-label' }).closest<HTMLElement>('[role="treeitem"]')!;
const expand = (label: string) => act(async () => fireEvent.mouseDown(row(label).querySelector('.db-chevron')!));

eachLanguage(['fr', 'en'], () => {
  describe('DbTab connection', () => {
    it('follows the connection steps, fails at the stage reached, and Retry starts again', async () => {
      const first = deferred<ServerInfo>();
      dbm.open.mockReturnValueOnce(first.promise);
      const { onStatus, user } = renderTab();
      await waitFor(() => expect(dbm.open).toHaveBeenCalledWith('db-1', 'pam:acme:p1'));
      expect(card()?.textContent).toContain(plain(t('connect.connecting_to', { name: 'shop-db' })));
      // Before any event the first step is under way.
      expect(steps()).toEqual(['current', 'todo', 'todo']);
      await stage('credentials');
      expect(steps()).toEqual(['current', 'todo', 'todo']);
      await stage('gateway');
      expect(steps()).toEqual(['done', 'current', 'todo']);
      // A late event changes nothing.
      await stage('credentials');
      expect(steps()).toEqual(['done', 'current', 'todo']);
      // The backend reports the failure at the stage reached, then the call fails.
      await stage('session', 'proxy refused the token');
      await act(async () => first.reject(new Error('proxy refused the token')));
      expect(steps()).toEqual(['done', 'done', 'failed']);
      expect(card()?.textContent).toContain(plain(t('connect.failed_to', { name: 'shop-db' })));
      expect(within(card()!).getByText('proxy refused the token')).toBeTruthy();
      expect(onStatus).toHaveBeenLastCalledWith('db-1', 'closed');
      // No Oracle button on PostgreSQL.
      expect(screen.queryByRole('button', { name: tr('db.oracle_change_service') })).toBeNull();

      // Retry: a new attempt, its progress from the start.
      const second = deferred<ServerInfo>();
      dbm.open.mockReturnValueOnce(second.promise);
        await user.click(within(card()!).getByRole('button', { name: tr('common.retry') }));
      expect(dbm.open).toHaveBeenCalledTimes(2);
      expect(steps()).toEqual(['current', 'todo', 'todo']);
      await stage('gateway');
      expect(steps()).toEqual(['done', 'current', 'todo']);
      await stage('done');
      await act(async () => second.resolve(server()));
      expect(card()).toBeNull();
      expect(onStatus).toHaveBeenLastCalledWith('db-1', 'connected');
      // The explorer of the connected server.
      expect(await screen.findByText('shop', { selector: '.db-row-label' })).toBeTruthy();
    });

    it('marks the current step failed when the call fails without a stage event', async () => {
      dbm.open.mockRejectedValueOnce(new Error('token request refused'));
      renderTab();
      await screen.findByText('token request refused');
      expect(steps()).toEqual(['failed', 'todo', 'todo']);
    });
  });
});

describe('DbTab Oracle service name', () => {
  beforeEach(() => {
    dbm.open.mockResolvedValue(server('oracle'));
  });

  it('asks the service name before connecting the first time; Cancel ends the attempt', async () => {
    dbm.target.mockResolvedValue({ protocol: 'oracle', service: '' });
    const { user } = renderTab();
    expect(await screen.findByText(t('db.oracle_service_label'))).toBeTruthy();
    await user.click(footer().getByRole('button', { name: t('common.cancel') }));
    expect(await screen.findByText(t('db.oracle_service_required'))).toBeTruthy();
    expect(dbm.open).not.toHaveBeenCalled();
    expect(dbm.setService).not.toHaveBeenCalled();
  });

  it('saves the service typed, then connects', async () => {
    dbm.target.mockResolvedValueOnce({ protocol: 'oracle', service: '' });
    const { user } = renderTab();
    const input = await field();
    await user.type(input, '  FREEPDB1 ');
    await user.click(footer().getByRole('button', { name: t('db.connect') }));
    await waitFor(() => expect(dbm.open).toHaveBeenCalledTimes(1));
    expect(dbm.setService).toHaveBeenCalledWith('pam:acme:p1', 'FREEPDB1');
  });

  it('"Service name…" after a failure: the new name is saved and the tab connects again', async () => {
    dbm.target.mockResolvedValue({ protocol: 'oracle', service: 'WRONG' });
    dbm.open.mockRejectedValueOnce(new Error('ORA-12514: listener does not know of service'));
    const { user } = renderTab();
    await screen.findByText('ORA-12514: listener does not know of service');
    const change = screen.getByRole('button', { name: tr('db.oracle_change_service') });
    expect(change.title).toBe(t('db.oracle_service_current', { s: 'WRONG' }));
    await user.click(change);
    const input = await field();
    expect((input as HTMLInputElement).value).toBe('WRONG');
    await user.clear(input);
    await user.type(input, 'FREEPDB1');
    await user.click(footer().getByRole('button', { name: t('db.connect') }));
    await waitFor(() => expect(dbm.open).toHaveBeenCalledTimes(2));
    expect(dbm.setService).toHaveBeenCalledWith('pam:acme:p1', 'FREEPDB1');
    await waitFor(() => expect(card()).toBeNull());
  });

  it('"Service name…": a name the application cannot save is told, the tab stays as it was', async () => {
    dbm.target.mockResolvedValue({ protocol: 'oracle', service: 'WRONG' });
    dbm.open.mockRejectedValueOnce(new Error('ORA-12514'));
    const { user } = renderTab();
    await screen.findByText('ORA-12514');
    dbm.setService.mockRejectedValueOnce(new Error('settings not writable'));
    await user.click(screen.getByRole('button', { name: tr('db.oracle_change_service') }));
    await user.type(await field(), 'X');
    await user.click(footer().getByRole('button', { name: t('db.connect') }));
    expect(await screen.findByText('settings not writable')).toBeTruthy();
    expect(dbm.open).toHaveBeenCalledTimes(1);
  });
});

describe('DbTab explorer and data editor', () => {
  /** Connected, then shop → public → Tables → orders opened in a data editor. */
  async function openOrders(opts: Opts = {}) {
    const r = renderTab(opts);
    await screen.findByText('shop', { selector: '.db-row-label' });
    await expand('shop');
    await screen.findByText('public', { selector: '.db-row-label' });
    expect(dbm.schemas).toHaveBeenCalledWith('db-1', 'shop');
    await expand('public');
    await screen.findByText(t('db.tables'), { selector: '.db-row-label' });
    expect(dbm.objects).toHaveBeenCalledWith('db-1', 'shop', 'public');
    await expand(t('db.tables'));
    await act(async () => fireEvent.doubleClick(row('orders')));
    await screen.findByText('alpha', { selector: '.rg-cell' });
    // The editor takes the focus on the next frame (a cell editor open before would lose it).
    await act(() => new Promise<void>((r) => requestAnimationFrame(() => r())));
    expect(dbm.tableData).toHaveBeenCalledWith('db-1', 'shop', 'public', 'orders', expect.objectContaining({ offset: 0 }));
    // The inner tab of the table.
    expect(screen.getByRole('tab', { name: /orders/ })).toBeTruthy();
    return r;
  }

  async function editCell(text: string, value: string) {
    fireEvent.doubleClick(screen.getByText(text, { selector: '.rg-cell' }));
    const ed = await waitFor(() => {
      const e = document.querySelector<HTMLTextAreaElement>('.rg-editor textarea');
      if (!e) throw new Error('no cell editor');
      return e;
    });
    fireEvent.change(ed, { target: { value } });
    fireEvent.keyDown(ed, { key: 'Enter' });
    await act(() => new Promise<void>((r) => requestAnimationFrame(() => r())));
    // The change is pending (counted in the toolbar).
    await waitFor(() => expect(document.querySelector('.dbe-count')?.textContent).toBe('1'));
  }

  it('edits a cell, previews the SQL, applies it, and reloads the table', async () => {
    const onDirty = vi.fn();
    const { user } = await openOrders({ onDirty });
    await editCell('alpha', 'gamma');
    expect(onDirty).toHaveBeenLastCalledWith(true);
    await user.click(screen.getByRole('button', { name: tr('common.submit') }));
    const change = [{ kind: 'update', key: { id: '1' }, values: { name: 'gamma' } }];
    expect(await screen.findByText('UPDATE public.orders SET name = $1 WHERE id = $2;')).toBeTruthy();
    expect(dbm.applyChanges).toHaveBeenLastCalledWith('db-1', 'shop', 'public', 'orders', change, true);
    dbm.tableData.mockResolvedValue({ ...page(), result: { ...page().result, rows: [['1', 'gamma'], ['2', 'beta']] } });
    await user.click(within(document.querySelector<HTMLElement>('.modal')!).getByRole('button', { name: t('db.execute') }));
    expect(dbm.applyChanges).toHaveBeenLastCalledWith('db-1', 'shop', 'public', 'orders', change, false);
    await waitFor(() => expect(dbm.tableData).toHaveBeenCalledTimes(2));
    expect(await screen.findByText('gamma', { selector: '.rg-cell' })).toBeTruthy();
    expect(onDirty).toHaveBeenLastCalledWith(false);
  });

  it('keeps the changes when the server refuses them: the error in the preview, still unsaved', async () => {
    const onDirty = vi.fn();
    const { user } = await openOrders({ onDirty });
    await editCell('alpha', 'gamma');
    await user.click(screen.getByRole('button', { name: tr('common.submit') }));
    const modal = await waitFor(() => {
      const m = document.querySelector<HTMLElement>('.modal');
      if (!m) throw new Error('no preview');
      return m;
    });
    dbm.applyChanges.mockRejectedValueOnce(new Error('row changed by another session'));
    await user.click(await within(modal).findByRole('button', { name: t('db.execute') }));
    expect(await within(modal).findByText('row changed by another session')).toBeTruthy();
    expect(dbm.tableData).toHaveBeenCalledTimes(1);
    expect(onDirty).toHaveBeenLastCalledWith(true);
  });

  it('refuses to detach while a data editor has unsaved changes', async () => {
    const onDetach = vi.fn().mockResolvedValue(true);
    const { user } = await openOrders({ onDetach });
    await editCell('alpha', 'gamma');
    await user.click(screen.getByRole('button', { name: t('common.detach') }));
    expect(await screen.findByText(t('db.detach_blocked'))).toBeTruthy();
    expect(screen.getByText(plain(t('db.detach_unsaved_changes')))).toBeTruthy();
    expect(onDetach).not.toHaveBeenCalled();
    expect(fapi.dbTabStateSet).not.toHaveBeenCalled();
    // The editor and its change are still there.
    expect(screen.getByText('gamma', { selector: '.rg-cell' })).toBeTruthy();
  });

  it('detaches once the changes are applied: the snapshot names the table tab', async () => {
    const onDetach = vi.fn().mockResolvedValue(true);
    const { user } = await openOrders({ onDetach });
    await user.click(screen.getByRole('button', { name: t('common.detach') }));
    await waitFor(() => expect(onDetach).toHaveBeenCalled());
    const snap = JSON.parse(fapi.dbTabStateSet.mock.calls[0][1] as string);
    expect(snap.tabs).toEqual([expect.objectContaining({ kind: 'data', db: 'shop', schema: 'public', table: 'orders' })]);
    expect(snap.explorer.expanded).toEqual(expect.arrayContaining([expect.stringContaining('shop')]));
  });

  it('asks before closing a table tab with unsaved changes; Cancel keeps it', async () => {
    const { user } = await openOrders();
    await editCell('alpha', 'gamma');
    const tab = screen.getByRole('tab', { name: /orders/ });
    await user.click(within(tab).getByRole('button', { name: t('common.close') }));
    expect(await screen.findByText(plain(t('db.pending_changes_will_lost')))).toBeTruthy();
    await user.click(footer().getByRole('button', { name: t('common.cancel') }));
    expect(screen.getByRole('tab', { name: /orders/ })).toBeTruthy();
    await user.click(within(screen.getByRole('tab', { name: /orders/ })).getByRole('button', { name: t('common.close') }));
    await user.click(footer().getByRole('button', { name: t('db.discard_changes') }));
    await waitFor(() => expect(screen.queryByRole('tab', { name: /orders/ })).toBeNull());
  });
});

describe('DbTab explorer splitter', () => {
  it('resizes the explorer with the arrows and the mouse, between 180 px and 70 % of the tab', async () => {
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ left: 0, top: 0, width: 1000, height: 600, right: 1000, bottom: 600, x: 0, y: 0, toJSON: () => ({}) });
    try {
      renderTab();
      await waitFor(() => expect(dbm.open).toHaveBeenCalled());
      const sep = screen.getByRole('separator', { name: tr('db.resize_explorer') });
      const left = () => document.querySelector<HTMLElement>('.db-left')!.style.width;
      expect(sep.getAttribute('aria-orientation')).toBe('vertical');
      expect(sep.tabIndex).toBe(0);
      expect(sep.getAttribute('aria-valuenow')).toBe('300');
      fireEvent.keyDown(sep, { key: 'ArrowRight' });
      expect(left()).toBe('316px');
      expect(sep.getAttribute('aria-valuenow')).toBe('316');
      expect(sep.getAttribute('aria-valuemin')).toBe('180');
      expect(sep.getAttribute('aria-valuemax')).toBe('700');
      // Not this splitter's axis.
      fireEvent.keyDown(sep, { key: 'ArrowDown' });
      expect(left()).toBe('316px');
      for (let i = 0; i < 20; i++) fireEvent.keyDown(sep, { key: 'ArrowLeft' });
      expect(left()).toBe('180px');
      fireEvent.mouseDown(sep, { clientX: 180 });
      fireEvent.mouseMove(window, { clientX: 500 });
      expect(left()).toBe('500px');
      fireEvent.mouseMove(window, { clientX: 950 });
      expect(left()).toBe('700px');
      fireEvent.mouseUp(window);
      for (let i = 0; i < 3; i++) fireEvent.keyDown(sep, { key: 'ArrowRight' });
      expect(left()).toBe('700px');
    } finally {
      rect.mockRestore();
    }
  });
});
