// SftpTab use cases with a fake backend: the connection steps of the remote
// pane (failure, Retry), listings answered out of order, transfers by drag
// and drop (folder rows, overwrite confirmation), transfer events refreshing
// the destination pane, rename, delete and keyboard navigation.
import { act, cleanup, fireEvent, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, type FileEntry, type FileSide, type Listing, type Transfer } from '../api';
import { connectStages, listenConnectStages } from '../components/connectStages';
import { t } from '../i18n';
import { deleteShortcut } from '../shortcuts';
import { asFake, deferred } from '../test/fakeApi';
import { eachLanguage, eachPlatform, modKey, renderUI, tr } from '../test/render';
import SftpTab from './SftpTab';

vi.mock('../api', async (orig) => {
  const actual = await orig<typeof import('../api')>();
  const { createFakeApi } = await import('../test/fakeApi');
  return { ...actual, api: createFakeApi(actual.api) };
});
// System file drops are covered by filedrop.test.tsx.
vi.mock('../filedrop', () => ({ isFileDrag: () => false, useFileDrop: () => {} }));

const fake = asFake(api);
const TAB = 'sftp-1';

type OpenInfo = Awaited<ReturnType<typeof api.sftpOpen>>;

const entry = (dir: string, name: string, isDir = false): FileEntry => ({
  name, path: `${dir === '/' ? '' : dir}/${name}`, dir: isDir, link: false, size: 10, mode: isDir ? 'drwxr-xr-x' : '-rw-r--r--', modTime: 0,
});
const listing = (path: string, entries: [string, boolean?][], parent = '/'): Listing => ({ path, parent, entries: entries.map(([n, d]) => entry(path, n, d)) });

/** Folders of the fake file systems, by side then path ('' = the start folder). */
const trees: Record<FileSide, Record<string, Listing>> = {
  local: {
    '': listing('/local', [['docs', true], ['a.txt'], ['b.txt']]),
    '/local': listing('/local', [['docs', true], ['a.txt'], ['b.txt']]),
    '/local/docs': listing('/local/docs', [['notes.md']], '/local'),
    '/': listing('/', [['local', true]], ''),
  },
  remote: {
    '/home': listing('/home', [['sub', true], ['a.txt']]),
    '/home/sub': listing('/home/sub', [['deep.txt']], '/home'),
  },
};

let offStages: () => void = () => {};
beforeEach(() => {
  offStages = listenConnectStages();
  fake.sftpClose.mockResolvedValue(undefined);
  fake.sftpOpen.mockResolvedValue({ remoteHome: '/home' } as OpenInfo);
  fake.filesList.mockImplementation(async (_tab, side, dir) => {
    const l = trees[side][dir];
    if (!l) throw new Error(`no such folder: ${dir}`);
    return l;
  });
  fake.filesTransfer.mockResolvedValue(undefined as never);
  fake.filesRename.mockResolvedValue(undefined as never);
  fake.filesDelete.mockResolvedValue(undefined as never);
});
afterEach(() => {
  cleanup();
  offStages();
  connectStages.reset({ tabId: TAB });
});

const onStatus = vi.fn();
const renderTab = async () => {
  onStatus.mockReset();
  const r = renderUI(<SftpTab tabId={TAB} connectionId="c1" title="srv01" active onStatus={onStatus} />);
  await act(async () => {});
  return r;
};

const pane = (side: FileSide) => document.querySelectorAll<HTMLElement>('.file-pane')[side === 'local' ? 0 : 1];
const row = (side: FileSide, name: string) => within(pane(side)).getByText(name).closest<HTMLElement>('.file-row')!;
const names = (side: FileSide) => [...pane(side).querySelectorAll('.file-row:not(.parent) .file-label')].map((x) => x.textContent);
const selected = (side: FileSide) => [...pane(side).querySelectorAll('.file-row.selected .file-label')].map((x) => x.textContent);
const pathField = (side: FileSide) => pane(side).querySelector<HTMLInputElement>('.pane-path')!;
const steps = () =>
  [...document.querySelectorAll('.connect-card .step')].map((li) => ['done', 'current', 'failed', 'todo'].find((s) => li.classList.contains(s)));
const dialog = () => within(screen.getByRole('dialog'));
/** Lets the listings asked by a key press answer. */
const flush = () => act(async () => {});
const listCalls = (side: FileSide) => fake.filesList.mock.calls.filter((c) => c[1] === side).map((c) => c[2]);

/** A DataTransfer for the in-page drags (jsdom has none). */
function dataTransfer() {
  const data: Record<string, string> = {};
  return {
    types: [] as string[],
    effectAllowed: '',
    dropEffect: '',
    setData(k: string, v: string) {
      data[k] = v;
      this.types.push(k);
    },
    getData: (k: string) => data[k] ?? '',
  };
}
/** Drags the row of one pane and drops it on target (a folder row, or a pane). */
function dragTo(from: HTMLElement, target: HTMLElement) {
  const dt = dataTransfer();
  fireEvent.dragStart(from, { dataTransfer: dt });
  fireEvent.dragOver(target, { dataTransfer: dt });
  fireEvent.drop(target, { dataTransfer: dt });
}

eachLanguage(['fr', 'en'], () => {
  describe('SftpTab connection steps', () => {
    it('follows the stages, fails at the stage reached, and Retry connects', async () => {
      const first = deferred<OpenInfo>();
      fake.sftpOpen.mockReturnValueOnce(first.promise);
      await renderTab();
      const card = () => document.querySelector<HTMLElement>('.connect-card')!;
      expect(card().getAttribute('role')).toBe('status');
      expect(card().textContent).toContain(t('connect.connecting_to', { name: 'srv01' }));
      expect(within(card()).getByText(t('connect.step_files'))).toBeTruthy();
      expect(steps()).toEqual(['current', 'todo', 'todo']);

      await act(async () => fake.$bus.emit('connect:stage', { tabId: TAB, stage: 'credentials' }));
      await act(async () => fake.$bus.emit('connect:stage', { tabId: TAB, stage: 'gateway' }));
      expect(steps()).toEqual(['done', 'current', 'todo']);
      // Another tab's events do not move this one.
      await act(async () => fake.$bus.emit('connect:stage', { tabId: 'sftp-2', stage: 'session' }));
      expect(steps()).toEqual(['done', 'current', 'todo']);

      // The backend reports the failure at the session, then the open fails.
      await act(async () => fake.$bus.emit('connect:stage', { tabId: TAB, stage: 'session', error: 'host key changed' }));
      await act(async () => first.reject(new Error('host key changed')));
      expect(card().getAttribute('role')).toBe('alert');
      expect(card().textContent).toContain(t('connect.failed_to', { name: 'srv01' }));
      expect(within(card()).getByText('host key changed')).toBeTruthy();
      expect(steps()).toEqual(['done', 'done', 'failed']);
      expect(onStatus).toHaveBeenLastCalledWith(TAB, 'closed');
      // The local pane works without the session; the remote one is disabled.
      expect(names('local')).toEqual(['docs', 'a.txt', 'b.txt']);
      expect(pathField('remote').disabled).toBe(true);

      // Retry: a new attempt, its progress starting over.
      const second = deferred<OpenInfo>();
      fake.sftpOpen.mockReturnValueOnce(second.promise);
      await act(async () => fireEvent.click(within(card()).getByRole('button', { name: tr('common.retry') })));
      expect(fake.sftpOpen).toHaveBeenCalledTimes(2);
      expect(steps()).toEqual(['current', 'todo', 'todo']);
      expect(onStatus).toHaveBeenLastCalledWith(TAB, 'connecting');
      await act(async () => second.resolve({ remoteHome: '/home' } as OpenInfo));
      expect(document.querySelector('.connect-card')).toBeNull();
      expect(onStatus).toHaveBeenLastCalledWith(TAB, 'connected');
      expect(names('remote')).toEqual(['sub', 'a.txt']);
      expect(pathField('remote').value).toBe('/home');
    });

    it('marks the first step failed when the open fails without any event', async () => {
      fake.sftpOpen.mockRejectedValueOnce(new Error('token refused'));
      await renderTab();
      expect(steps()).toEqual(['failed', 'todo', 'todo']);
      expect(screen.getByText('token refused')).toBeTruthy();
    });
  });
});

describe('SftpTab listings', () => {
  it('never lets an older listing replace a newer one, in each pane', async () => {
    const { user } = await renderTab();
    expect(names('local')).toEqual(['docs', 'a.txt', 'b.txt']);
    const slow = deferred<Listing>();
    const fast = deferred<Listing>();
    fake.filesList.mockReturnValueOnce(slow.promise).mockReturnValueOnce(fast.promise);
    // Opens docs (slow), then types another folder (fast).
    await act(async () => fireEvent.doubleClick(row('local', 'docs')));
    await user.clear(pathField('local'));
    await user.type(pathField('local'), '/{Enter}');
    expect(listCalls('local').slice(-2)).toEqual(['/local/docs', '/']);

    // A remote navigation in flight meanwhile.
    const remote = deferred<Listing>();
    fake.filesList.mockReturnValueOnce(remote.promise);
    await act(async () => fireEvent.doubleClick(row('remote', 'sub')));

    await act(async () => fast.resolve(trees.local['/']));
    expect(names('local')).toEqual(['local']);
    await act(async () => slow.resolve(trees.local['/local/docs']));
    expect(names('local')).toEqual(['local']);
    expect(pathField('local').value).toBe('/');
    // The local answers did not drop the remote one.
    await act(async () => remote.resolve(trees.remote['/home/sub']));
    expect(names('remote')).toEqual(['deep.txt']);
  });

  it('ignores the failure of an older listing', async () => {
    await renderTab();
    const slow = deferred<Listing>();
    fake.filesList.mockReturnValueOnce(slow.promise);
    await act(async () => fireEvent.doubleClick(row('local', 'docs')));
    await act(async () => fireEvent.keyDown(pane('local'), { key: 'F5' }));
    await act(async () => slow.reject(new Error('permission denied')));
    expect(pane('local').querySelector('.pane-error')).toBeNull();
    expect(names('local')).toEqual(['docs', 'a.txt', 'b.txt']);
  });
});

describe('SftpTab drag and drop', () => {
  it('uploads onto the folder row it is dropped on, without asking', async () => {
    await renderTab();
    dragTo(row('local', 'a.txt'), row('remote', 'sub'));
    await act(async () => {});
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(fake.filesTransfer).toHaveBeenCalledWith(TAB, 'upload', ['/local/a.txt'], '/home/sub');
  });

  it('downloads the dragged selection onto a local folder row', async () => {
    await renderTab();
    fireEvent.click(row('remote', 'a.txt'));
    dragTo(row('remote', 'a.txt'), row('local', 'docs'));
    await act(async () => {});
    expect(fake.filesTransfer).toHaveBeenCalledWith(TAB, 'download', ['/home/a.txt'], '/local/docs');
  });

  it('ignores a drop on a folder of the same pane', async () => {
    await renderTab();
    dragTo(row('local', 'a.txt'), row('local', 'docs'));
    await act(async () => {});
    expect(fake.filesTransfer).not.toHaveBeenCalled();
  });

  it('asks before replacing an item of the folder shown; Cancel transfers nothing', async () => {
    await renderTab();
    dragTo(row('local', 'a.txt'), pane('remote'));
    await act(async () => {});
    expect(dialog().getByText(t('sftp.replace_files'))).toBeTruthy();
    expect(dialog().getByText('/home', { selector: 'code' })).toBeTruthy();
    await act(async () => fireEvent.click(dialog().getByRole('button', { name: t('common.cancel') })));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(fake.filesTransfer).not.toHaveBeenCalled();

    dragTo(row('local', 'a.txt'), pane('remote'));
    await act(async () => {});
    await act(async () => fireEvent.click(dialog().getByRole('button', { name: t('sftp.replace') })));
    expect(fake.filesTransfer).toHaveBeenCalledTimes(1);
    expect(fake.filesTransfer).toHaveBeenCalledWith(TAB, 'upload', ['/local/a.txt'], '/home');
  });

  it('transfers without asking when nothing clashes', async () => {
    await renderTab();
    dragTo(row('local', 'b.txt'), pane('remote'));
    await act(async () => {});
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(fake.filesTransfer).toHaveBeenCalledWith(TAB, 'upload', ['/local/b.txt'], '/home');
  });
});

describe('SftpTab transfer events', () => {
  const xfer = (over: Partial<Transfer>): Transfer =>
    ({ id: 'x1', tabId: TAB, direction: 'upload', label: 'a.txt', destDir: '/home', done: 10, total: 10, current: '', state: 'done', error: '', ...over }) as Transfer;

  it('refreshes only the destination pane, when it shows the destination folder', async () => {
    await renderTab();
    fake.filesList.mockClear();
    await act(async () => fake.$bus.emit('xfer:update', xfer({ state: 'running', done: 5 })));
    expect(fake.filesList).not.toHaveBeenCalled();
    await act(async () => fake.$bus.emit('xfer:update', xfer({})));
    expect(fake.filesList.mock.calls).toEqual([[TAB, 'remote', '/home']]);

    // Another folder than the one shown, another tab: nothing to refresh.
    fake.filesList.mockClear();
    await act(async () => fake.$bus.emit('xfer:update', xfer({ id: 'x2', destDir: '/home/sub' })));
    await act(async () => fake.$bus.emit('xfer:update', xfer({ id: 'x3', tabId: 'sftp-2' })));
    expect(fake.filesList).not.toHaveBeenCalled();
    expect(document.querySelectorAll('.queue-row')).toHaveLength(2);

    // A failed download: the local pane, and a toast with the reason.
    await act(async () => fake.$bus.emit('xfer:update', xfer({ id: 'x4', direction: 'download', destDir: '/local', state: 'error', error: 'disk full' })));
    expect(fake.filesList.mock.calls).toEqual([[TAB, 'local', '/local']]);
    expect(screen.getByText('disk full')).toBeTruthy();
  });

  it('keeps the selection of the refreshed pane', async () => {
    await renderTab();
    fireEvent.click(row('remote', 'a.txt'));
    await act(async () => fake.$bus.emit('xfer:update', xfer({})));
    expect(selected('remote')).toEqual(['a.txt']);
  });
});

describe('SftpTab rename', () => {
  it('renames with F2 and refreshes the pane; the same name or Cancel does nothing', async () => {
    const { user } = await renderTab();
    await user.click(row('remote', 'a.txt'));
    await user.keyboard('{F2}');
    const input = dialog().getByRole('textbox', { name: t('common.new_name') }) as HTMLInputElement;
    expect(input.value).toBe('a.txt');
    // The name without its extension is selected, as in file managers.
    expect([input.selectionStart, input.selectionEnd]).toEqual([0, 1]);
    await user.keyboard('{Enter}');
    expect(fake.filesRename).not.toHaveBeenCalled();

    await user.click(row('remote', 'a.txt'));
    await user.keyboard('{F2}');
    await user.click(dialog().getByRole('button', { name: t('common.cancel') }));
    expect(fake.filesRename).not.toHaveBeenCalled();

    fake.filesList.mockClear();
    await user.click(row('remote', 'a.txt'));
    await user.keyboard('{F2}');
    await user.keyboard('renamed{Enter}');
    expect(fake.filesRename).toHaveBeenCalledWith(TAB, 'remote', '/home/a.txt', 'renamed.txt');
    expect(fake.filesList.mock.calls).toEqual([[TAB, 'remote', '/home']]);
  });

  it('reports a rename refused by the server, then refreshes', async () => {
    fake.filesRename.mockRejectedValue(new Error('permission denied'));
    const { user } = await renderTab();
    await user.click(row('local', 'b.txt'));
    await user.keyboard('{F2}c{Enter}');
    expect(fake.filesRename).toHaveBeenCalledWith(TAB, 'local', '/local/b.txt', 'c.txt');
    expect(await screen.findByText('permission denied')).toBeTruthy();
  });
});

eachPlatform(['darwin', 'windows'], () => {
  describe('SftpTab delete', () => {
    it('asks first: Cancel keeps the files, Delete deletes them and refreshes', async () => {
      const { user } = await renderTab();
      await user.click(row('local', 'a.txt'));
      await user.click(row('local', 'b.txt'));
      await user.keyboard('{Delete}');
      expect(dialog().getByText(tr('sftp.permanently_delete_from_computer', { name: 'b.txt' }))).toBeTruthy();
      await user.click(dialog().getByRole('button', { name: t('common.cancel') }));
      expect(fake.filesDelete).not.toHaveBeenCalled();
      // The focus goes back to the pane (the dialog's autoFocus button had it), so the keys still work.
      expect(document.activeElement).toBe(pane('local'));

      // Two items, with the platform's shortcut.
      fireEvent.click(row('local', 'a.txt'), { shiftKey: true });
      fake.filesList.mockClear();
      await user.keyboard(`{${modKey()}>}{Backspace}{/${modKey()}}`);
      expect(dialog().getByText(tr('sftp.permanently_delete_items_from_computer', { count: 2 }))).toBeTruthy();
      await user.click(dialog().getByRole('button', { name: t('common.delete') }));
      expect(fake.filesDelete).toHaveBeenCalledWith(TAB, 'local', ['/local/a.txt', '/local/b.txt']);
      expect(fake.filesList.mock.calls).toEqual([[TAB, 'local', '/local']]);
    });

    it('shows the platform delete shortcut in the menu, which asks the same', async () => {
      const { user } = await renderTab();
      fireEvent.contextMenu(row('remote', 'a.txt'));
      const item = screen.getByRole('menuitem', { name: tr('common.delete_2') });
      expect(item.textContent).toContain(deleteShortcut());
      await user.click(item);
      expect(dialog().getByText(tr('sftp.permanently_delete_from_server', { name: 'a.txt' }))).toBeTruthy();
      await user.click(dialog().getByRole('button', { name: t('common.delete') }));
      expect(fake.filesDelete).toHaveBeenCalledWith(TAB, 'remote', ['/home/a.txt']);
    });
  });
});

describe('SftpTab keyboard', () => {
  it('moves the selection with the arrows, opens folders with Enter and goes up with Backspace', async () => {
    const { user } = await renderTab();
    await user.click(row('local', 'docs'));
    expect(selected('local')).toEqual(['docs']);
    await user.keyboard('{ArrowUp}');
    expect(selected('local')).toEqual(['docs']); // already the first
    await user.keyboard('{ArrowDown}{ArrowDown}');
    expect(selected('local')).toEqual(['b.txt']);
    await user.keyboard('{ArrowDown}');
    expect(selected('local')).toEqual(['b.txt']); // already the last
    await user.keyboard('{ArrowUp}{ArrowUp}');
    expect(selected('local')).toEqual(['docs']);

    await user.keyboard('{Enter}');
    await flush();
    expect(pathField('local').value).toBe('/local/docs');
    expect(names('local')).toEqual(['notes.md']);
    // Nothing selected after a folder change: the first arrow takes the first row.
    expect(selected('local')).toEqual([]);
    await user.keyboard('{ArrowDown}');
    expect(selected('local')).toEqual(['notes.md']);

    await user.keyboard('{Backspace}');
    await flush();
    expect(pathField('local').value).toBe('/local');
    await user.keyboard(`{${modKey()}>}a{/${modKey()}}`);
    expect(selected('local')).toEqual(['docs', 'a.txt', 'b.txt']);
  });

  it('transfers a file with Enter, and keeps typing in the path field to the field', async () => {
    const { user } = await renderTab();
    await user.click(row('local', 'b.txt'));
    await user.keyboard('{Enter}');
    expect(fake.filesTransfer).toHaveBeenCalledWith(TAB, 'upload', ['/local/b.txt'], '/home');

    // Backspace in the path field edits it, it does not go up.
    fake.filesList.mockClear();
    await user.click(pathField('local'));
    await user.keyboard('{End}{Backspace}');
    expect(pathField('local').value).toBe('/loca');
    expect(fake.filesList).not.toHaveBeenCalled();
    await user.keyboard('{Escape}');
    expect(pathField('local').value).toBe('/local');
  });
});
