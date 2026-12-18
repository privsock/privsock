import { act, cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useEffect } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ViewerInfo } from '../api';
import { AskProvider } from '../components/Ask';
import { ToastProvider } from '../components/Toasts';
import { t } from '../i18n';
import DbTab from './DbTab';
import DetachedDb from './DetachedDb';
import type { DbTabSnapshot } from './tab-state';
import { plain } from '../testText';

// The inner views are stubs: the tab's own logic (snapshot, detach,
// disconnect) is what is tested.
const flags = vi.hoisted(() => ({ dirty: false, running: false }));
vi.mock('./Explorer', () => ({
  default: (p: { handleRef: { current: unknown }; onOpenConsole: (db: string) => void; onOpenData: (db: string, s: string, t: string, k: string) => void }) => {
    p.handleRef.current = { refreshAll() {}, refreshRoles() {}, state: () => ({ expanded: ['db:shop'], selected: null, filter: '', showSystemSchemas: false, showSystemRoles: false }) };
    return (
      <div>
        <button onClick={() => p.onOpenConsole('shop')}>stub-console</button>
        <button onClick={() => p.onOpenData('shop', 'public', 'orders', 'table')}>stub-data</button>
      </div>
    );
  },
}));
vi.mock('./SqlConsole', () => ({
  default: (p: { consoleId: string; initialSql?: string; initialAutoCommit?: boolean; initialTx?: string; stateRef?: (g: (() => unknown) | null) => void }) => {
    useEffect(() => {
      p.stateRef?.(() => ({ sql: p.initialSql || '', autoCommit: p.initialAutoCommit ?? true, txStatus: p.initialTx ?? '', running: flags.running }));
      return () => p.stateRef?.(null);
    }, []);
    return <div data-testid="console">{`${p.consoleId}|${p.initialSql || ''}|${p.initialAutoCommit === false ? 'manual' : 'auto'}`}</div>;
  },
}));
vi.mock('./DataEditor', () => ({
  default: (p: { onDirty: (d: boolean) => void }) => {
    useEffect(() => p.onDirty(flags.dirty), []);
    return <div>stub-editor</div>;
  },
}));

const mocks = vi.hoisted(() => ({
  api: { dbTabStateSet: vi.fn(), dbTabStateGet: vi.fn(), sessionAttach: vi.fn(), dbOpenCLI: vi.fn(), settings: vi.fn(), on: vi.fn(() => () => {}) },
  dbapi: { target: vi.fn(), open: vi.fn(), info: vi.fn(), close: vi.fn(), closeConsole: vi.fn(), setService: vi.fn() },
}));
vi.mock('../api', async (orig) => ({ ...(await orig<typeof import('../api')>()), api: mocks.api }));
vi.mock('./dbapi', async (orig) => ({ ...(await orig<typeof import('./dbapi')>()), dbapi: mocks.dbapi }));

const server = { dialect: 'postgres' as const, version: '17.2', currentUser: 'alice', defaultDatabase: 'shop', superuser: false };
const snapshot = (extra: Partial<DbTabSnapshot> = {}): DbTabSnapshot => ({
  v: 1,
  connectionId: 'pam:acme:p1',
  tabs: [{ id: 'console:1', kind: 'console', consoleId: 'db-1-console-a1', n: 1, db: 'shop', initialSql: 'select 1', autoCommit: false, txStatus: 'transaction' }],
  current: 'console:1',
  selectedDb: 'shop',
  consoleCount: 1,
  width: 320,
  ...extra,
});
const footer = () => within(document.querySelector<HTMLElement>('.modal-footer')!);
const saved = () => JSON.parse(mocks.api.dbTabStateSet.mock.calls.at(-1)![1]) as DbTabSnapshot;

// jsdom has no CSS.escape (the inner tab bar scrolls the current tab into view).
if (!globalThis.CSS?.escape) vi.stubGlobal('CSS', { ...globalThis.CSS, escape: (s: string) => s.replace(/["\\]/g, '\\$&') });

Element.prototype.scrollIntoView ??= function () {};

beforeEach(() => {
  flags.dirty = false;
  flags.running = false;
  for (const g of [mocks.api, mocks.dbapi]) for (const m of Object.values(g)) m.mockReset();
  mocks.api.on.mockReturnValue(() => {});
  mocks.api.dbTabStateSet.mockResolvedValue(undefined);
  mocks.api.dbTabStateGet.mockResolvedValue('');
  mocks.api.settings.mockResolvedValue({ theme: 'dark' });
  mocks.dbapi.target.mockResolvedValue({ protocol: 'postgres', service: '' });
  mocks.dbapi.open.mockResolvedValue(server);
  mocks.dbapi.info.mockResolvedValue(server);
  mocks.dbapi.close.mockResolvedValue(undefined);
  mocks.dbapi.closeConsole.mockResolvedValue(undefined);
});
afterEach(cleanup);

const wrap = (ui: React.ReactNode) => (
  <ToastProvider>
    <AskProvider>{ui}</AskProvider>
  </ToastProvider>
);

describe('detached database window', () => {
  const info: ViewerInfo = { kind: 'db', sessionId: 'db-1', url: '', protocol: 'postgres', title: 'shop', width: 1000, height: 700 };

  it('rebuilds the tab from the snapshot on the same engine tab, then gives it back', async () => {
    mocks.api.dbTabStateGet.mockResolvedValue(JSON.stringify(snapshot()));
    render(wrap(<DetachedDb info={info} />));
    // The console with its text, its ID and its transaction mode.
    expect((await screen.findByTestId('console')).textContent).toBe('db-1-console-a1|select 1|manual');
    await act(async () => {});
    expect(mocks.dbapi.info).toHaveBeenCalledWith('db-1');
    expect(mocks.dbapi.open).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: t('rdp.reattach') }));
    expect(saved().tabs[0]).toMatchObject({ consoleId: 'db-1-console-a1', initialSql: 'select 1', txStatus: 'transaction' });
    expect(mocks.api.sessionAttach).toHaveBeenCalledWith('db-1');
    expect(mocks.dbapi.closeConsole).not.toHaveBeenCalled();
  });

  it('asks before disconnecting a console in a transaction; the main window disconnects', async () => {
    mocks.api.dbTabStateGet.mockResolvedValue(JSON.stringify(snapshot()));
    render(wrap(<DetachedDb info={info} />));
    await screen.findByTestId('console');
    await act(async () => {});
    await userEvent.click(screen.getByRole('button', { name: t('rdp.disconnect') }));
    expect(screen.getByText(plain(t('db.disconnect_pending_work')))).toBeTruthy();
    await userEvent.click(footer().getByRole('button', { name: t('rdp.disconnect') }));
    expect(saved().disconnect).toBe(true);
    expect(mocks.api.sessionAttach).toHaveBeenCalledWith('db-1');
    expect(mocks.dbapi.close).not.toHaveBeenCalled();
  });

  it('stays in the window, with the reason, when its snapshot cannot be saved', async () => {
    mocks.api.dbTabStateGet.mockResolvedValue(JSON.stringify(snapshot()));
    render(wrap(<DetachedDb info={info} />));
    await screen.findByTestId('console');
    await act(async () => {});
    mocks.api.dbTabStateSet.mockRejectedValue(new Error('state store full'));
    await userEvent.click(screen.getByRole('button', { name: t('rdp.reattach') }));
    expect(await screen.findByText('state store full')).toBeTruthy();
    expect(mocks.api.sessionAttach).not.toHaveBeenCalled();
  });

  it('says why the command-line client did not open in the main window', async () => {
    mocks.api.dbTabStateGet.mockResolvedValue(JSON.stringify(snapshot()));
    mocks.api.dbOpenCLI.mockRejectedValue(new Error('no main window'));
    render(wrap(<DetachedDb info={info} />));
    await screen.findByTestId('console');
    await act(async () => {});
    await userEvent.click(screen.getByRole('button', { name: t('db.open_cli_on', { cli: 'psql', db: 'shop' }) }));
    expect(await screen.findByText('no main window')).toBeTruthy();
  });

  it('shows the closed state when the engine tab is gone', async () => {
    mocks.api.dbTabStateGet.mockResolvedValue(JSON.stringify(snapshot()));
    mocks.dbapi.info.mockRejectedValue(new Error('gone'));
    render(wrap(<DetachedDb info={info} />));
    expect(await screen.findByText('gone')).toBeTruthy();
    expect(mocks.dbapi.open).not.toHaveBeenCalled();
  });
});

describe('database tab of the main window', () => {
  const props = { tabId: 'db-1', connectionId: 'pam:acme:p1', title: 'shop', active: true, onStatus: vi.fn(), onOpenPsql: vi.fn() };

  it('detaches through a snapshot, keeps the console connections, and restores the tab when it comes back', async () => {
    const onDetach = vi.fn().mockResolvedValue(true);
    const { rerender } = render(wrap(<DbTab {...props} onDetach={onDetach} onAttach={vi.fn()} />));
    await act(async () => {});
    await userEvent.click(screen.getByText('stub-console'));
    const consoleId = screen.getByTestId('console').textContent!.split('|')[0];
    await userEvent.click(screen.getByRole('button', { name: t('common.detach') }));
    expect(saved()).toMatchObject({ connectionId: 'pam:acme:p1', current: 'console:1', explorer: { expanded: ['db:shop'] } });
    expect(onDetach).toHaveBeenCalledOnce();
    rerender(wrap(<DbTab {...props} detached onDetach={onDetach} onAttach={vi.fn()} />));
    expect(screen.getByText(plain(t('rdp.session_displayed_in_separate')))).toBeTruthy();
    expect(screen.queryByTestId('console')).toBeNull();
    expect(mocks.dbapi.closeConsole).not.toHaveBeenCalled(); // handed to the other window

    // Back (the window closed): the last snapshot of the detached window.
    mocks.api.dbTabStateGet.mockResolvedValue(JSON.stringify(snapshot({ tabs: [{ id: 'console:1', kind: 'console', consoleId, n: 1, db: 'shop', initialSql: 'select 2' }] })));
    rerender(wrap(<DbTab {...props} detached={false} onDetach={onDetach} onAttach={vi.fn()} />));
    expect((await screen.findByTestId('console')).textContent).toBe(`${consoleId}|select 2|auto`);
    expect(mocks.dbapi.open).toHaveBeenCalledOnce(); // no new connection
    expect(mocks.api.dbTabStateSet).toHaveBeenLastCalledWith('db-1', '');
  });

  it('restores nothing when detached again before the snapshot came back', async () => {
    const { rerender } = render(wrap(<DbTab {...props} detached onAttach={vi.fn()} />));
    await act(async () => {});
    let give!: (v: string) => void;
    mocks.api.dbTabStateGet.mockReturnValue(new Promise<string>((r) => (give = r)));
    rerender(wrap(<DbTab {...props} detached={false} onAttach={vi.fn()} />));
    rerender(wrap(<DbTab {...props} detached onAttach={vi.fn()} />));
    await act(async () => give(JSON.stringify(snapshot())));
    // The snapshot stays for the next return; the detached notice stays.
    expect(mocks.api.dbTabStateSet).not.toHaveBeenCalledWith('db-1', '');
    expect(mocks.dbapi.info).not.toHaveBeenCalled();
    expect(screen.getByText(plain(t('rdp.session_displayed_in_separate')))).toBeTruthy();
  });

  it('registers its detach once, and unregisters through the latest callback', async () => {
    const first = vi.fn();
    const latest = vi.fn();
    const { rerender, unmount } = render(wrap(<DbTab {...props} registerDetach={first} />));
    await act(async () => {});
    rerender(wrap(<DbTab {...props} registerDetach={latest} />));
    expect(first).toHaveBeenCalledOnce();
    expect(first.mock.calls[0][0]).toBeTypeOf('function');
    unmount();
    expect(latest).toHaveBeenCalledWith(null);
    expect(first).toHaveBeenCalledOnce();
  });

  it('refuses to detach with unsaved data changes', async () => {
    flags.dirty = true;
    const onDetach = vi.fn().mockResolvedValue(true);
    render(wrap(<DbTab {...props} onDetach={onDetach} />));
    await act(async () => {});
    await userEvent.click(screen.getByText('stub-data'));
    await userEvent.click(screen.getByRole('button', { name: t('common.detach') }));
    expect(onDetach).not.toHaveBeenCalled();
    expect(screen.getByText(plain(t('db.detach_unsaved_changes')))).toBeTruthy();
  });

  it('disconnects: the engine tab closes, the inner tabs stay, Reconnect opens a new connection', async () => {
    render(wrap(<DbTab {...props} onDetach={vi.fn()} />));
    await act(async () => {});
    await userEvent.click(screen.getByText('stub-console'));
    await userEvent.click(screen.getByRole('button', { name: t('rdp.disconnect') }));
    // Nothing pending: no question.
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(mocks.dbapi.close).toHaveBeenCalledWith('db-1');
    expect(await screen.findByText(plain(t('db.database_connection_closed')))).toBeTruthy();
    expect(screen.getByTestId('console')).toBeTruthy();
    expect(props.onStatus).toHaveBeenLastCalledWith('db-1', 'closed');
  });

  it('asks before disconnecting a running query', async () => {
    flags.running = true;
    render(wrap(<DbTab {...props} onDetach={vi.fn()} />));
    await act(async () => {});
    await userEvent.click(screen.getByText('stub-console'));
    await userEvent.click(screen.getByRole('button', { name: t('rdp.disconnect') }));
    expect(screen.getByText(plain(t('db.disconnect_pending_work')))).toBeTruthy();
    await userEvent.click(footer().getByRole('button', { name: t('common.cancel') }));
    expect(mocks.dbapi.close).not.toHaveBeenCalled();
  });

  it('comes back closed when the detached window disconnected', async () => {
    const { rerender } = render(wrap(<DbTab {...props} detached onAttach={vi.fn()} />));
    await act(async () => {});
    mocks.api.dbTabStateGet.mockResolvedValue(JSON.stringify(snapshot({ disconnect: true })));
    rerender(wrap(<DbTab {...props} detached={false} onAttach={vi.fn()} />));
    expect(await screen.findByText(plain(t('db.database_connection_closed')))).toBeTruthy();
    expect(mocks.dbapi.close).toHaveBeenCalledWith('db-1');
    // The consoles are back, their transactions gone with the connection.
    expect(screen.getByTestId('console').textContent).toBe('db-1-console-a1|select 1|auto');
  });
});
