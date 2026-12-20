import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Connection, PamNetwork } from '../api';
import { t } from '../i18n';
import { connectionMenu } from '../app/treeMenus';
import NetworkDialog, { NetworkValue } from './NetworkDialog';
import { plain } from '../testText';
import { tr } from '../test/render';

const mocks = vi.hoisted(() => ({
  listNetworks: vi.fn(),
  setNetworkOverride: vi.fn(),
  copy: vi.fn(),
}));
vi.mock('../api', async (orig) => ({ ...(await orig<typeof import('../api')>()), api: mocks }));

afterEach(cleanup);
beforeEach(() => {
  mocks.listNetworks.mockReset();
  mocks.setNetworkOverride.mockReset().mockResolvedValue(undefined);
});

const conn = (extra: Partial<Connection> = {}): Connection =>
  ({ id: 'pam:acme:a1', name: 'srv01', source: 'pam', tenant: 'acme', protocol: 'ssh', address: 'srv01.corp', networkName: '', networkSource: '', ...extra }) as Connection;

const networks: PamNetwork[] = [
  { id: 'n1', name: 'dmz', pools: ['pool-a'] },
  { id: 'n2', name: 'tf-demo', pools: [] },
];

describe('NetworkDialog', () => {
  it('lists the tenant networks and saves the chosen one, on this computer only', async () => {
    const user = userEvent.setup();
    mocks.listNetworks.mockResolvedValue(networks);
    const onSaved = vi.fn();
    render(<NetworkDialog conn={conn()} onClose={() => {}} onSaved={onSaved} />);
    const select = await screen.findByRole('combobox');
    expect(mocks.listNetworks).toHaveBeenCalledWith('acme');
    expect(screen.getByRole('option', { name: 'dmz (pool-a)' })).toBeTruthy();
    expect(screen.getByRole('option', { name: t('network.none') })).toBeTruthy();
    expect(screen.getByText(plain(t('network.local_only_hint')))).toBeTruthy();
    await user.selectOptions(select, 'tf-demo');
    await user.click(screen.getByRole('button', { name: t('dialogs.save') }));
    expect(mocks.setNetworkOverride).toHaveBeenCalledWith('pam:acme:a1', 'tf-demo');
    expect(onSaved).toHaveBeenCalledOnce();
  });

  it('clears the network with None', async () => {
    const user = userEvent.setup();
    mocks.listNetworks.mockResolvedValue(networks);
    render(<NetworkDialog conn={conn({ networkName: 'dmz', networkSource: 'override' })} onClose={() => {}} onSaved={() => {}} />);
    const select = (await screen.findByRole('combobox')) as HTMLSelectElement;
    expect(select.value).toBe('dmz');
    await user.selectOptions(select, '');
    await user.click(screen.getByRole('button', { name: t('dialogs.save') }));
    expect(mocks.setNetworkOverride).toHaveBeenCalledWith('pam:acme:a1', '');
  });

  it('falls back to free text when the platform refuses the list, and shows errors', async () => {
    const user = userEvent.setup();
    mocks.listNetworks.mockRejectedValue(new Error('HTTP 403'));
    mocks.setNetworkOverride.mockRejectedValueOnce(new Error('nom de réseau invalide')).mockResolvedValueOnce(undefined);
    const onSaved = vi.fn();
    // The tenant default is not the connection's choice: the field starts empty.
    render(<NetworkDialog conn={conn({ networkName: 'net-def', networkSource: 'default' })} onClose={() => {}} onSaved={onSaved} />);
    const input = await screen.findByRole('textbox');
    expect(screen.getByText(plain(t('network.list_unavailable')))).toBeTruthy();
    expect(screen.getByText(plain(t('network.default_applies', { network: 'net-def' })))).toBeTruthy();
    expect((input as HTMLInputElement).value).toBe('');
    await user.type(input, 'a b{Enter}');
    expect(await screen.findByText('nom de réseau invalide')).toBeTruthy();
    expect(onSaved).not.toHaveBeenCalled();
    await user.clear(input);
    await user.type(input, ' corp-net {Enter}');
    expect(mocks.setNetworkOverride).toHaveBeenLastCalledWith('pam:acme:a1', 'corp-net');
    expect(onSaved).toHaveBeenCalledOnce();
  });

  it('saves once when Enter is pressed twice before the first answer', async () => {
    mocks.listNetworks.mockRejectedValue(new Error('HTTP 403'));
    let finish = () => {};
    mocks.setNetworkOverride.mockReturnValue(new Promise<void>((r) => (finish = r)));
    const onSaved = vi.fn();
    render(<NetworkDialog conn={conn()} onClose={() => {}} onSaved={onSaved} />);
    const input = await screen.findByRole('textbox');
    fireEvent.change(input, { target: { value: 'corp-net' } });
    // Both key presses in one batch: the second one comes before any re-render.
    act(() => {
      fireEvent.keyDown(input, { key: 'Enter' });
      fireEvent.keyDown(input, { key: 'Enter' });
    });
    await act(async () => finish());
    expect(mocks.setNetworkOverride).toHaveBeenCalledTimes(1);
    expect(onSaved).toHaveBeenCalledOnce();
  });

  it('lets the user type a network missing from the list', async () => {
    const user = userEvent.setup();
    mocks.listNetworks.mockResolvedValue(networks);
    render(<NetworkDialog conn={conn()} onClose={() => {}} onSaved={() => {}} />);
    await user.selectOptions(await screen.findByRole('combobox'), t('network.other'));
    await user.type(screen.getByRole('textbox'), 'hidden-net');
    await user.click(screen.getByRole('button', { name: t('dialogs.save') }));
    expect(mocks.setNetworkOverride).toHaveBeenCalledWith('pam:acme:a1', 'hidden-net');
  });
});

describe('network of a connection', () => {
  it('shows the source; no edit for a portal network', async () => {
    const onEdit = vi.fn();
    render(<NetworkValue c={conn({ networkName: 'dmz', networkSource: 'override' })} onEdit={onEdit} />);
    expect(screen.getByText('dmz')).toBeTruthy();
    expect(screen.getByText(tr('network.from_override'))).toBeTruthy();
    await act(() => userEvent.click(screen.getByRole('button', { name: t('network.edit') })));
    expect(onEdit).toHaveBeenCalledOnce();
    cleanup();

    render(<NetworkValue c={conn({ networkName: 'dmz', networkSource: 'portal' })} onEdit={onEdit} />);
    expect(screen.getByText(tr('network.from_portal'))).toBeTruthy();
    expect(screen.queryByRole('button')).toBeNull();
    cleanup();

    render(<NetworkValue c={conn({ source: 'local', networkName: 'own', networkSource: 'portal' })} onEdit={onEdit} />);
    expect(screen.getByText(tr('network.from_entry'))).toBeTruthy();
    expect(screen.getByRole('button', { name: t('network.edit') })).toBeTruthy();
  });

  it('"Set network…" in the connection menu', () => {
    const actions = { connect: vi.fn(), sftp: vi.fn(), psql: vi.fn(), toggleFavorite: vi.fn(), info: vi.fn(), edit: vi.fn(), remove: vi.fn(), setNetwork: vi.fn() };
    const item = (c: Connection) => connectionMenu(c, actions).find((i) => i.label === t('network.set_network'));
    const free = conn();
    item(free)?.onClick?.();
    expect(actions.setNetwork).toHaveBeenCalledWith(free);
    expect(item(conn({ networkName: 'dmz', networkSource: 'portal' }))?.disabled).toBe(true);
    expect(item(conn({ protocol: 'oracle' }))).toBeUndefined();
  });
});
