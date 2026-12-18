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
  mocks.authCancel.mockResolvedValue(undefined);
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
    const button = screen.getByRole('button', { name: new RegExp(t('login.sign_in_2')) }) as HTMLButtonElement;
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
    await user.click(screen.getByRole('button', { name: new RegExp(t('login.sign_in_2')) }));
    // Advanced options closed: no tenant nor identity URL sent.
    expect(mocks.authStart).toHaveBeenCalledWith('jane@corp', 's3cret', '', '');

    await user.click(await screen.findByRole('button', { name: /E-mail/ }));
    expect(mocks.authSelect).toHaveBeenCalledWith('m2');

    expect(await screen.findByText('Saisissez le code')).toBeTruthy();
    const validate = screen.getByRole('button', { name: new RegExp(`^\\s*${t('common.submit')}$`) }) as HTMLButtonElement;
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
    await user.click(screen.getByRole('button', { name: new RegExp(t('login.sign_in_2')) }));
    expect(mocks.authStart).toHaveBeenCalledWith('jane', '', 'acme', 'https://id.example');
  });

  it('shows the error of a failed attempt and stays on the login form', async () => {
    const user = userEvent.setup();
    mocks.authStart.mockRejectedValue(new Error('Identifiants invalides'));
    render(<Login settings={settings({ lastUsername: 'jane' })} onLoggedIn={() => {}} />);
    await user.click(screen.getByRole('button', { name: new RegExp(t('login.sign_in_2')) }));
    expect(await screen.findByText('Identifiants invalides')).toBeTruthy();
    expect(screen.getByRole('button', { name: new RegExp(t('login.sign_in_2')) })).toBeTruthy();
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
    expect(screen.getByRole('heading', { name: t('login.add_tenant') })).toBeTruthy();
    expect(document.querySelector('.login-screen')).toBeNull(); // no full-screen page
    const name = screen.getByPlaceholderText(t('login.username_placeholder')) as HTMLInputElement;
    expect(name.value).toBe('');
    await user.type(name, 'bob@globex');
    await user.click(screen.getByRole('button', { name: new RegExp(t('login.sign_in_2')) }));
    expect(mocks.authStart).toHaveBeenCalledWith('bob@globex', '', '', '');
    expect(onLoggedIn).toHaveBeenCalledTimes(1);
  });

  it('cancels the authentication when the dialog is closed', async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    render(<Login settings={null} onLoggedIn={() => {}} onClose={onClose} />);
    await user.click(screen.getByTitle(t('common.cancel')));
    expect(mocks.authCancel).toHaveBeenCalled();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('keeps what the user typed when the settings are saved again', async () => {
    const user = userEvent.setup();
    const { rerender } = render(<Login settings={settings({ lastUsername: 'jane', proxyMode: 'system' })} onLoggedIn={() => {}} />);
    const name = screen.getByPlaceholderText(t('login.username_placeholder')) as HTMLInputElement;
    await user.clear(name);
    await user.type(name, 'bob');
    // Settings saved meanwhile (network proxy dialog, settings:changed): a new object.
    rerender(<Login settings={settings({ lastUsername: 'jane', proxyMode: 'manual', proxyUrl: 'http://proxy:3128' })} onLoggedIn={() => {}} />);
    expect(name.value).toBe('bob');
  });

  it('applies the asynchronous events with the latest callbacks', () => {
    const first = vi.fn();
    const latest = vi.fn();
    const { rerender } = render(<Login settings={null} onLoggedIn={first} />);
    rerender(<Login settings={null} onLoggedIn={latest} />);
    act(() => emit({ kind: 'done' }));
    expect(latest).toHaveBeenCalledTimes(1);
    expect(first).not.toHaveBeenCalled();
  });

  it('drops the answer of a request canceled with Back: no false error, the new attempt stays busy', async () => {
    const user = userEvent.setup();
    let rejectSelect!: (e: Error) => void;
    mocks.authStart.mockResolvedValueOnce({ kind: 'mechanisms', prompt: '', mechanisms: [{ id: 'm1', name: 'push', label: 'Push' }] } satisfies AuthStep);
    mocks.authSelect.mockReturnValue(new Promise((_, rej) => (rejectSelect = rej)));
    render(<Login settings={settings({ lastUsername: 'jane' })} onLoggedIn={() => {}} />);
    await user.click(screen.getByRole('button', { name: new RegExp(t('login.sign_in_2')) }));
    await user.click(await screen.findByRole('button', { name: /Push/ }));
    // Back while the choice is being sent.
    await user.click(screen.getByTitle(t('common.cancel')));
    expect(mocks.authCancel).toHaveBeenCalled();
    // A new sign-in starts, still running when the canceled request fails.
    let resolveStart!: (s: AuthStep) => void;
    mocks.authStart.mockReturnValueOnce(new Promise((res) => (resolveStart = res)));
    const signIn = screen.getByRole('button', { name: new RegExp(t('login.sign_in_2')) }) as HTMLButtonElement;
    await user.click(signIn);
    await act(async () => rejectSelect(new Error('context canceled')));
    expect(screen.queryByText('context canceled')).toBeNull();
    expect(signIn.disabled).toBe(true); // still busy
    await act(async () => resolveStart({ kind: 'waiting', prompt: '' }));
  });
});
