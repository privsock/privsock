import { act, cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AuthStep, Settings } from '../api';
import Login from './Login';
import { t } from '../i18n';

const mocks = vi.hoisted(() => ({
  authStart: vi.fn(),
  authSelect: vi.fn(),
  authAnswer: vi.fn(),
  authCancel: vi.fn(),
  on: vi.fn(),
}));

vi.mock('../api', async (orig) => ({ ...(await orig<typeof import('../api')>()), api: mocks }));

let emit: (s: AuthStep) => void = () => {};

beforeEach(() => {
  mocks.on.mockImplementation((_name: string, cb: (s: AuthStep) => void) => {
    emit = cb;
    return () => {};
  });
});
afterEach(cleanup);

const settings = (s: Partial<Settings>) => s as Settings;

describe('Login', () => {
  it('shows the application version when given', () => {
    const { container, rerender } = render(<Login settings={null} onLoggedIn={() => {}} version="v1.2.3-4-gabcdef" />);
    expect(screen.getByText('v1.2.3-4-gabcdef')).toBeTruthy();
    rerender(<Login settings={null} onLoggedIn={() => {}} />);
    expect(container.querySelector('.login-footer')).toBeNull();
  });

  it('prefills the last user name and opens the advanced options when a tenant is set', () => {
    render(<Login settings={settings({ lastUsername: 'jane@corp', tenantSubdomain: 'acme', identityUrl: '' })} onLoggedIn={() => {}} />);
    expect(screen.getByDisplayValue('jane@corp')).toBeTruthy();
    expect(screen.getByDisplayValue('acme')).toBeTruthy();
  });

  it('disables the login button until a user name is typed', async () => {
    render(<Login settings={null} onLoggedIn={() => {}} />);
    const button = screen.getByRole('button', { name: /Se connecter/ }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    await userEvent.type(screen.getByPlaceholderText(t('login.username_placeholder')), 'jane');
    expect(button.disabled).toBe(false);
  });

  it('goes through mechanism choice and code entry, then reports the login', async () => {
    const user = userEvent.setup();
    const onLoggedIn = vi.fn();
    mocks.authStart.mockResolvedValue({
      kind: 'mechanisms',
      prompt: 'Choisissez',
      mechanisms: [
        { id: 'm1', name: 'otp', label: 'Application mobile' },
        { id: 'm2', name: 'email', label: 'E-mail' },
      ],
    } satisfies AuthStep);
    mocks.authSelect.mockResolvedValue({ kind: 'answer', prompt: 'Saisissez le code', mechanism: { id: 'm2', name: 'email', label: 'E-mail' } } satisfies AuthStep);
    mocks.authAnswer.mockResolvedValue({ kind: 'done' } satisfies AuthStep);

    const { container } = render(<Login settings={null} onLoggedIn={onLoggedIn} />);
    await user.type(screen.getByPlaceholderText(t('login.username_placeholder')), 'jane@corp');
    await user.type(container.querySelector('input[type=password]')!, 's3cret');
    await user.click(screen.getByRole('button', { name: /Se connecter/ }));
    // Advanced options closed: no tenant nor identity URL sent.
    expect(mocks.authStart).toHaveBeenCalledWith('jane@corp', 's3cret', '', '');

    await user.click(await screen.findByRole('button', { name: /E-mail/ }));
    expect(mocks.authSelect).toHaveBeenCalledWith('m2');

    expect(await screen.findByText('Saisissez le code')).toBeTruthy();
    const validate = screen.getByRole('button', { name: /^\s*Valider$/ }) as HTMLButtonElement;
    expect(validate.disabled).toBe(true);
    await user.type(container.querySelector('input.code-input')!, '123456');
    await user.click(validate);
    expect(mocks.authAnswer).toHaveBeenCalledWith('123456');
    expect(onLoggedIn).toHaveBeenCalledTimes(1);
  });

  it('sends the tenant and identity URL when the advanced options are open', async () => {
    const user = userEvent.setup();
    mocks.authStart.mockResolvedValue({ kind: 'waiting', prompt: '' } satisfies AuthStep);
    render(<Login settings={settings({ lastUsername: 'jane', tenantSubdomain: 'acme', identityUrl: 'https://id.example' })} onLoggedIn={() => {}} />);
    await user.click(screen.getByRole('button', { name: /Se connecter/ }));
    expect(mocks.authStart).toHaveBeenCalledWith('jane', '', 'acme', 'https://id.example');
  });

  it('shows the error of a failed attempt and stays on the login form', async () => {
    const user = userEvent.setup();
    mocks.authStart.mockRejectedValue(new Error('Identifiants invalides'));
    render(<Login settings={settings({ lastUsername: 'jane' })} onLoggedIn={() => {}} />);
    await user.click(screen.getByRole('button', { name: /Se connecter/ }));
    expect(await screen.findByText('Identifiants invalides')).toBeTruthy();
    expect(screen.getByRole('button', { name: /Se connecter/ })).toBeTruthy();
  });

  it('follows asynchronous authentication events (push approved)', async () => {
    const onLoggedIn = vi.fn();
    render(<Login settings={null} onLoggedIn={onLoggedIn} />);
    expect(mocks.on).toHaveBeenCalledWith('auth:step', expect.any(Function));
    act(() => emit({ kind: 'error', message: 'Délai dépassé' }));
    expect(screen.getByText('Délai dépassé')).toBeTruthy();
    act(() => emit({ kind: 'done' }));
    expect(onLoggedIn).toHaveBeenCalledTimes(1);
  });

  it('signs in to an additional tenant in a dialog, without the previous account', async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    mocks.authStart.mockResolvedValue({ kind: 'done' });
    const onLoggedIn = vi.fn();
    render(<Login settings={settings({ lastUsername: 'jane', tenantSubdomain: 'acme' })} onLoggedIn={onLoggedIn} onClose={onClose} />);
    expect(screen.getByRole('heading', { name: 'Ajouter un tenant' })).toBeTruthy();
    expect(document.querySelector('.login-screen')).toBeNull(); // no full-screen page
    const name = screen.getByPlaceholderText(t('login.username_placeholder')) as HTMLInputElement;
    expect(name.value).toBe('');
    await user.type(name, 'bob@globex');
    await user.click(screen.getByRole('button', { name: /Se connecter/ }));
    expect(mocks.authStart).toHaveBeenCalledWith('bob@globex', '', '', '');
    expect(onLoggedIn).toHaveBeenCalledTimes(1);
  });

  it('cancels the authentication when the dialog is closed', async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    render(<Login settings={null} onLoggedIn={() => {}} onClose={onClose} />);
    await user.click(screen.getByTitle('Annuler'));
    expect(mocks.authCancel).toHaveBeenCalled();
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
