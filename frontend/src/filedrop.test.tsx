// Files dropped from the system (Wails "files:dropped"): routed to the zone
// under the point with the element there, or to the zone named by the drop;
// other windows' drops, unknown zones and unmounted handlers ignored; and the
// SFTP tab uploading what is dropped onto its remote pane.
import { act, cleanup, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, type FileSide, type Listing } from './api';
import { useFileDrop } from './filedrop';
import { t } from './i18n';
import SftpTab from './sftp/SftpTab';
import { asFake } from './test/fakeApi';
import { renderUI, textRe } from './test/render';

const runtime = vi.hoisted(() => ({
  dropped: null as null | ((ev: { sender?: string; data: unknown }) => Promise<void>),
}));
vi.mock('@wailsio/runtime', () => ({
  Events: {
    On: vi.fn((name: string, cb: (ev: { sender?: string; data: unknown }) => Promise<void>) => {
      if (name === 'files:dropped') runtime.dropped = cb;
      return () => {};
    }),
  },
  Window: { Name: () => Promise.resolve('main'), IsFullscreen: () => Promise.resolve(false) },
  Clipboard: {},
  Browser: { OpenURL: () => {} },
}));
vi.mock('./api', async (orig) => {
  const actual = await orig<typeof import('./api')>();
  const { createFakeApi } = await import('./test/fakeApi');
  return { ...actual, api: createFakeApi(actual.api) };
});

const fake = asFake(api);

/** The element jsdom says is under the point of the drop (it has no layout). */
let underPoint: Element | null = null;
beforeEach(() => {
  underPoint = null;
  vi.stubGlobal('CSS', { escape: (s: string) => s.replace(/["\\]/g, '\\$&') });
  document.elementFromPoint = vi.fn(() => underPoint);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

/** Wails delivers the drop as the event's single argument, from the window that received it. */
const drop = (d: { paths: string[]; target?: string; x?: number; y?: number }, sender = 'main') =>
  act(async () => {
    await runtime.dropped?.({ sender, data: [d] });
  });

function Zones({ a, b }: { a?: (paths: string[], target: HTMLElement) => void; b?: (paths: string[], target: HTMLElement) => void }) {
  useFileDrop('zone-a', a);
  useFileDrop('zone-b', b);
  return (
    <>
      <div data-drop="zone-a" data-file-drop-target data-testid="zone-a">
        <div className="row" data-dir="1" data-testid="row-a">
          <span data-testid="label-a">folder</span>
        </div>
      </div>
      <div data-drop="zone-b" data-file-drop-target data-testid="zone-b" />
      <div data-testid="outside" />
    </>
  );
}

describe('useFileDrop routing', () => {
  it('gives the zone under the point the paths and the element there', async () => {
    const a = vi.fn();
    const b = vi.fn();
    render(<Zones a={a} b={b} />);
    expect(runtime.dropped).toBeTruthy();
    underPoint = screen.getByTestId('label-a');
    // The point wins over the zone named by the drop.
    await drop({ paths: ['/tmp/x.txt', '', '/tmp/y.txt'], target: 'zone-b', x: 10, y: 20 });
    expect(document.elementFromPoint).toHaveBeenCalledWith(10, 20);
    expect(a).toHaveBeenCalledWith(['/tmp/x.txt', '/tmp/y.txt'], screen.getByTestId('label-a'));
    expect(b).not.toHaveBeenCalled();
  });

  it('uses the zone named by the drop without a point, or when the point is outside every zone', async () => {
    const a = vi.fn();
    const b = vi.fn();
    render(<Zones a={a} b={b} />);
    await drop({ paths: ['/tmp/x.txt'], target: 'zone-b' });
    expect(b).toHaveBeenCalledWith(['/tmp/x.txt'], screen.getByTestId('zone-b'));
    underPoint = screen.getByTestId('outside');
    await drop({ paths: ['/tmp/y.txt'], target: 'zone-a', x: 1, y: 1 });
    expect(a).toHaveBeenCalledWith(['/tmp/y.txt'], screen.getByTestId('zone-a'));
  });

  it('ignores unknown zones, empty drops and the drops of other windows', async () => {
    const a = vi.fn();
    render(<Zones a={a} />);
    await drop({ paths: ['/tmp/x.txt'], target: 'nowhere' });
    // zone-b has no handler: nothing, not zone-a's.
    await drop({ paths: ['/tmp/x.txt'], target: 'zone-b' });
    await drop({ paths: ['', ''], target: 'zone-a' });
    await drop({ paths: ['/tmp/x.txt'], target: 'zone-a' }, 'detached-viewer');
    expect(a).not.toHaveBeenCalled();
    // A drop without sender (single window) is for this one.
    await act(async () => runtime.dropped?.({ data: [{ paths: ['/tmp/x.txt'], target: 'zone-a' }] }));
    expect(a).toHaveBeenCalledTimes(1);
  });

  it('forgets the handler when the component unmounts or drops it, and calls the latest one', async () => {
    const first = vi.fn();
    const latest = vi.fn();
    const { rerender, unmount } = render(<Zones a={first} />);
    rerender(<Zones a={latest} />);
    await drop({ paths: ['/tmp/x.txt'], target: 'zone-a' });
    expect(first).not.toHaveBeenCalled();
    expect(latest).toHaveBeenCalledTimes(1);

    rerender(<Zones a={undefined} />);
    await drop({ paths: ['/tmp/x.txt'], target: 'zone-a' });
    expect(latest).toHaveBeenCalledTimes(1);

    rerender(<Zones a={latest} />);
    unmount();
    render(<Zones />);
    await drop({ paths: ['/tmp/x.txt'], target: 'zone-a' });
    expect(latest).toHaveBeenCalledTimes(1);
  });
});

describe('SftpTab system file drops', () => {
  const TAB = 'sftp-9';
  const listings: Record<FileSide, Listing> = {
    local: { path: '/local', parent: '/', entries: [] },
    remote: {
      path: '/home',
      parent: '/',
      entries: [
        { name: 'sub', path: '/home/sub', dir: true, link: false, size: 0, mode: 'drwxr-xr-x', modTime: 0 },
        { name: 'x.txt', path: '/home/x.txt', dir: false, link: false, size: 1, mode: '-rw-r--r--', modTime: 0 },
      ],
    },
  };
  beforeEach(() => {
    fake.sftpClose.mockResolvedValue(undefined);
    fake.filesList.mockImplementation(async (_tab, side) => listings[side]);
    fake.filesTransfer.mockResolvedValue(undefined as never);
  });
  const remoteRow = (name: string) => within(document.querySelectorAll<HTMLElement>('.file-pane')[1]).getByText(name);

  it('uploads files dropped onto a remote folder row into that folder, onto the pane into the folder shown', async () => {
    fake.sftpOpen.mockResolvedValue({ remoteHome: '/home' } as Awaited<ReturnType<typeof api.sftpOpen>>);
    renderUI(<SftpTab tabId={TAB} connectionId="c1" title="srv01" active onStatus={() => {}} />);
    await act(async () => {});
    underPoint = remoteRow('sub');
    await drop({ paths: ['/Users/me/x.txt'], target: `sftp:${TAB}:remote`, x: 5, y: 5 });
    // The folder is not the one shown: no overwrite check there.
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(fake.filesTransfer).toHaveBeenCalledWith(TAB, 'upload', ['/Users/me/x.txt'], '/home/sub');

    // On a file row: the folder shown, where x.txt exists (asked first).
    underPoint = remoteRow('x.txt');
    await drop({ paths: ['/Users/me/x.txt'], target: `sftp:${TAB}:remote`, x: 5, y: 30 });
    const dialog = within(screen.getByRole('dialog'));
    expect(dialog.getByText(t('sftp.replace_files'))).toBeTruthy();
    await act(async () => dialog.getByRole('button', { name: t('sftp.replace') }).click());
    expect(fake.filesTransfer).toHaveBeenLastCalledWith(TAB, 'upload', ['/Users/me/x.txt'], '/home');
  });

  it('explains that the local pane takes no drop, and ignores drops before the session is open', async () => {
    fake.sftpOpen.mockReturnValue(new Promise(() => {}));
    renderUI(<SftpTab tabId={TAB} connectionId="c1" title="srv01" active onStatus={() => {}} />);
    await act(async () => {});
    await drop({ paths: ['/Users/me/x.txt'], target: `sftp:${TAB}:remote` });
    expect(fake.filesTransfer).not.toHaveBeenCalled();
    await drop({ paths: ['/Users/me/x.txt'], target: `sftp:${TAB}:local` });
    expect(screen.getByText(textRe(t('sftp.drop_files_onto_remote')))).toBeTruthy();
    expect(fake.filesTransfer).not.toHaveBeenCalled();
  });
});
