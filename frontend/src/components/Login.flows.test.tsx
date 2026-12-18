// Sign-in flows as the user goes through them, against the fake backend:
// password, mobile push (approved, or a code typed meanwhile), OTP, expired
// password (confirmation mismatch, then the new password), federated IdP,
// Back while a call is pending, the add-tenant dialog and Escape.
import { act, cleanup, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, type AuthStep, type Settings } from '../api';
import { t } from '../i18n';
import { asFake, deferred } from '../test/fakeApi';
import { eachLanguage, renderUI, tr } from '../test/render';
import { plain } from '../testText';
import Login from './Login';

vi.mock('../api', async (orig) => {
  const actual = await orig<typeof import('../api')>();
  const { createFakeApi } = await import('../test/fakeApi');
  return { ...actual, api: createFakeApi(actual.api) };
});
const browser = vi.hoisted(() => ({ OpenURL: vi.fn() }));
vi.mock('@wailsio/runtime', () => ({ Browser: browser }));

const fake = asFake(api);
const settings = { lastUsername: '', tenantSubdomain: '', identityUrl: '', proxyMode: 'system', proxyUrl: '' } as unknown as Settings;

beforeEach(() => {
  fake.authCancel.mockResolvedValue(undefined);
  browser.OpenURL.mockReset();
});
afterEach(() => {
  cleanup();
  fake.$bus.clear();
});

const step = (s: AuthStep) => s;
const signInButton = () => screen.getByRole('button', { name: tr('login.sign_in_2') }) as HTMLButtonElement;
const back = () => screen.getByRole('button', { name: t('common.cancel') });

async function startAs(user: ReturnType<typeof renderUI>['user'], name: string, password = '') {
  await user.type(screen.getByPlaceholderText(t('login.username_placeholder')), name);
  if (password) await user.type(document.querySelector<HTMLInputElement>('input[autocomplete="current-password"]')!, password);
  await user.click(signInButton());
}

eachLanguage(['fr', 'en'], () => {
  describe('Login flows', () => {
    it('signs in with a password asked after the user name', async () => {
      const onLoggedIn = vi.fn();
      fake.authStart.mockResolvedValue(step({ kind: 'password', prompt: 'Your password', mechanism: { id: 'up', name: 'up', label: 'Password' } }));
      fake.authAnswer.mockResolvedValue(step({ kind: 'done' }));
      const { user } = renderUI(<Login settings={settings} onLoggedIn={onLoggedIn} />);
      await startAs(user, 'jane@corp');
      expect(fake.authStart).toHaveBeenCalledWith('jane@corp', '', '', '');
      // The step: a password field, Submit disabled while empty.
      const field = await screen.findByText('Your password').then(() => document.querySelector<HTMLInputElement>('input[type="password"]')!);
      const submit = screen.getByRole('button', { name: tr('common.submit', undefined, { whole: true }) }) as HTMLButtonElement;
      expect(submit.disabled).toBe(true);
      await user.type(field, 's3cret{Enter}');
      expect(fake.authAnswer).toHaveBeenCalledWith('s3cret');
      expect(onLoggedIn).toHaveBeenCalledTimes(1);
    });

    it('waits for a mobile push, shows the value to confirm and follows its approval', async () => {
      const onLoggedIn = vi.fn();
      fake.authStart.mockResolvedValue(
        step({ kind: 'waiting', mechanism: { id: 'push', name: 'otp', label: 'Mobile app' }, generatedValue: '42', canAnswer: false, prompt: '' }),
      );
      const { user } = renderUI(<Login settings={settings} onLoggedIn={onLoggedIn} />);
      await startAs(user, 'jane', 'pw');
      expect(fake.authStart).toHaveBeenCalledWith('jane', 'pw', '', '');
      expect(await screen.findByText('42')).toBeTruthy();
      expect(screen.getByText(tr('login.approve_request_on_device'))).toBeTruthy();
      // No code field without canAnswer.
      expect(screen.queryByRole('button', { name: tr('login.verify_code') })).toBeNull();
      act(() => fake.$bus.emit('auth:step', step({ kind: 'done' })));
      expect(onLoggedIn).toHaveBeenCalledTimes(1);
    });

    it('accepts a code typed while the push is pending', async () => {
      const onLoggedIn = vi.fn();
      fake.authStart.mockResolvedValue(step({ kind: 'waiting', mechanism: { id: 'push', name: 'otp', label: 'Mobile app' }, canAnswer: true, prompt: 'Approve' }));
      fake.authAnswer.mockResolvedValue(step({ kind: 'done' }));
      const { user } = renderUI(<Login settings={settings} onLoggedIn={onLoggedIn} />);
      await startAs(user, 'jane', 'pw');
      const verify = (await screen.findByRole('button', { name: tr('login.verify_code') })) as HTMLButtonElement;
      expect(verify.disabled).toBe(true);
      await user.type(screen.getByLabelText(tr('login.or_enter_code_you')), ' 123456 ');
      await user.click(verify);
      expect(fake.authAnswer).toHaveBeenCalledWith(' 123456 ');
      expect(onLoggedIn).toHaveBeenCalledTimes(1);
    });

    it('chooses OTP among the mechanisms, a wrong code keeps the step with the error', async () => {
      const onLoggedIn = vi.fn();
      fake.authStart.mockResolvedValue(
        step({ kind: 'mechanisms', prompt: 'Choose', mechanisms: [{ id: 'm1', name: 'sms', label: 'Text message' }, { id: 'm2', name: 'oath', label: 'Authenticator code' }] }),
      );
      fake.authSelect.mockResolvedValue(step({ kind: 'answer', prompt: 'Code from the app', mechanism: { id: 'm2', name: 'oath', label: 'Authenticator code' } }));
      fake.authAnswer.mockRejectedValueOnce(new Error('Invalid code')).mockResolvedValueOnce(step({ kind: 'done' }));
      const { user } = renderUI(<Login settings={settings} onLoggedIn={onLoggedIn} />);
      await startAs(user, 'jane', 'pw');
      await user.click(await screen.findByRole('button', { name: /Authenticator code/ }));
      expect(fake.authSelect).toHaveBeenCalledWith('m2');
      const code = (await screen.findByText('Code from the app')) && document.querySelector<HTMLInputElement>('input.code-input')!;
      await user.type(code, '000000{Enter}');
      // A failed answer goes back to the form with the error (the flow is over on the backend).
      expect(await screen.findByText('Invalid code')).toBeTruthy();
      expect(signInButton()).toBeTruthy();
      expect(onLoggedIn).not.toHaveBeenCalled();
    });

    it('changes an expired password: the mismatch is shown, then the new password is sent and the flow goes on', async () => {
      const onLoggedIn = vi.fn();
      fake.authStart.mockResolvedValue(step({ kind: 'new_password', prompt: 'Your password expired', message: 'At least 12 characters' }));
      fake.authAnswer
        .mockResolvedValueOnce(step({ kind: 'password', prompt: 'Sign in with the new password', mechanism: { id: 'up', name: 'up', label: 'Password' } }))
        .mockResolvedValueOnce(step({ kind: 'done' }));
      const { user } = renderUI(<Login settings={settings} onLoggedIn={onLoggedIn} />);
      await startAs(user, 'jane', 'old');
      expect(await screen.findByText('At least 12 characters')).toBeTruthy();
      const change = screen.getByRole('button', { name: tr('login.change_password') }) as HTMLButtonElement;
      await user.type(screen.getByLabelText(t('login.new_password')), 'NewPassw0rd!!');
      await user.type(screen.getByLabelText(t('login.confirm_new_password')), 'NewPassw0rd!?');
      expect(screen.getByText(plain(t('login.passwords_do_not_match')))).toBeTruthy();
      expect(change.disabled).toBe(true);
      // Enter does not send a mismatched confirmation either.
      await user.keyboard('{Enter}');
      expect(fake.authAnswer).not.toHaveBeenCalled();
      await user.clear(screen.getByLabelText(t('login.confirm_new_password')));
      await user.type(screen.getByLabelText(t('login.confirm_new_password')), 'NewPassw0rd!!');
      expect(screen.queryByText(plain(t('login.passwords_do_not_match')))).toBeNull();
      await user.click(change);
      expect(fake.authAnswer).toHaveBeenLastCalledWith('NewPassw0rd!!');
      // The next step starts with empty fields (the new password is not kept in the form).
      expect(await screen.findByText('Sign in with the new password')).toBeTruthy();
      const field = document.querySelector<HTMLInputElement>('input[type="password"]')!;
      // Cleared by the effect of the step change (passive: after the commit).
      await waitFor(() => expect(field.value).toBe(''));
      await user.type(field, 'NewPassw0rd!!{Enter}');
      expect(onLoggedIn).toHaveBeenCalledTimes(1);
    });

    it('opens the identity provider page again and follows the federated sign-in', async () => {
      const onLoggedIn = vi.fn();
      fake.authStart.mockResolvedValue(step({ kind: 'idp', prompt: 'Finish in your browser', url: 'https://idp.example.test/sso' }));
      const { user } = renderUI(<Login settings={settings} onLoggedIn={onLoggedIn} />);
      await startAs(user, 'jane@corp');
      expect(await screen.findByText('Finish in your browser')).toBeTruthy();
      await user.click(screen.getByRole('button', { name: tr('login.reopen_browser') }));
      expect(browser.OpenURL).toHaveBeenCalledWith('https://idp.example.test/sso');
      act(() => fake.$bus.emit('auth:step', step({ kind: 'error', message: 'The provider refused' })));
      expect(screen.getByText('The provider refused')).toBeTruthy();
      expect(onLoggedIn).not.toHaveBeenCalled();
    });

    it('goes back while a mechanism is being selected: the late answer is dropped and a new attempt works', async () => {
      const onLoggedIn = vi.fn();
      fake.authStart.mockResolvedValue(step({ kind: 'mechanisms', prompt: 'Choose', mechanisms: [{ id: 'm1', name: 'email', label: 'E-mail' }] }));
      const select = deferred<AuthStep>();
      fake.authSelect.mockReturnValueOnce(select.promise);
      const { user } = renderUI(<Login settings={settings} onLoggedIn={onLoggedIn} />);
      await startAs(user, 'jane', 'pw');
      await user.click(await screen.findByRole('button', { name: /E-mail/ }));
      await user.click(back());
      expect(fake.authCancel).toHaveBeenCalledTimes(1);
      // Back on the form, not busy, what was typed kept.
      expect(signInButton().disabled).toBe(false);
      expect(screen.getByDisplayValue('jane')).toBeTruthy();
      await act(async () => select.resolve(step({ kind: 'answer', prompt: 'Code sent by e-mail' })));
      expect(screen.queryByText('Code sent by e-mail')).toBeNull();
      // A new attempt.
      fake.authStart.mockResolvedValueOnce(step({ kind: 'done' }));
      await user.click(signInButton());
      expect(onLoggedIn).toHaveBeenCalledTimes(1);
    });
  });
});

describe('Login dialog of another tenant', () => {
  it('Escape goes back from a step, then closes the dialog and cancels the flow', async () => {
    const onClose = vi.fn();
    fake.authStart.mockResolvedValue(step({ kind: 'answer', prompt: 'Enter the code' }));
    const { user } = renderUI(<Login settings={{ ...settings, lastUsername: 'jane' }} onLoggedIn={() => {}} onClose={onClose} />);
    // Another tenant: the previous account is not prefilled.
    expect((screen.getByPlaceholderText(t('login.username_placeholder')) as HTMLInputElement).value).toBe('');
    await startAs(user, 'bob@other');
    expect(await screen.findByText('Enter the code')).toBeTruthy();
    await user.keyboard('{Escape}');
    expect(screen.queryByText('Enter the code')).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
    expect(fake.authCancel).toHaveBeenCalledTimes(1);
    await user.keyboard('{Escape}');
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(fake.authCancel).toHaveBeenCalledTimes(2);
  });

  it('Escape does not close the dialog while the sign-in request runs', async () => {
    const onClose = vi.fn();
    const start = deferred<AuthStep>();
    fake.authStart.mockReturnValueOnce(start.promise);
    const { user } = renderUI(<Login settings={settings} onLoggedIn={() => {}} onClose={onClose} />);
    await startAs(user, 'bob');
    await user.keyboard('{Escape}');
    expect(onClose).not.toHaveBeenCalled();
    await act(async () => start.resolve(step({ kind: 'error', message: 'Unknown user' })));
    expect(screen.getByText('Unknown user')).toBeTruthy();
  });
});
