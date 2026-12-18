import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { Window } from '@wailsio/runtime';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AppState, TenantInfo } from '../api';
import { t } from '../i18n';
import Header from './Header';
import StatusBar from './StatusBar';
import { tokenText } from './tokens';
import { tr } from '../test/render';

vi.mock('@wailsio/runtime', () => ({ Window: { ToggleMaximise: vi.fn() } }));
afterEach(cleanup);

const inMin = (m: number) => new Date(Date.now() + m * 60_000).toISOString();
// The token (about 15 min) is renewed by the backend: only sessionExpired matters.
const tenant = (key: string, expiresAt: string, extra: Partial<TenantInfo> = {}): TenantInfo =>
  ({ key, username: 'jane@corp', subdomain: key, platformDomain: 'example.com', expiresAt, renewedAt: '', sessionExpired: false, ...extra }) as TenantInfo;
const state = (tenants: TenantInfo[]) => ({ username: 'jane@corp', tenants, version: 'v1.2.3', rdpEmbedded: true, freerdp: '' }) as unknown as AppState;

function header(tenants: TenantInfo[], extra: Partial<React.ComponentProps<typeof Header>> = {}) {
  const props = {
    state: state(tenants), isMac: false, loading: false,
    onNew: vi.fn(), onRefresh: vi.fn(), onSettings: vi.fn(), onAddTenant: vi.fn(), onSignOut: vi.fn(), onSignOutTenant: vi.fn(),
    ...extra,
  };
  render(<Header {...props} />);
  return props;
}

describe('Header', () => {
  it('keeps only the global actions, with accessible names', async () => {
    const p = header([tenant('acme', inMin(120))]);
    await userEvent.click(screen.getByRole('button', { name: t('common.refresh') }));
    await userEvent.click(screen.getByRole('button', { name: t('common.settings') }));
    await userEvent.click(screen.getByRole('button', { name: tr('app.new_entry') }));
    expect(p.onRefresh).toHaveBeenCalledOnce();
    expect(p.onSettings).toHaveBeenCalledOnce();
    expect(p.onNew).toHaveBeenCalledOnce();
    expect(screen.queryByRole('button', { name: t('common.open') })).toBeNull();
  });

  it('holds the tenant, its token and sign-out in the account menu (no MFA caching tokens)', async () => {
    const acme = tenant('acme', inMin(120));
    const p = header([acme]);
    await userEvent.click(screen.getByRole('button', { name: t('app.account') }));
    const menu = screen.getByRole('menu');
    expect(menu.textContent).toContain('acme.example.com');
    expect(menu.textContent).toContain(tokenText(acme));
    expect(menu.textContent).toContain(t('app.token_renewed_automatically'));
    // The MFA caching secrets moved to each connection's "PAM connection string" dialog.
    expect(menu.textContent).not.toContain(t('dialogs.mfa_caching_section'));
    await userEvent.click(screen.getByRole('menuitem', { name: t('app.sign_out') }));
    expect(p.onSignOut).toHaveBeenCalledOnce();
  });

  it('offers a sign-out per tenant, warning only about an expired session, when several are signed in', async () => {
    const p = header([tenant('acme', inMin(5)), tenant('beta', inMin(-1), { sessionExpired: true })]);
    await userEvent.click(screen.getByRole('button', { name: t('app.account') }));
    const acme = screen.getByRole('menuitem', { name: tr('app.sign_out_of_tenant', { tenant: 'acme.example.com' }) });
    expect(acme.textContent).toContain(t('app.token_renewed_automatically'));
    expect(acme.textContent).not.toContain('5');
    const beta = screen.getByRole('menuitem', { name: tr('app.sign_out_of_tenant', { tenant: 'beta.example.com' }) });
    expect(beta.textContent).toContain(t('app.pam_session_expired'));
    await userEvent.click(beta);
    expect(p.onSignOutTenant).toHaveBeenCalledWith('beta');
  });
});

describe('Header notifications', () => {
  it('toggles the history panel and shows the unread count', async () => {
    const onToggle = vi.fn();
    header([tenant('acme', inMin(120))], { notifications: { open: false, unread: 3, onToggle } });
    const bell = screen.getByRole('button', { name: t('notifications.button_unread', { n: 3 }) });
    expect(bell.getAttribute('aria-expanded')).toBe('false');
    expect(bell.querySelector('.notices-badge')!.textContent).toBe('3');
    await userEvent.click(bell);
    expect(onToggle).toHaveBeenCalledOnce();
  });

  it('shows no badge when everything is read, 99+ beyond 99', () => {
    header([tenant('acme', inMin(120))], { notifications: { open: true, unread: 0, onToggle: vi.fn() } });
    const bell = screen.getByRole('button', { name: t('notifications.title') });
    expect(bell.getAttribute('aria-expanded')).toBe('true');
    expect(bell.querySelector('.notices-badge')).toBeNull();
    cleanup();
    header([tenant('acme', inMin(120))], { notifications: { open: false, unread: 250, onToggle: vi.fn() } });
    expect(document.querySelector('.notices-badge')!.textContent).toBe('99+');
  });

  it('leaves room for the macOS window buttons', () => {
    header([tenant('acme', inMin(120))], { isMac: true });
    expect(document.querySelector('header')!.classList.contains('mac')).toBe(true);
  });

  it('maximises on a double-click only where it is the title bar (macOS)', () => {
    const toggle = vi.mocked(Window.ToggleMaximise);
    toggle.mockClear();
    header([tenant('acme', inMin(120))], { isMac: false });
    fireEvent.doubleClick(document.querySelector('header')!);
    expect(toggle).not.toHaveBeenCalled();
    cleanup();
    header([tenant('acme', inMin(120))], { isMac: true });
    fireEvent.doubleClick(document.querySelector('header')!);
    expect(toggle).toHaveBeenCalledOnce();
  });
});

describe('StatusBar', () => {
  const settings = { rdpClient: 'embedded' } as never;

  it('shows the sessions and the version, no token warning while the session lasts (even a few minutes before the token expiry)', () => {
    render(<StatusBar state={state([tenant('acme', inMin(3), { renewedAt: inMin(-12) })])} settings={settings} activeCount={2} />);
    expect(screen.getByText(t('app.active_session_s', { n: 2 }))).toBeTruthy();
    expect(screen.getByText('v1.2.3')).toBeTruthy();
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('warns only when a PAM session is over (its token could not be renewed)', () => {
    render(<StatusBar state={state([tenant('acme', inMin(10)), tenant('beta', inMin(-1), { sessionExpired: true })])} settings={settings} activeCount={0} />);
    const warnings = screen.getAllByRole('status').map((x) => x.textContent?.trim());
    expect(warnings).toEqual([t('app.tenant_pam_session_expired', { tenant: 'beta' })]);
  });
});
