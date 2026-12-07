import { act, cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Entry, TenantInfo } from '../api';
import { EntryDialog, MfaPasswordDialog } from './Dialogs';

const mocks = vi.hoisted(() => ({
  saveEntry: vi.fn(),
  mfaPassword: vi.fn(),
  saveMfaKey: vi.fn(),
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

describe('MfaPasswordDialog', () => {
  const tenants: TenantInfo[] = [
    { key: 'a', username: 'u', subdomain: 'acme', platformDomain: 'example.com', expiresAt: '' },
    { key: 'b', username: 'u', subdomain: 'globex', platformDomain: 'example.com', expiresAt: '' },
  ];

  it('ignores the reply of a tenant that is no longer selected', async () => {
    const user = userEvent.setup();
    const first = deferred<string>();
    const second = deferred<string>();
    mocks.mfaPassword.mockImplementation((tenant: string) => (tenant === 'a' ? first.promise : second.promise));
    render(<MfaPasswordDialog tenants={tenants} onClose={() => {}} />);
    await user.selectOptions(screen.getByRole('combobox'), 'b');
    await act(async () => second.resolve('pw-globex'));
    await act(async () => first.resolve('pw-acme')); // late reply of the first tenant
    const field = document.querySelector<HTMLInputElement>('.copy-field input')!;
    // Secret field: shown once revealed.
    await user.click(field.parentElement!.querySelector('button')!);
    expect(field.value).toBe('pw-globex');
  });
});
