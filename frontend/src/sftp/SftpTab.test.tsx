import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, type FileEntry, type Listing, type Transfer } from '../api';
import { AskProvider } from '../components/Ask';
import { ToastProvider } from '../components/Toasts';
import { t } from '../i18n';
import { asFake, deferred } from '../test/fakeApi';
import { plain } from '../testText';
import SftpTab from './SftpTab';

vi.mock('../api', async (orig) => {
  const actual = await orig<typeof import('../api')>();
  const { createFakeApi } = await import('../test/fakeApi');
  return { ...actual, api: createFakeApi(actual.api) };
});
vi.mock('../filedrop', () => ({ isFileDrag: () => false, useFileDrop: () => {} }));

const fake = asFake(api);

const file = (name: string): FileEntry => ({ name, path: `/home/${name}`, dir: false, link: false, size: 10, mode: '-rw-r--r--', modTime: 0 });
const listing = (names: string[]): Listing => ({ path: '/home', parent: '/', entries: names.map(file) });

beforeEach(() => {
  fake.sftpClose.mockResolvedValue(undefined);
  fake.filesList.mockImplementation(async (_tab, side) => (side === 'local' ? listing(['a.txt', 'b.txt', 'c.txt', 'd.txt']) : listing([])));
});
afterEach(cleanup);

const renderTab = () =>
  render(
    <ToastProvider>
      <AskProvider>
        <SftpTab tabId="sftp-1" connectionId="c1" title="srv01" active onStatus={() => {}} />
      </AskProvider>
    </ToastProvider>,
  );

/** Rows of the local pane, and the selected ones. */
const localPane = () => document.querySelectorAll<HTMLElement>('.file-pane')[0];
const row = (name: string) => within(localPane()).getByText(name).closest<HTMLElement>('.file-row')!;
const selected = () => [...localPane().querySelectorAll('.file-row.selected .file-label')].map((x) => x.textContent);

describe('SftpTab session', () => {
  it('closes a session whose opening answers after the tab was closed', async () => {
    const open = deferred<{ remoteHome: string }>();
    fake.sftpOpen.mockReturnValue(open.promise as Promise<Awaited<ReturnType<typeof api.sftpOpen>>>);
    const { unmount } = renderTab();
    await act(async () => {});
    unmount();
    expect(fake.sftpClose).toHaveBeenCalledTimes(1);
    await act(async () => open.resolve({ remoteHome: '/home' }));
    expect(fake.sftpClose).toHaveBeenCalledTimes(2);
    expect(fake.sftpClose).toHaveBeenLastCalledWith('sftp-1');
  });
});

describe('SftpTab selection', () => {
  it('treats a shift-click whose anchor is gone as a plain click', async () => {
    fake.sftpOpen.mockReturnValue(new Promise(() => {}));
    renderTab();
    await act(async () => {});
    fireEvent.click(row('b.txt'));
    expect(selected()).toEqual(['b.txt']);
    // b.txt deleted elsewhere: the refreshed listing no longer has the anchor.
    fake.filesList.mockResolvedValue(listing(['a.txt', 'c.txt', 'd.txt']));
    fireEvent.keyDown(localPane(), { key: 'F5' });
    await act(async () => {});
    fireEvent.click(row('d.txt'), { shiftKey: true });
    expect(selected()).toEqual(['d.txt']);
    // And it is the new anchor.
    fireEvent.click(row('a.txt'), { shiftKey: true });
    expect(selected()).toEqual(['a.txt', 'c.txt', 'd.txt']);
  });

  it('names the number of selected items in the transfer item of the menu', async () => {
    fake.sftpOpen.mockResolvedValue({ remoteHome: '/home' } as Awaited<ReturnType<typeof api.sftpOpen>>);
    renderTab();
    await act(async () => {});
    fireEvent.click(row('a.txt'));
    fireEvent.click(row('b.txt'), { shiftKey: true });
    fireEvent.contextMenu(row('b.txt'));
    expect(screen.getByRole('menuitem', { name: plain(t('sftp.upload_to_server_n', { count: 2 })) })).toBeTruthy();
  });
});

describe('SftpTab transfers', () => {
  it('reports a cancel that fails', async () => {
    fake.sftpOpen.mockResolvedValue({ remoteHome: '/home' } as Awaited<ReturnType<typeof api.sftpOpen>>);
    fake.filesCancel.mockRejectedValue(new Error('no such transfer'));
    renderTab();
    await act(async () => {});
    const tr = { id: 'x1', tabId: 'sftp-1', direction: 'upload', label: 'a.txt', destDir: '/home', done: 1, total: 10, current: '', state: 'running', error: '' } as Transfer;
    await act(async () => fake.$bus.emit('xfer:update', tr));
    await userEvent.click(within(document.querySelector<HTMLElement>('.transfer-queue')!).getByRole('button', { name: t('common.cancel') }));
    expect(fake.filesCancel).toHaveBeenCalledWith('x1');
    expect(await screen.findByText('no such transfer')).toBeTruthy();
    expect(screen.getByText(plain(t('sftp.cancel_transfer_failed')))).toBeTruthy();
  });
});
