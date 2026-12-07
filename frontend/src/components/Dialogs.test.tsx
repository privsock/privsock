import { act, cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Connection, Entry } from '../api';
import { t } from '../i18n';
import { ConnectionInfoDialog, EntryDialog } from './Dialogs';
import { plain } from '../testText';

const mocks = vi.hoisted(() => ({
  saveEntry: vi.fn(),
  connectionInfo: vi.fn(),
  connectionMfaPassword: vi.fn(),
  connectionMfaDbToken: vi.fn(),
  saveConnectionMfaKey: vi.fn(),
  copy: vi.fn(),
}));
vi.mock('../api', async (orig) => ({ ...(await orig<typeof import('../api')>()), api: mocks }));

afterEach(cleanup);

const entry: Entry = { id: '', name: '', folder: '', protocol: 'rdp', address: '', port: 0, targetUser: '', domain: '', networkName: '', description: '' };

/** A promise resolved by the test. */
function deferred<T>() {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => (resolve = r));
  return { promise, resolve };
}

describe('EntryDialog', () => {
  it('saves on Enter, once even when submitted twice', async () => {
    const user = userEvent.setup();
    const save = deferred<Entry>();
    mocks.saveEntry.mockReturnValue(save.promise);
    const onSaved = vi.fn();
    render(<EntryDialog entry={entry} folders={[]} tenants={[]} onClose={() => {}} onSaved={onSaved} />);
    // The name field has the focus.
    await user.keyboard('srv01{Enter}');
    await user.keyboard('{Enter}');
    const submit = document.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    expect(submit.disabled).toBe(true);
    await user.click(submit);
    expect(mocks.saveEntry).toHaveBeenCalledTimes(1);
    expect(mocks.saveEntry.mock.calls[0][0]).toMatchObject({ name: 'srv01', protocol: 'rdp' });
    await act(async () => save.resolve({ ...entry, id: 'local:1', name: 'srv01' }));
    expect(onSaved).toHaveBeenCalledWith(expect.objectContaining({ id: 'local:1' }));
  });

  it('does not submit when a protocol is picked, and can retry after an error', async () => {
    const user = userEvent.setup();
    mocks.saveEntry.mockReset();
    mocks.saveEntry.mockRejectedValueOnce(new Error('adresse manquante')).mockResolvedValueOnce({ ...entry, id: 'local:2' });
    const onSaved = vi.fn();
    render(<EntryDialog entry={entry} folders={[]} tenants={[]} onClose={() => {}} onSaved={onSaved} />);
    await user.click(screen.getByRole('button', { name: /SSH/ }));
    expect(mocks.saveEntry).not.toHaveBeenCalled();
    const submit = document.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    await user.click(submit);
    expect(await screen.findByText('adresse manquante')).toBeTruthy();
    expect(mocks.saveEntry.mock.calls[0][0]).toMatchObject({ protocol: 'ssh' });
    expect(submit.disabled).toBe(false);
    await user.click(submit);
    expect(onSaved).toHaveBeenCalledTimes(1);
  });

  it('is not closed by a click outside (the input would be lost)', async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    render(<EntryDialog entry={entry} folders={[]} tenants={[]} onClose={onClose} onSaved={() => {}} />);
    await user.click(document.querySelector('.modal-backdrop')!);
    expect(onClose).not.toHaveBeenCalled();
  });
});

const conn = (extra: Partial<Connection> = {}): Connection =>
  ({ id: 'pam:acme:a1', name: 'srv01', source: 'pam', tenant: 'acme', protocol: 'rdp', address: 'srv01.corp', networkName: '', networkSource: '', ...extra }) as Connection;

describe('ConnectionInfoDialog — MFA caching secrets', () => {
  const info = (protocol: string) => ({ protocol, host: 'acme.rdp.example.com', port: 0, gateway: '', username: 'secureaccess /i alice', command: 'cmd' });

  it('RDP: fetches the MFA caching password only on click, masked until revealed', async () => {
    const user = userEvent.setup();
    mocks.connectionInfo.mockResolvedValue(info('rdp'));
    mocks.connectionMfaPassword.mockResolvedValue('pw-secret');
    const { unmount } = render(<ConnectionInfoDialog conn={conn()} onClose={() => {}} />);
    await screen.findByDisplayValue('secureaccess /i alice');
    expect(mocks.connectionMfaPassword).not.toHaveBeenCalled();
    expect(screen.getByRole('region', { name: t('dialogs.mfa_caching_section') })).toBeTruthy();
    await user.click(screen.getByRole('button', { name: t('dialogs.mfa_get_password') }));
    expect(mocks.connectionMfaPassword).toHaveBeenCalledWith('pam:acme:a1');
    const field = (await screen.findByLabelText(t('dialogs.mfa_caching_password_dpa'))) as HTMLInputElement;
    expect(field.value).not.toContain('pw-secret');
    await user.click(screen.getByRole('button', { name: t('common.show') }));
    expect(field.value).toBe('pw-secret');
    // Gone with the dialog.
    unmount();
    expect(document.body.textContent).not.toContain('pw-secret');
  });

  it('ignores a reply that arrives after the dialog closed', async () => {
    const user = userEvent.setup();
    const late = deferred<string>();
    mocks.connectionInfo.mockResolvedValue(info('postgres'));
    mocks.connectionMfaDbToken.mockReturnValue(late.promise);
    const { unmount } = render(<ConnectionInfoDialog conn={conn({ protocol: 'postgres' })} onClose={() => {}} />);
    await user.click(screen.getByRole('button', { name: t('dialogs.mfa_get_db_token') }));
    unmount();
    await act(async () => late.resolve('tok-late'));
    expect(document.body.textContent).not.toContain('tok-late');
  });

  it('PostgreSQL / MySQL: the database token (DPA-DB)', async () => {
    const user = userEvent.setup();
    mocks.connectionInfo.mockResolvedValue(info('mysql'));
    mocks.connectionMfaDbToken.mockResolvedValue('tok-db');
    render(<ConnectionInfoDialog conn={conn({ protocol: 'mysql' })} onClose={() => {}} />);
    await user.click(screen.getByRole('button', { name: t('dialogs.mfa_get_db_token') }));
    expect(mocks.connectionMfaDbToken).toHaveBeenCalledWith('pam:acme:a1');
    expect(mocks.connectionMfaPassword).not.toHaveBeenCalled();
    const field = (await screen.findByLabelText(t('dialogs.mfa_db_token_label'))) as HTMLInputElement;
    await user.click(screen.getByRole('button', { name: t('common.show') }));
    expect(field.value).toBe('tok-db');
  });

  it('SSH: exports the MFA caching SSH key; errors are shown', async () => {
    const user = userEvent.setup();
    mocks.connectionInfo.mockResolvedValue(info('ssh'));
    mocks.saveConnectionMfaKey.mockRejectedValueOnce(new Error('refused'));
    render(<ConnectionInfoDialog conn={conn({ protocol: 'ssh' })} onClose={() => {}} />);
    await user.click(screen.getByRole('button', { name: t('dialogs.export_ssh_key') }));
    expect(mocks.saveConnectionMfaKey).toHaveBeenCalledWith('pam:acme:a1');
    expect(await screen.findByText('refused')).toBeTruthy();
    expect(screen.queryByRole('button', { name: t('dialogs.mfa_get_password') })).toBeNull();
  });

  it('Oracle: only a note (the wallet is handled by the application)', async () => {
    mocks.connectionInfo.mockResolvedValue(info('oracle'));
    render(<ConnectionInfoDialog conn={conn({ protocol: 'oracle' })} onClose={() => {}} />);
    expect(screen.getByText(plain(t('dialogs.mfa_oracle_wallet_note')))).toBeTruthy();
    expect(screen.queryByRole('button', { name: t('dialogs.mfa_get_db_token') })).toBeNull();
  });
});
