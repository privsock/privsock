// App with a fake backend: the inventory requests answered out of order, the
// connections being opened, a remote desktop reconnecting.
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, type AppState, type Connection, type Settings } from './api';
import App from './App';
import { AskProvider } from './components/Ask';
import { connectStages } from './components/connectStages';
import { ToastProvider } from './components/Toasts';
import { t } from './i18n';
import { asFake, deferred } from './test/fakeApi';
import { tr } from './test/render';

vi.mock('./api', async (orig) => {
  const actual = await orig<typeof import('./api')>();
  const { createFakeApi } = await import('./test/fakeApi');
  return { ...actual, api: createFakeApi(actual.api) };
});
vi.mock('@wailsio/runtime', () => ({
  Window: { IsFullscreen: () => Promise.resolve(false), ToggleMaximise: () => {} },
  Events: { On: () => () => {} },
  Clipboard: {},
  Browser: { OpenURL: () => {} },
}));
// The terminal is not used here (xterm needs a real layout).
vi.mock('@xterm/xterm', () => ({ Terminal: class {} }));
vi.mock('@xterm/addon-fit', () => ({ FitAddon: class {} }));
vi.mock('@xterm/addon-web-links', () => ({ WebLinksAddon: class {} }));
vi.mock('./filedrop', () => ({ isFileDrag: () => false, useFileDrop: () => {} }));

const fake = asFake(api);

class FakeSocket {
  static OPEN = 1;
  static last: FakeSocket | null = null;
  readyState = 1;
  binaryType = '';
  onmessage: ((ev: { data: unknown }) => void) | null = null;
  onclose: (() => void) | null = null;
  constructor() {
    FakeSocket.last = this;
  }
  send() {}
  close() {}
}

const state: AppState = {
  loggedIn: true,
  tenants: [{ key: 'acme', subdomain: 'acme', username: 'jane', expiresAt: '', platformDomain: 'example.test' } as AppState['tenants'][number]],
  username: 'jane',
  subdomain: 'acme',
  platformDomain: 'example.test',
  expiresAt: '',
  version: 'v1',
  os: 'linux',
  freerdp: '',
  rdpEmbedded: true,
  language: 'en',
} as AppState;
const settings = { theme: 'dark', groupBy: 'none', rdpClient: 'embedded', rdpKeyboard: 'scancode', rdpKeyboardLayout: '', currentView: '' } as unknown as Settings;

const conn = (id: string, name: string, protocol: Connection['protocol'] = 'ssh'): Connection =>
  ({
    id, source: 'local', tenant: 'acme', assetId: '', service: '', name, protocol, address: `${name}.corp`, port: 0, targetUser: '', domain: '', networkName: '',
    accessMethod: '', platformId: '', platformType: '', osType: '', folder: '', description: '', favorite: false, lastUsed: '', requireReason: false,
    approvalStatus: '', ticketingSystems: [], approvalScope: '', networkSource: '',
  }) as unknown as Connection;

beforeEach(() => {
  vi.stubGlobal('WebSocket', FakeSocket);
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
  vi.stubGlobal('CSS', { escape: (s: string) => s, supports: () => false });
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({} as unknown as CanvasRenderingContext2D);
  fake.settings.mockResolvedValue(settings);
  fake.state.mockResolvedValue(state);
  fake.listViews.mockResolvedValue([]);
  fake.sessions.mockResolvedValue([]);
  fake.setTray.mockResolvedValue(undefined);
  fake.keyboardInfo.mockResolvedValue({ detected: 0, layouts: [] });
  fake.rdpClose.mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const renderApp = async () => {
  render(
    <ToastProvider>
      <AskProvider>
        <App />
      </AskProvider>
    </ToastProvider>,
  );
  await act(async () => {});
};
const tree = () => within(document.querySelector<HTMLElement>('.sidebar')!);
const banner = () => document.querySelector('.tree-banner');
const refresh = () => act(async () => fireEvent.click(screen.getByRole('button', { name: t('common.refresh') })));

describe('App inventory', () => {
  it('keeps the tree when the refresh and its fallback both fail', async () => {
    fake.connections.mockResolvedValue([conn('l1', 'alpha')]);
    await renderApp();
    expect(tree().getByText('alpha')).toBeTruthy();

    fake.connections.mockRejectedValue(new Error('portal unreachable'));
    await refresh();
    expect(banner()?.textContent).toContain('portal unreachable');
    expect(tree().getByText('alpha')).toBeTruthy();
  });

  it('does not let an older answer clear the error of a newer request', async () => {
    fake.connections.mockResolvedValue([conn('l1', 'alpha')]);
    await renderApp();
    const slow = deferred<Connection[]>();
    fake.connections.mockReturnValueOnce(slow.promise);
    await refresh();
    // A newer refresh fails (its fallback answers).
    fake.connections.mockRejectedValueOnce(new Error('portal unreachable')).mockResolvedValueOnce([conn('l1', 'alpha')]);
    await refresh();
    expect(banner()?.textContent).toContain('portal unreachable');
    await act(async () => slow.resolve([conn('l1', 'alpha'), conn('l2', 'old')]));
    expect(banner()?.textContent).toContain('portal unreachable');
    expect(tree().queryByText('old')).toBeNull();
  });

  it('does not let the fallback list replace a newer one', async () => {
    fake.connections.mockResolvedValue([conn('l1', 'alpha')]);
    await renderApp();
    const fallback = deferred<Connection[]>();
    fake.connections.mockRejectedValueOnce(new Error('portal unreachable')).mockReturnValueOnce(fallback.promise);
    await refresh();
    // Meanwhile the backend publishes a newer list.
    fake.connections.mockResolvedValueOnce([conn('l1', 'alpha'), conn('l3', 'newer')]);
    await act(async () => fake.$bus.emit('connections:updated'));
    expect(tree().getByText('newer')).toBeTruthy();
    await act(async () => fallback.resolve([conn('l1', 'alpha')]));
    expect(tree().getByText('newer')).toBeTruthy();
  });
});

describe('App connections being opened', () => {
  it('keeps the spinner until every attempt on the connection ended', async () => {
    fake.connections.mockResolvedValue([conn('l1', 'alpha')]);
    await renderApp();
    const first = deferred<Awaited<ReturnType<typeof api.connect>>>();
    const second = deferred<Awaited<ReturnType<typeof api.connect>>>();
    fake.connect.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    const row = () => tree().getByText('alpha').closest<HTMLElement>('[role="treeitem"]')!;
    await act(async () => fireEvent.doubleClick(row()));
    await act(async () => fireEvent.doubleClick(row()));
    expect(fake.connect).toHaveBeenCalledTimes(2);
    const busy = () => row().querySelector('.tree-busy');
    expect(busy()).toBeTruthy();
    await act(async () => first.resolve({ action: 'ssh-external' } as Awaited<ReturnType<typeof api.connect>>));
    expect(busy()).toBeTruthy();
    await act(async () => second.resolve({ action: 'ssh-external' } as Awaited<ReturnType<typeof api.connect>>));
    expect(busy()).toBeNull();
  });
});

describe('App remote desktop reconnection', () => {
  it('shows the failed step on the tab when Reconnect fails', async () => {
    fake.connections.mockResolvedValue([conn('r1', 'winsrv', 'rdp')]);
    await renderApp();
    fake.connect.mockResolvedValueOnce({ action: 'rdp-embedded', sessionId: 's1', url: 'ws://127.0.0.1/s1' } as Awaited<ReturnType<typeof api.connect>>);
    await act(async () => fireEvent.doubleClick(tree().getByText('winsrv')));
    expect(FakeSocket.last).toBeTruthy();
    // The session ends; Reconnect fails before any connection step.
    await act(async () => FakeSocket.last!.onmessage?.({ data: JSON.stringify({ t: 'state', s: 'closed', msg: '' }) }));
    fake.connect.mockRejectedValueOnce(new Error('token refused'));
    await act(async () => fireEvent.click(screen.getByRole('button', { name: tr('common.reconnect') })));
    expect(fake.rdpClose).toHaveBeenCalledWith('s1');
    expect(connectStages.tab('s1')?.error).toBe('token refused');
    // The error card of the tab, not the plain closed banner.
    expect(document.querySelector('.rdp-banner')).toBeNull();
    expect(within(document.querySelector<HTMLElement>('.rdp-tab')!).getAllByText('token refused').length).toBeGreaterThan(0);
  });
});
