import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AppState, TenantInfo } from '../api';
import { t } from '../i18n';
import Header from './Header';
import StatusBar from './StatusBar';
import { tokenText } from './tokens';

vi.mock('@wailsio/runtime', () => ({ Window: { ToggleMaximise: vi.fn() } }));
afterEach(cleanup);

const inMin = (m: number) => new Date(Date.now() + m * 60_000).toISOString();
const tenant = (key: string, expiresAt: string): TenantInfo => ({ key, username: 'jane@corp', subdomain: key, platformDomain: 'example.com', expiresAt }) as TenantInfo;
const state = (tenants: TenantInfo[]) => ({ username: 'jane@corp', tenants, version: 'v1.2.3', rdpEmbedded: true, freerdp: '' }) as unknown as AppState;

function header(tenants: TenantInfo[], extra: Partial<React.ComponentProps<typeof Header>> = {}) {
  const props = {
    state: state(tenants), isMac: false, loading: false, mod: 'Ctrl+',
    onNew: vi.fn(), onRefresh: vi.fn(), onSettings: vi.fn(), onMfa: vi.fn(), onAddTenant: vi.fn(), onSignOut: vi.fn(), onSignOutTenant: vi.fn(),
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
    await userEvent.click(screen.getByRole('button', { name: new RegExp(t('app.new_entry')) }));
    expect(p.onRefresh).toHaveBeenCalledOnce();
    expect(p.onSettings).toHaveBeenCalledOnce();
    expect(p.onNew).toHaveBeenCalledOnce();
    expect(screen.queryByRole('button', { name: t('common.open') })).toBeNull();
  });

  it('holds the tenant, its token, MFA tokens and sign-out in the account menu', async () => {
    const acme = tenant('acme', inMin(120));
    const p = header([acme]);
    await userEvent.click(screen.getByRole('button', { name: t('app.account') }));
    const menu = screen.getByRole('menu');
    expect(menu.textContent).toContain('acme.example.com');
    expect(menu.textContent).toContain(tokenText(acme, Date.now()));
    await userEvent.click(screen.getByRole('menuitem', { name: t('dialogs.pam_mfa_caching_tokens') }));
    expect(p.onMfa).toHaveBeenCalledOnce();
    await userEvent.click(screen.getByRole('button', { name: t('app.account') }));
    await userEvent.click(screen.getByRole('menuitem', { name: t('app.sign_out') }));
    expect(p.onSignOut).toHaveBeenCalledOnce();
  });

  it('offers a sign-out per tenant, with the expiry warning, when several are signed in', async () => {
    const p = header([tenant('acme', inMin(120)), tenant('beta', inMin(5))]);
    await userEvent.click(screen.getByRole('button', { name: t('app.account') }));
    const beta = screen.getByRole('menuitem', { name: new RegExp(t('app.sign_out_of_tenant', { tenant: 'beta.example.com' })) });
    expect(beta.textContent).toContain(t('app.token_expires_in', { n: 5 }));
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
});

describe('StatusBar', () => {
  const settings = { rdpClient: 'embedded' } as never;

  it('shows the sessions and the version, no token while it is valid long enough', () => {
    render(<StatusBar state={state([tenant('acme', inMin(60))])} settings={settings} activeCount={2} />);
    expect(screen.getByText(t('app.active_session_s', { n: 2 }))).toBeTruthy();
    expect(screen.getByText('v1.2.3')).toBeTruthy();
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('warns when a token expires within 15 minutes, or has expired', () => {
    render(<StatusBar state={state([tenant('acme', inMin(10)), tenant('beta', inMin(-1))])} settings={settings} activeCount={0} />);
    const warnings = screen.getAllByRole('status').map((x) => x.textContent?.trim());
    expect(warnings).toEqual([t('app.tenant_token_expires_in', { tenant: 'acme', n: 10 }), t('app.tenant_token_expired', { tenant: 'beta' })]);
  });
});
