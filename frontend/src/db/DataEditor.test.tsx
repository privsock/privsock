import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AskProvider } from '../components/Ask';
import { ToastProvider } from '../components/Toasts';
import { t } from '../i18n';
import type { DbApi, Fake } from '../test/fakeDbApi';
import { plain } from '../testText';
import DataEditor from './DataEditor';
import type { TableData } from './dbapi';
import { tr } from '../test/render';

const fake = vi.hoisted(() => ({ db: undefined as unknown as Fake<DbApi> }));
vi.mock('./dbapi', async (orig) => {
  const { makeFake } = await import('../test/fakeDbApi');
  fake.db = makeFake<DbApi>('dbapi');
  return { ...(await orig<typeof import('./dbapi')>()), dbapi: fake.db.api };
});

globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver;

const page = (total = 2): TableData => ({
  result: {
    command: 'SELECT 2',
    columns: [
      { name: 'id', type: 'int4', numeric: true },
      { name: 'name', type: 'text', numeric: false },
    ],
    rows: [
      ['1', 'a'],
      ['2', 'b'],
    ],
    rowsAffected: 0,
    truncated: false,
    durationMs: 1,
  },
  keyColumns: ['id'],
  hiddenCtid: false,
  editable: true,
  total,
  sql: 'SELECT * FROM orders',
});

let tableData: ReturnType<typeof vi.fn>;
let applyChanges: ReturnType<typeof vi.fn>;
let onDirty: ReturnType<typeof vi.fn>;

beforeEach(() => {
  tableData = vi.fn().mockResolvedValue(page());
  applyChanges = vi.fn().mockResolvedValue('-- the SQL');
  onDirty = vi.fn();
  fake.db.reset({ tableData, applyChanges });
});
afterEach(cleanup);

async function setup() {
  render(
    <ToastProvider>
      <AskProvider>
        <DataEditor tabId="tab" db="shop" schema="public" table="orders" kind="table" active={false} onOpenConsole={() => {}} onDirty={onDirty} />
      </AskProvider>
    </ToastProvider>,
  );
  await screen.findByText('a');
}

const cell = (text: string) => screen.getByText(text, { selector: '.rg-cell' });
const gridEl = () => document.querySelector<HTMLElement>('.rg-scroll')!;
const rowOf = (text: string) => cell(text).closest('.rg-row')!;
const editor = () => document.querySelector<HTMLTextAreaElement>('.rg-editor textarea');
const waitEditor = () =>
  waitFor(() => {
    const e = editor();
    if (!e) throw new Error('no cell editor');
    return e;
  });
const count = () => document.querySelector('.dbe-count')?.textContent ?? null;

async function edit(text: string, value: string) {
  fireEvent.doubleClick(cell(text));
  const ed = await waitEditor();
  fireEvent.change(ed, { target: { value } });
  fireEvent.keyDown(ed, { key: 'Enter' });
  // The grid takes the focus back on the next frame.
  await act(() => new Promise<void>((r) => requestAnimationFrame(() => r())));
}

describe('DataEditor', () => {
  it('an edit back to the original value is no change any more', async () => {
    await setup();
    await edit('a', 'x');
    expect(count()).toBe('1');
    expect(onDirty).toHaveBeenLastCalledWith(true);
    await edit('x', 'a');
    expect(count()).toBeNull();
    expect(onDirty).toHaveBeenLastCalledWith(false);
  });

  it('previews then applies exactly the pending deletes and inserts', async () => {
    await setup();
    fireEvent.mouseDown(cell('b'));
    fireEvent.keyDown(gridEl(), { key: 'Delete' });
    expect(rowOf('b').className).toContain('row-deleted');
    fireEvent.click(screen.getByRole('button', { name: t('db.add_row') }));
    // The new row opens on its first column: left DEFAULT, then the name.
    fireEvent.keyDown(await waitEditor(), { key: 'Tab' });
    await waitFor(() => expect(document.querySelector('.rg-cell.editing')?.parentElement?.querySelectorAll('.rg-cell')[1].classList.contains('editing')).toBe(true));
    const ed = editor()!;
    fireEvent.change(ed, { target: { value: 'c' } });
    fireEvent.keyDown(ed, { key: 'Enter' });
    expect(count()).toBe('2');

    const changes = [
      { kind: 'delete', key: { id: '2' }, values: {} },
      { kind: 'insert', key: {}, values: { name: 'c' } },
    ];
    fireEvent.click(screen.getByRole('button', { name: tr('common.submit') }));
    expect(await screen.findByText('-- the SQL')).toBeTruthy();
    expect(applyChanges).toHaveBeenLastCalledWith('tab', 'shop', 'public', 'orders', changes, true);
    const modal = document.querySelector<HTMLElement>('.modal')!;
    await act(async () => fireEvent.click(within(modal).getByRole('button', { name: t('db.execute') })));
    expect(applyChanges).toHaveBeenLastCalledWith('tab', 'shop', 'public', 'orders', changes, false);
    await waitFor(() => expect(tableData).toHaveBeenCalledTimes(2)); // reloaded
  });

  it('asks before leaving a page with pending changes', async () => {
    tableData.mockResolvedValue(page(300));
    await setup();
    await edit('a', 'x');
    const next = screen.getByRole('button', { name: t('db.next_page') });
    fireEvent.click(next);
    expect(await screen.findByText(plain(t('db.pending_changes_will_lost')))).toBeTruthy();
    fireEvent.click(within(document.querySelector<HTMLElement>('.modal-footer')!).getByRole('button', { name: t('common.cancel') }));
    await waitFor(() => expect(document.querySelector('.modal')).toBeNull());
    expect(tableData).toHaveBeenCalledTimes(1);
    expect(count()).toBe('1');

    fireEvent.click(next);
    await screen.findByText(plain(t('db.pending_changes_will_lost')));
    fireEvent.click(within(document.querySelector<HTMLElement>('.modal-footer')!).getByRole('button', { name: t('db.discard_changes') }));
    await waitFor(() => expect(tableData).toHaveBeenCalledTimes(2));
    expect(tableData.mock.calls[1][4]).toMatchObject({ offset: 100, limit: 100 });
  });

  it('keeps the selection on the same rows when new rows go away', async () => {
    await setup();
    fireEvent.click(screen.getByRole('button', { name: t('db.add_row') }));
    fireEvent.keyDown(await waitEditor(), { key: 'Escape' });
    await waitFor(() => expect(editor()).toBeNull());
    // The new row and "a", then Delete: the new row goes, "a" is marked.
    fireEvent.mouseDown(document.querySelector('.rg-row.row-new .rg-cell')!);
    fireEvent.mouseDown(cell('a'), { shiftKey: true });
    fireEvent.keyDown(gridEl(), { key: 'Delete' });
    expect(document.querySelector('.rg-row.row-new')).toBeNull();
    expect(rowOf('a').className).toContain('row-deleted');
    // Delete again: "a" comes back, "b" (now where "a" was) is untouched.
    fireEvent.keyDown(gridEl(), { key: 'Delete' });
    expect(rowOf('a').className).not.toContain('row-deleted');
    expect(rowOf('b').className).not.toContain('row-deleted');
  });
});
