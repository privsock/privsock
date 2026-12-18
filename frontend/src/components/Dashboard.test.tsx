import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Connection } from '../api';
import { t } from '../i18n';
import Dashboard from './Dashboard';
import { shortcutLabel } from '../shortcuts';

afterEach(cleanup);

const conn = (id: string, extra: Partial<Connection> = {}): Connection =>
  ({ id, name: id, source: 'pam', protocol: 'ssh', address: `${id}.corp`, port: 0, targetUser: '', domain: '', favorite: false, lastUsed: '', description: '', networkName: '', ...extra }) as Connection;

function dashboard(extra: Partial<React.ComponentProps<typeof Dashboard>> = {}) {
  const props = {
    connections: [], selectedConn: null, selectedFolder: null, sessions: [], tabs: [], connecting: new Set<string>(), errors: {},
    onConnect: vi.fn(), menuFor: vi.fn(() => [{ label: 'SFTP', onClick: vi.fn() }]), onRowMenu: vi.fn(), onSelect: vi.fn(), onDismissError: vi.fn(),
    onKill: vi.fn(), onFocusTab: vi.fn(), onCloseTab: vi.fn(), onNewEntry: vi.fn(), onFocusSearch: vi.fn(),
    ...extra,
  };
  render(<Dashboard {...props} />);
  return props;
}

describe('Dashboard home', () => {
  it('shows an empty state with search, new entry and the shortcuts', async () => {
    const p = dashboard();
    await userEvent.click(screen.getByRole('button', { name: new RegExp(t('dashboard.search_machines')) }));
    await userEvent.click(screen.getByRole('button', { name: new RegExp(t('app.new_entry')) }));
    expect(p.onFocusSearch).toHaveBeenCalledOnce();
    expect(p.onNewEntry).toHaveBeenCalledOnce();
    expect(screen.getByText(shortcutLabel('Mod+F'))).toBeTruthy();
  });

  it('lists favourites and recent connections; a click opens one', async () => {
    const fav = conn('fav1', { favorite: true });
    const recent = conn('rec1', { lastUsed: new Date().toISOString() });
    const p = dashboard({ connections: [fav, recent, conn('other')] });
    expect(screen.queryByText('other')).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: /rec1/ }));
    expect(p.onConnect).toHaveBeenCalledWith(recent);
  });

  it('opens the session tab from the active sessions, and asks the app to close it', async () => {
    const tab = { kind: 'ssh' as const, tabId: 'ssh-1', connectionId: 'c', title: 'srv', status: 'connected', tenant: '' };
    const p = dashboard({ tabs: [tab] });
    await userEvent.click(screen.getByRole('button', { name: /srv/ }));
    expect(p.onFocusTab).toHaveBeenCalledWith('ssh-1');
    await userEvent.click(screen.getByRole('button', { name: t('common.close') }));
    expect(p.onCloseTab).toHaveBeenCalledWith('ssh-1');
  });
});

describe('Connection detail', () => {
  it('has one Open button and the other actions in the "⋯" menu', async () => {
    const c = conn('srv01');
    const p = dashboard({ selectedConn: c, connections: [c] });
    await userEvent.click(screen.getByRole('button', { name: new RegExp(`^\\s*${t('common.open')}$`) }));
    expect(p.onConnect).toHaveBeenCalledWith(c);
    await userEvent.click(screen.getByRole('button', { name: t('dashboard.more_actions') }));
    expect(p.menuFor).toHaveBeenCalledWith(c);
    expect(screen.getByRole('menuitem', { name: 'SFTP' })).toBeTruthy();
  });

  it('leaves out empty properties', () => {
    const c = conn('srv01', { domain: '', networkName: 'net-a' });
    dashboard({ selectedConn: c, connections: [c] });
    expect(screen.queryByText(t('common.domain'))).toBeNull();
    expect(screen.getByText('net-a')).toBeTruthy();
  });

  it('shows the progress, then a persistent error with Retry', async () => {
    const c = conn('srv01');
    const busy = dashboard({ selectedConn: c, connections: [c], connecting: new Set(['srv01']) });
    expect((screen.getByRole('button', { name: new RegExp(t('dashboard.connecting')) }) as HTMLButtonElement).disabled).toBe(true);
    expect(busy.onConnect).not.toHaveBeenCalled();
    cleanup();

    const p = dashboard({ selectedConn: c, connections: [c], errors: { srv01: 'gateway refused' } });
    expect(screen.getByRole('alert').textContent).toContain('gateway refused');
    await userEvent.click(screen.getByRole('button', { name: new RegExp(t('common.retry')) }));
    expect(p.onConnect).toHaveBeenCalledWith(c);
    await userEvent.click(screen.getByRole('button', { name: t('common.close') }));
    expect(p.onDismissError).toHaveBeenCalledWith('srv01');
  });
});
