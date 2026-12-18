// The application shell as the user drives it, against the fake backend:
// sign in, the inventory in the tree, search and the favourites / recent
// filters, opening a connection of each protocol, closing a connected tab
// ("Don't ask again"), signing out (all tenants, or one) and the system tray.
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, type AppState, type AuthStep, type Connection, type ConnectionDetails, type ConnectResult, type Settings } from './api';
import App from './App';
import { connectStages } from './components/connectStages';
import { statusLabel } from './components/icons';
import { resetMachines } from './components/targetMachine';
import type { DbApi, Fake } from './test/fakeDbApi';
import { asFake, deferred } from './test/fakeApi';
import { eachLanguage, renderUI, resetNotices, tr } from './test/render';
import { language, t } from './i18n';
import { plain } from './testText';
import { resetPsmChoices } from './psm/psmComponent';

vi.mock('./api', async (orig) => {
  const actual = await orig<typeof import('./api')>();
  const { createFakeApi } = await import('./test/fakeApi');
  return { ...actual, api: createFakeApi(actual.api) };
});
const db = vi.hoisted(() => ({ fake: undefined as unknown as Fake<DbApi> }));
vi.mock('./db/dbapi', async (orig) => {
  const { makeFake } = await import('./test/fakeDbApi');
  db.fake = makeFake<DbApi>('dbapi');
  return { ...(await orig<typeof import('./db/dbapi')>()), dbapi: db.fake.api };
});
vi.mock('@wailsio/runtime', () => ({
  Window: { IsFullscreen: () => Promise.resolve(false), ToggleMaximise: () => {} },
  Events: { On: () => () => {} },
  Clipboard: {},
  Browser: { OpenURL: () => {} },
}));
// xterm needs a real layout: a fake terminal of 80 × 24.
vi.mock('@xterm/xterm', () => ({
  Terminal: class {
    cols = 80;
    rows = 24;
    options: Record<string, unknown> = {};
    open() {}
    loadAddon() {}
    focus() {}
    dispose() {}
    write() {}
    onData() {
      return { dispose() {} };
    }
    onResize() {
      return { dispose() {} };
    }
  },
}));
vi.mock('@xterm/addon-fit', () => ({ FitAddon: class { fit() {} } }));
vi.mock('@xterm/addon-web-links', () => ({ WebLinksAddon: class {} }));
vi.mock('./filedrop', () => ({ isFileDrag: () => false, useFileDrop: () => {} }));

const fake = asFake(api);

class FakeSocket {
  static OPEN = 1;
  readyState = 1;
  binaryType = '';
  onmessage: ((ev: { data: unknown }) => void) | null = null;
  onclose: (() => void) | null = null;
  send() {}
  close() {}
}

type Tenant = AppState['tenants'][number];
const tenant = (key: string): Tenant => ({ key, subdomain: key, username: 'jane', expiresAt: '', platformDomain: 'example.test' }) as Tenant;
const stateOf = (tenants: Tenant[], extra: Partial<AppState> = {}): AppState =>
  ({
    loggedIn: tenants.length > 0, tenants, username: 'jane', subdomain: tenants[0]?.key ?? '', platformDomain: 'example.test', expiresAt: '',
    version: 'v1', os: 'linux', freerdp: '', rdpEmbedded: true, language: 'en', ...extra,
  }) as AppState;
const baseSettings = {
  theme: 'dark', groupBy: 'none', rdpClient: 'embedded', rdpKeyboard: 'scancode', rdpKeyboardLayout: '', currentView: '', confirmCloseSession: true,
  lastUsername: '', tenantSubdomain: '', identityUrl: '', proxyMode: 'system', proxyUrl: '', terminalFontSize: 14, terminalFont: 'monospace',
} as unknown as Settings;

const conn = (id: string, name: string, protocol: Connection['protocol'], extra: Partial<Connection> = {}): Connection =>
  ({
    id, source: 'local', tenant: 'acme', assetId: '', service: '', name, protocol, address: `${name}.corp`, port: 0, targetUser: '', domain: '', networkName: '',
    accessMethod: '', platformId: '', platformType: '', osType: '', folder: '', description: '', favorite: false, lastUsed: '', requireReason: false,
    approvalStatus: '', ticketingSystems: [], approvalScope: '', networkSource: '', ...extra,
  }) as unknown as Connection;

const result = (r: Partial<ConnectResult>) => r as ConnectResult;

let settings: Settings;
beforeEach(() => {
  vi.stubGlobal('WebSocket', FakeSocket);
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
  vi.stubGlobal('CSS', { escape: (s: string) => s, supports: () => false });
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({} as unknown as CanvasRenderingContext2D);
  settings = { ...baseSettings };
  fake.settings.mockImplementation(async () => settings);
  fake.state.mockImplementation(async () => stateOf([tenant('acme')], { language: language() }));
  fake.listViews.mockResolvedValue([]);
  fake.sessions.mockResolvedValue([]);
  fake.setTray.mockResolvedValue(undefined);
  fake.keyboardInfo.mockResolvedValue({ detected: 0, layouts: [] });
  fake.rdpClose.mockResolvedValue(undefined);
  fake.sshClose.mockResolvedValue(undefined);
  fake.sshResize.mockResolvedValue(undefined);
  fake.sftpClose.mockResolvedValue(undefined);
  fake.psmClose.mockResolvedValue(undefined);
  fake.authCancel.mockResolvedValue(undefined);
  db.fake.reset({ close: vi.fn().mockResolvedValue(undefined), target: vi.fn().mockResolvedValue({ protocol: 'postgres', service: '' }) });
  resetPsmChoices();
  resetMachines();
  resetNotices();
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const renderApp = async () => {
  const r = renderUI(<App />);
  await act(async () => {});
  return r;
};
const sidebar = () => within(document.querySelector<HTMLElement>('.sidebar')!);
const row = (name: string) => sidebar().getByText(name).closest<HTMLElement>('[role="treeitem"]')!;
const tabBar = () => within(screen.getAllByRole('tablist')[0]);
const tab = (title: string) => tabBar().getByRole('tab', { name: new RegExp(title) });
const toasts = () => document.querySelector('.toasts')!.textContent ?? '';
const dialog = () => within(screen.getByRole('dialog'));
/** The confirming button of a confirmation (its footer's last button). */
const confirmButton = () => [...screen.getByRole('dialog').querySelectorAll<HTMLButtonElement>('.modal-footer button, footer button')].at(-1)!;

eachLanguage(['fr', 'en'], (l) => {

  describe('Signing in', () => {
    it('goes from the login screen to the inventory in the tree', async () => {
      fake.state.mockResolvedValueOnce(stateOf([], { language: l }));
      fake.authStart.mockResolvedValue({ kind: 'password', prompt: 'Password', mechanism: { id: 'up', name: 'up', label: 'Password' } } as AuthStep);
      fake.authAnswer.mockResolvedValue({ kind: 'done' } as AuthStep);
      fake.connections.mockResolvedValue([conn('l1', 'alpha', 'ssh'), conn('l2', 'bravo', 'rdp')]);
      const { user } = await renderApp();
      // Not signed in: no inventory asked.
      expect(fake.connections).not.toHaveBeenCalled();
      await user.type(screen.getByPlaceholderText(t('login.username_placeholder')), 'jane');
      await user.click(screen.getByRole('button', { name: tr('login.sign_in_2') }));
      await user.type(await waitFor(() => document.querySelector<HTMLInputElement>('input[type="password"]')!), 'pw{Enter}');
      expect(await sidebar().findByText('alpha')).toBeTruthy();
      expect(sidebar().getByText('bravo')).toBeTruthy();
      expect(fake.connections).toHaveBeenCalledWith(true);
      expect(toasts()).toContain(plain(t('app.connected_to_pam')));
    });
  });

  describe('Tree', () => {
    it('filters by search, favourites and recent connections', async () => {
      fake.connections.mockResolvedValue([
        conn('l1', 'alpha', 'ssh', { favorite: true }),
        conn('l2', 'bravo', 'rdp', { lastUsed: '2026-12-01T10:00:00Z' }),
        conn('l3', 'charlie', 'postgres'),
      ]);
      const { user } = await renderApp();
      const search = screen.getByRole('textbox', { name: t('app.search') });
      await user.type(search, 'brav');
      expect(sidebar().queryByText('alpha')).toBeNull();
      expect(sidebar().getByText('bravo')).toBeTruthy();
      // Escape clears the search.
      await user.keyboard('{Escape}');
      expect((search as HTMLInputElement).value).toBe('');
      expect(sidebar().getByText('alpha')).toBeTruthy();

      const favourites = screen.getByRole('button', { name: t('common.favourites') });
      await user.click(favourites);
      expect(favourites.getAttribute('aria-pressed')).toBe('true');
      expect(sidebar().getByText('alpha')).toBeTruthy();
      expect(sidebar().queryByText('bravo')).toBeNull();
      expect(sidebar().queryByText('charlie')).toBeNull();

      const recent = screen.getByRole('button', { name: t('common.recent') });
      await user.click(recent);
      expect(favourites.getAttribute('aria-pressed')).toBe('false');
      expect(sidebar().getByText('bravo')).toBeTruthy();
      expect(sidebar().queryByText('alpha')).toBeNull();
      // Pressing the active filter shows everything again.
      await user.click(recent);
      expect(sidebar().getByText('charlie')).toBeTruthy();
    });

    it('adds a connection to the favourites from its menu', async () => {
      fake.connections.mockResolvedValue([conn('l1', 'alpha', 'ssh'), conn('l2', 'bravo', 'ssh')]);
      fake.toggleFavorite.mockResolvedValue(true);
      const { user } = await renderApp();
      fireEvent.contextMenu(row('bravo'));
      await user.click(screen.getByRole('menuitem', { name: tr('app.add_to_favourites') }));
      expect(fake.toggleFavorite).toHaveBeenCalledWith('l2');
      await user.click(screen.getByRole('button', { name: t('common.favourites') }));
      expect(sidebar().getByText('bravo')).toBeTruthy();
      expect(sidebar().queryByText('alpha')).toBeNull();
    });
  });

  describe('Opening a connection', () => {
    it('remote desktop: a tab connecting at once, then the session', async () => {
      fake.connections.mockResolvedValue([conn('r1', 'winsrv', 'rdp')]);
      const open = deferred<ConnectResult>();
      fake.connect.mockReturnValueOnce(open.promise);
      const { user } = await renderApp();
      await user.dblClick(row('winsrv'));
      // No machine to choose for a local entry: the connection's address.
      await waitFor(() => expect(fake.connect).toHaveBeenCalledWith('r1', '', expect.any(Number), expect.any(Number), expect.any(Number)));
      await waitFor(() => expect(tab('winsrv')).toBeTruthy());
      await act(async () => open.resolve(result({ action: 'rdp-embedded', sessionId: 's1', url: 'ws://127.0.0.1/s1' })));
      expect(document.querySelector('[data-pane="s1"]')).toBeTruthy();
      // Recently used: listed in the recent connections.
      await user.click(screen.getByRole('button', { name: t('common.recent') }));
      expect(sidebar().getByText('winsrv')).toBeTruthy();
    });

    it('remote desktop answering at once: the session is kept, not closed as if its tab had been closed', async () => {
      fake.connections.mockResolvedValue([conn('r1', 'winsrv', 'rdp')]);
      fake.connect.mockResolvedValueOnce(result({ action: 'rdp-embedded', sessionId: 's2', url: 'ws://127.0.0.1/s2' }));
      const { user } = await renderApp();
      await user.dblClick(row('winsrv'));
      await waitFor(() => expect(document.querySelector('[data-pane="s2"]')).toBeTruthy());
      expect(fake.rdpClose).not.toHaveBeenCalled();
      await waitFor(() => expect(tab('winsrv')).toBeTruthy());
    });

    it('SSH: a terminal tab that starts the session and follows its stages', async () => {
      fake.connections.mockResolvedValue([conn('s1', 'linux1', 'ssh')]);
      fake.connect.mockResolvedValueOnce(result({ action: 'ssh-embedded', sessionId: 'ssh-1' }));
      const started = deferred<void>();
      fake.sshStart.mockReturnValueOnce(started.promise as never);
      const { user } = await renderApp();
      await user.dblClick(row('linux1'));
      await waitFor(() => expect(fake.sshStart).toHaveBeenCalledWith('ssh-1', 's1', 80, 24));
      const pane = within(document.querySelector<HTMLElement>('[data-pane="ssh-1"]')!);
      act(() => fake.$bus.emit('connect:stage', { tabId: 'ssh-1', stage: 'gateway' }));
      expect(connectStages.tab('ssh-1')?.stage).toBe('gateway');
      expect(pane.getAllByText(plain(t('connect.step_gateway')))[0]).toBeTruthy();
      await act(async () => {
        started.resolve();
        fake.$bus.emit('connect:stage', { tabId: 'ssh-1', stage: 'done' });
      });
      expect(tab('linux1').getAttribute('title')).toContain(statusText('connected'));
    });

    it('SFTP: the file transfer tab from the menu of an SSH target', async () => {
      fake.connections.mockResolvedValue([conn('s1', 'linux1', 'ssh')]);
      fake.filesList.mockResolvedValue({ path: '/home/jane', parent: '/home', entries: [] } as never);
      fake.sftpOpen.mockResolvedValue({ remoteHome: '/home/jane' } as never);
      const { user } = await renderApp();
      fireEvent.contextMenu(row('linux1'));
      await user.click(screen.getByRole('menuitem', { name: tr('app.file_transfer_sftp') }));
      const tabId = fake.sftpOpen.mock.calls[0]?.[0];
      expect(tabId).toMatch(/^sftp-/);
      expect(fake.sftpOpen).toHaveBeenCalledWith(tabId, 's1');
      await waitFor(() => expect(fake.filesList).toHaveBeenCalledWith(tabId, 'remote', '/home/jane'));
      await waitFor(() => expect(tab('linux1').getAttribute('title')).toContain(statusText('connected')));
    });

    it('database: the database tab opens the engine session', async () => {
      fake.connections.mockResolvedValue([conn('p1', 'pgprod', 'postgres')]);
      fake.connect.mockResolvedValueOnce(result({ action: 'db', sessionId: 'db-1' }));
      const opened = deferred<never>();
      db.fake.set({ open: vi.fn().mockReturnValue(opened.promise) });
      const { user } = await renderApp();
      await user.dblClick(row('pgprod'));
      await waitFor(() => expect(tab('pgprod')).toBeTruthy());
      await waitFor(() => expect(db.fake.api.open).toHaveBeenCalledWith('db-1', 'p1'));
      // The stepper of the tab: the stage reached, then a failure with Retry.
      act(() => fake.$bus.emit('connect:stage', { tabId: 'db-1', stage: 'gateway' }));
      await act(async () => opened.reject(new Error('proxy refused')));
      const pane = within(document.querySelector<HTMLElement>('[data-pane="db-1"]')!);
      expect(pane.getAllByText('proxy refused').length).toBeGreaterThan(0);
      expect(pane.getByRole('button', { name: tr('common.retry') })).toBeTruthy();
    });

    it('PSM: asks the component, the machine and the justification, then opens the PSM tab', async () => {
      const vaulted = conn('pam:acme:12_34', 'dc01', 'rdp', {
        source: 'pam', assetId: '12_34', accessMethod: 'vaulted', requireReason: true, targetUser: 'admin', psmComponents: ['PSM-RDP', 'PSM-RDP-LA'],
      } as Partial<Connection>);
      fake.connections.mockResolvedValue([vaulted]);
      fake.connectionDetails.mockResolvedValue({
        psmComponents: [{ id: 'PSM-RDP-LA', name: 'RDP local admin' }, { id: 'PSM-RDP', name: 'RDP' }],
        approvalScope: 'none', chooseMachine: true, remoteMachines: ['srv1.corp', 'srv2.corp'], remoteMachinesOnly: false,
      } as unknown as ConnectionDetails);
      fake.connectPSMTicket.mockResolvedValue(result({ action: 'psm-tab', url: '', window: true }));
      const { user } = await renderApp();
      fireEvent.contextMenu(row('dc01'));
      await user.click(screen.getByRole('menuitem', { name: tr('app.open_through_psm') }));
      // The vault's components, its default first.
      await user.click(await dialog().findByRole('radio', { name: /^RDP\b(?! local)/ }));
      await user.click(dialog().getByRole('button', { name: tr('common.open_session') }));
      // The machine to log on to (free text, the remote machines offered).
      const machine = await dialog().findByRole('textbox');
      expect((machine as HTMLInputElement).value).toBe('srv1.corp');
      await user.click(dialog().getByRole('button', { name: 'srv2.corp' }));
      await user.click(dialog().getByRole('button', { name: tr('common.open_session') }));
      // The justification.
      await user.type(await dialog().findByRole('textbox'), '  change CHG-1  ');
      await user.click(dialog().getByRole('button', { name: tr('common.open_session') }));
      await waitFor(() => expect(fake.connectPSMTicket).toHaveBeenCalled());
      const [tabId, id, reason, component, host, system, ticket] = fake.connectPSMTicket.mock.calls[0];
      expect([id, reason, component, host, system, ticket]).toEqual(['pam:acme:12_34', 'change CHG-1', 'PSM-RDP', 'srv2.corp', '', '']);
      expect(tabId).toMatch(/^psm-/);
      // Answered at once: the tab is not taken for one closed meanwhile.
      expect(fake.psmClose).not.toHaveBeenCalled();
      await waitFor(() => expect(tab('srv2.corp').getAttribute('title')).toContain(statusText('connected')));
    });
  });

  describe('Failures and cancellations', () => {
    it('a remote desktop that fails to open drops its tab and keeps the error with Retry in the detail', async () => {
      fake.connections.mockResolvedValue([conn('r1', 'winsrv', 'rdp')]);
      const open = deferred<ConnectResult>();
      fake.connect.mockReturnValueOnce(open.promise);
      const { user } = await renderApp();
      await user.dblClick(row('winsrv'));
      await waitFor(() => expect(tab('winsrv')).toBeTruthy());
      await act(async () => open.reject(new Error('no connector available')));
      expect(tabBar().queryByRole('tab', { name: /winsrv/ })).toBeNull();
      expect(toasts()).toContain('no connector available');
      // The detail of the connection (selected), its error and Retry.
      const home = within(document.querySelector<HTMLElement>('.dashboard-wrap')!);
      expect(home.getAllByText('no connector available').length).toBeGreaterThan(0);
      fake.connect.mockResolvedValueOnce(result({ action: 'rdp-embedded', sessionId: 's9', url: 'ws://127.0.0.1/s9' }));
      await user.click(home.getByRole('button', { name: tr('common.retry') }));
      expect(fake.connect).toHaveBeenCalledTimes(2);
      expect(document.querySelector('[data-pane="s9"]')).toBeTruthy();
    });

    it('a PSM-only account opens through PSM; canceling its justification opens nothing', async () => {
      const web = conn('pam:acme:7_8', 'intranet', 'psm', { source: 'pam', assetId: '7_8', accessMethod: 'vaulted', requireReason: true } as Partial<Connection>);
      fake.connections.mockResolvedValue([web]);
      fake.connectionDetails.mockResolvedValue({ psmComponents: [], approvalScope: 'none', chooseMachine: false, remoteMachines: [], remoteMachinesOnly: false } as unknown as ConnectionDetails);
      fake.connectPSM.mockResolvedValue(result({ action: 'psm-tab', url: '', window: true }));
      const { user } = await renderApp();
      await user.dblClick(row('intranet'));
      await user.click(await dialog().findByRole('button', { name: t('common.cancel') }));
      expect(fake.connect).not.toHaveBeenCalled();
      expect(fake.connectPSM).not.toHaveBeenCalled();
      expect(tabBar().queryByRole('tab', { name: /intranet/ })).toBeNull();
      // A blank justification is refused by the dialog itself.
      await user.dblClick(row('intranet'));
      await user.type(await dialog().findByRole('textbox'), '   ');
      expect((dialog().getByRole('button', { name: tr('common.open_session') }) as HTMLButtonElement).disabled).toBe(true);
      await user.clear(dialog().getByRole('textbox'));
      await user.type(dialog().getByRole('textbox'), 'audit{Enter}');
      await waitFor(() => expect(fake.connectPSM).toHaveBeenCalledWith(expect.stringMatching(/^psm-/), 'pam:acme:7_8', 'audit', ''));
    });

    it('adds a tenant from the account menu: its machines join the tree', async () => {
      fake.connections.mockResolvedValue([conn('pam:acme:1', 'alpha', 'ssh')]);
      fake.authStart.mockResolvedValue({ kind: 'done' } as AuthStep);
      const { user } = await renderApp();
      await user.click(screen.getByRole('button', { name: t('app.account') }));
      await user.click(screen.getByRole('menuitem', { name: t('app.add_tenant') }));
      await user.type(dialog().getByPlaceholderText(t('login.username_placeholder')), 'bob@beta');
      fake.state.mockResolvedValue(stateOf([tenant('acme'), tenant('beta')], { language: l }));
      fake.connections.mockResolvedValue([conn('pam:acme:1', 'alpha', 'ssh', { tenant: 'acme' }), conn('pam:beta:1', 'bravo', 'ssh', { tenant: 'beta' })]);
      await user.click(dialog().getByRole('button', { name: tr('login.sign_in_2') }));
      expect(await sidebar().findByText('bravo')).toBeTruthy();
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(fake.connections).toHaveBeenLastCalledWith(true);
    });
  });

  describe('Closing tabs and signing out', () => {
    it('asks before closing a connected tab; "Don\'t ask again" is saved and applies', async () => {
      fake.connections.mockResolvedValue([conn('s1', 'linux1', 'ssh'), conn('s2', 'linux2', 'ssh')]);
      fake.connect.mockResolvedValueOnce(result({ action: 'ssh-embedded', sessionId: 'a' })).mockResolvedValueOnce(result({ action: 'ssh-embedded', sessionId: 'b' }));
      fake.sshStart.mockResolvedValue(undefined as never);
      fake.setConfirmCloseSession.mockImplementation(async (v: boolean) => {
        settings = { ...settings, confirmCloseSession: v };
        fake.$bus.emit('settings:changed');
      });
      const { user } = await renderApp();
      await user.dblClick(row('linux1'));
      await waitFor(() => expect(tab('linux1')).toBeTruthy());
      await user.dblClick(row('linux2'));
      await waitFor(() => expect(tab('linux2').getAttribute('title')).toContain(statusText('connected')));
      expect(tab('linux1').getAttribute('title')).toContain(statusText('connected'));
      const close = (title: string) => user.click(within(tab(title)).getByRole('button', { name: t('common.close') }));

      await close('linux1');
      expect(dialog().getByText(plain(t('app.close_session_message', { name: 'linux1' })))).toBeTruthy();
      await user.click(dialog().getByRole('button', { name: t('common.cancel') }));
      await waitFor(() => expect(tab('linux1')).toBeTruthy());
      expect(fake.sshClose).not.toHaveBeenCalledWith('a');

      await close('linux1');
      await user.click(dialog().getByRole('checkbox', { name: plain(t('app.dont_ask_again')) }));
      await user.click(confirmButton());
      expect(fake.setConfirmCloseSession).toHaveBeenCalledWith(false);
      expect(tabBar().queryByRole('tab', { name: /linux1/ })).toBeNull();
      expect(fake.sshClose).toHaveBeenCalledWith('a');

      // Turned off: the next connected tab closes without asking.
      await close('linux2');
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(tabBar().queryByRole('tab', { name: /linux2/ })).toBeNull();
    });

    it('signing out asks first, closes every tab and shows the login screen', async () => {
      fake.connections.mockResolvedValue([conn('s1', 'linux1', 'ssh'), conn('r1', 'winsrv', 'rdp')]);
      fake.connect
        .mockResolvedValueOnce(result({ action: 'ssh-embedded', sessionId: 'a' }))
        .mockResolvedValueOnce(result({ action: 'rdp-embedded', sessionId: 'r', url: 'ws://127.0.0.1/r' }));
      fake.sshStart.mockResolvedValue(undefined as never);
      fake.logout.mockResolvedValue(undefined);
      const { user } = await renderApp();
      await user.dblClick(row('linux1'));
      await user.dblClick(row('winsrv'));
      await waitFor(() => expect(tabBar().getAllByRole('tab')).toHaveLength(3));
      await user.click(screen.getByRole('button', { name: t('app.account') }));
      await user.click(screen.getByRole('menuitem', { name: t('app.sign_out') }));
      expect(dialog().getByText(plain(t('app.sign_out_closes_sessions', { n: 2 })))).toBeTruthy();
      fake.state.mockResolvedValue(stateOf([], { language: l }));
      await user.click(dialog().getByRole('button', { name: t('app.sign_out') }));
      expect(fake.logout).toHaveBeenCalledTimes(1);
      expect(await screen.findByRole('button', { name: tr('login.sign_in_2') })).toBeTruthy();
      // The sessions' components unmounted: their sessions are closed.
      expect(fake.sshClose).toHaveBeenCalledWith('a');
      expect(fake.setTray).toHaveBeenLastCalledWith({ sessions: [], favorites: [] });
    });

    it("signing out of one tenant closes only that tenant's tabs", async () => {
      fake.state.mockResolvedValue(stateOf([tenant('acme'), tenant('beta')], { language: l }));
      fake.connections.mockResolvedValue([conn('pam:acme:1', 'alpha', 'ssh', { tenant: 'acme' }), conn('pam:beta:1', 'bravo', 'ssh', { tenant: 'beta' })]);
      fake.connect.mockResolvedValueOnce(result({ action: 'ssh-embedded', sessionId: 'a' })).mockResolvedValueOnce(result({ action: 'ssh-embedded', sessionId: 'b' }));
      fake.sshStart.mockResolvedValue(undefined as never);
      fake.logoutTenant.mockResolvedValue(undefined);
      const { user } = await renderApp();
      await user.dblClick(row('alpha'));
      await user.dblClick(row('bravo'));
      await waitFor(() => expect(tabBar().getAllByRole('tab')).toHaveLength(3));
      await user.click(screen.getByRole('button', { name: t('app.account') }));
      fake.state.mockResolvedValue(stateOf([tenant('acme')], { language: l }));
      fake.connections.mockResolvedValue([conn('pam:acme:1', 'alpha', 'ssh', { tenant: 'acme' })]);
      await user.click(screen.getByRole('menuitem', { name: tr('app.sign_out_of_tenant', { tenant: 'beta.example.test' }) }));
      expect(dialog().getByText(plain(t('app.sign_out_closes_sessions', { n: 1 })))).toBeTruthy();
      await user.click(dialog().getByRole('button', { name: t('app.sign_out') }));
      expect(fake.logoutTenant).toHaveBeenCalledWith('beta');
      await waitFor(() => expect(sidebar().queryByText('bravo')).toBeNull());
      await waitFor(() => expect(tab('alpha')).toBeTruthy());
      expect(tabBar().queryByRole('tab', { name: /bravo/ })).toBeNull();
      expect(fake.sshClose).toHaveBeenCalledWith('b');
      expect(fake.sshClose).not.toHaveBeenCalledWith('a');
    });
  });
});

describe('System tray', () => {
  it('lists the tabs and at most 15 favourites by name, opens a favourite and shows a tab', async () => {
    const favs = Array.from({ length: 17 }, (_, i) => conn(`f${i}`, `fav${String(i).padStart(2, '0')}`, 'ssh', { favorite: true }));
    fake.connections.mockResolvedValue([conn('s1', 'linux1', 'ssh'), ...favs.reverse()]);
    fake.connect.mockResolvedValue(result({ action: 'ssh-embedded', sessionId: 'a' }));
    fake.sshStart.mockResolvedValue(undefined as never);
    await renderApp();
    await waitFor(() => expect(fake.setTray).toHaveBeenLastCalledWith(expect.objectContaining({ sessions: [] })));
    const tray = fake.setTray.mock.lastCall![0];
    expect(tray.favorites).toHaveLength(15);
    expect(tray.favorites[0]).toEqual({ id: 'f0', label: 'fav00' });
    expect(tray.favorites[14]).toEqual({ id: 'f14', label: 'fav14' });

    await act(async () => fake.$bus.emit('tray:connect', 'f3'));
    await waitFor(() => expect(fake.connect).toHaveBeenCalledWith('f3', '', expect.any(Number), expect.any(Number), expect.any(Number)));
    await waitFor(() => expect(fake.setTray.mock.lastCall![0].sessions).toEqual([{ id: 'a', label: 'fav03' }]));
    // An unknown connection (gone from the inventory) is ignored.
    await act(async () => fake.$bus.emit('tray:connect', 'nope'));
    expect(fake.connect).toHaveBeenCalledTimes(1);

    // Back to the dashboard, then the tray shows the tab again.
    await act(async () => fireEvent.click(tabBar().getByRole('tab', { name: new RegExp(t('app.dashboard')) })));
    expect(tab('fav03').getAttribute('aria-selected')).toBe('false');
    await act(async () => fake.$bus.emit('tray:activate', 'a'));
    expect(tab('fav03').getAttribute('aria-selected')).toBe('true');
  });

  it('brings a detached tab window forward, or shows the tab when its window is gone', async () => {
    fake.connections.mockResolvedValue([conn('s1', 'linux1', 'ssh')]);
    fake.connect.mockResolvedValue(result({ action: 'ssh-embedded', sessionId: 'a' }));
    fake.sshStart.mockResolvedValue(undefined as never);
    fake.sessionDetach.mockResolvedValue(undefined);
    const { user } = await renderApp();
    await user.dblClick(row('linux1'));
    const detach = (await screen.findByRole('button', { name: t('common.detach') })) as HTMLButtonElement;
    await waitFor(() => expect(detach.disabled).toBe(false));
    await user.click(detach);
    expect(fake.sessionDetach).toHaveBeenCalledWith('ssh', 'a', 'linux1', 'ssh', expect.any(Number), expect.any(Number));
    await waitFor(() => expect(fake.setTray.mock.lastCall![0].sessions).toEqual([{ id: 'a', label: t('app.tray_detached', { name: 'linux1' }) }]));
    await act(async () => fireEvent.click(tabBar().getByRole('tab', { name: new RegExp(t('app.dashboard')) })));
    fake.focusDetached.mockResolvedValueOnce(true);
    await act(async () => fake.$bus.emit('tray:activate', 'a'));
    expect(fake.focusDetached).toHaveBeenCalledWith('a');
    expect(tab('linux1').getAttribute('aria-selected')).toBe('false');
    fake.focusDetached.mockResolvedValueOnce(false);
    await act(async () => fake.$bus.emit('tray:activate', 'a'));
    expect(tab('linux1').getAttribute('aria-selected')).toBe('true');
  });
});

/** The status part of a tab's title. */
function statusText(s: string) {
  return statusLabel(s);
}
