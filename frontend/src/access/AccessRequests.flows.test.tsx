// Access requests as App uses them (useAccessRequests with its dialog and
// panel) over the fake api: a request created with its period, reason and
// ticket, then followed until approved; cancel with its confirmation;
// polling, rejections, failed reads and errors per source; the request of
// the connection shown; signing out during a read.
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, type AccessForm, type AccessRequest, type AccessRequestList, type Connection } from '../api';
import { notices } from '../components/notifications';
import { t } from '../i18n';
import { asFake, deferred } from '../test/fakeApi';
import { eachLanguage, renderUI, resetNotices, tr } from '../test/render';
import { plain } from '../testText';
import { formatPeriod } from './access';
import { ACCESS_POLL_MS, useAccessRequests } from './useAccessRequests';

vi.mock('../api', async (orig) => {
  const actual = await orig<typeof import('../api')>();
  const { createFakeApi } = await import('../test/fakeApi');
  return { ...actual, api: createFakeApi(actual.api) };
});

const fake = asFake(api);

const conn = (extra: Partial<Connection> = {}): Connection =>
  ({
    id: 'pam:acme:173_5', name: 'srv01', source: 'pam', tenant: 'acme', assetId: '173_5', protocol: 'rdp', address: 'srv01.corp', accessMethod: 'vaulted',
    requireReason: false, approvalStatus: 'Required', ticketingSystems: null, psmComponents: null, approvalScope: '', targetUser: '', favorite: false, lastUsed: '', ...extra,
  }) as Connection;

const request = (extra: Partial<AccessRequest> = {}): AccessRequest => ({
  id: 'r1', source: 'vault', tenant: 'acme', connectionId: 'pam:acme:173_5', target: 'srv01.corp', account: 'admin', status: 'pending', state: '',
  result: '', from: '2030-01-15T07:30:00Z', to: '2030-01-15T11:00:00Z', reason: 'patching', created: '', approvers: [], details: {}, ...extra,
});
const list = (requests: AccessRequest[], errors: string[] = []): AccessRequestList => ({ requests, errors });
const vaultForm = (extra: Partial<AccessForm> = {}): AccessForm => ({ kind: 'vault', requireReason: false, ticketingSystems: [], multiple: true, fields: [], ...extra });

interface HarnessProps {
  connections?: Connection[];
  selected?: Connection | null;
  loggedIn?: boolean;
  onPortalChange?: () => void;
  onOpenConnection?: (id: string) => void;
}

/** What App renders of the hook: the account menu entry, the request action, the dialogs. */
function Harness({ connections = [conn()], selected = null, loggedIn = true, onPortalChange = () => {}, onOpenConnection = () => {} }: HarnessProps) {
  const access = useAccessRequests({ loggedIn, connections, selected, onPortalChange, onOpenConnection, onPSM: () => {} });
  return (
    <>
      <button onClick={access.openPanel}>my requests</button>
      {connections.map((c) => (
        <button key={c.id} onClick={() => access.request(c)}>{`request ${c.name}`}</button>
      ))}
      {access.elements}
    </>
  );
}

/** Notifications history: [kind, title, detail] of each toast. */
const toasts = () => notices.get().entries.map((n) => [n.kind, n.title, n.detail]);
const panel = () => screen.getByRole('dialog', { name: t('access.my_requests') });
const rows = () => within(panel()).queryAllByRole('listitem');

beforeEach(() => {
  resetNotices();
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

eachLanguage(['fr', 'en'], () => {
  describe('access request created from the application', () => {
    it('sends the period, reason and ticket typed, then announces its approval at the next read', async () => {
      const onPortalChange = vi.fn();
      fake.accessRequestForm.mockResolvedValue(vaultForm({ ticketingSystems: ['ServiceNow', 'Jira'] }));
      const created = request({ id: 'r9' });
      fake.requestAccess.mockResolvedValue(created);
      const { user } = renderUI(<Harness onPortalChange={onPortalChange} />);

      await user.click(screen.getByRole('button', { name: 'request srv01' }));
      const dialog = await screen.findByRole('dialog', { name: tr('access.request_title', { name: 'srv01' }) });
      const from = await within(dialog).findByLabelText(t('access.from'));
      fireEvent.change(from, { target: { value: '2030-01-15T08:30' } });
      fireEvent.change(within(dialog).getByLabelText(t('access.to')), { target: { value: '2030-01-15T12:00' } });
      await user.type(within(dialog).getByLabelText(t('access.reason')), '  patching ');
      await user.selectOptions(within(dialog).getByRole('combobox'), 'Jira');
      await user.type(within(dialog).getByLabelText(t('access.ticket_id')), ' CHG-7 ');
      await user.click(within(dialog).getByRole('button', { name: tr('access.send') }));

      expect(fake.accessRequestForm).toHaveBeenCalledWith('pam:acme:173_5');
      expect(fake.requestAccess).toHaveBeenCalledTimes(1);
      expect(fake.requestAccess).toHaveBeenCalledWith('pam:acme:173_5', {
        reason: 'patching',
        from: new Date(2030, 0, 15, 8, 30).toISOString(),
        to: new Date(2030, 0, 15, 12, 0).toISOString(),
        multiple: false,
        ticketingSystem: 'Jira',
        ticketId: 'CHG-7',
        fields: {},
      });
      // The dialog closes, the request is announced and the portal read again (status now pending).
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(toasts()).toEqual([['success', t('access.request_sent'), 'srv01']]);
      expect(onPortalChange).toHaveBeenCalledTimes(1);

      // The panel shows it at once, before its first read answers.
      const read = deferred<AccessRequestList>();
      fake.accessRequests.mockReturnValueOnce(read.promise);
      await user.click(screen.getByRole('button', { name: 'my requests' }));
      expect(rows()).toHaveLength(1);
      expect(within(rows()[0]).getByText(tr('access.status_pending'))).toBeTruthy();

      // Approved meanwhile: announced (with its period), the portal read again.
      await act(async () => read.resolve(list([{ ...created, status: 'approved' }])));
      expect(toasts().at(-1)).toEqual(['success', t('access.request_approved', { target: 'srv01' }), formatPeriod(created)]);
      expect(onPortalChange).toHaveBeenCalledTimes(2);
      expect(within(rows()[0]).getByText(tr('access.status_approved'))).toBeTruthy();
    });

    it('sends nothing when the dialog is canceled', async () => {
      fake.accessRequestForm.mockResolvedValue(vaultForm());
      const { user } = renderUI(<Harness />);
      await user.click(screen.getByRole('button', { name: 'request srv01' }));
      const dialog = await screen.findByRole('dialog');
      await within(dialog).findByLabelText(t('access.from'));
      await user.type(within(dialog).getByLabelText(t('access.reason')), 'x');
      await user.click(within(dialog).getByRole('button', { name: t('common.cancel') }));
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(fake.requestAccess).not.toHaveBeenCalled();
      expect(toasts()).toEqual([]);
    });

    it('cancels a request after confirmation, then reads the list again', async () => {
      fake.accessRequests.mockResolvedValueOnce(list([request()]));
      const { user } = renderUI(<Harness />);
      await user.click(screen.getByRole('button', { name: 'my requests' }));
      expect(fake.accessRequests).toHaveBeenCalledTimes(1);

      // Not confirmed: nothing sent.
      await user.click(within(rows()[0]).getByRole('button', { name: tr('access.cancel_request') }));
      let confirm = screen.getByRole('dialog', { name: t('access.cancel_request') });
      expect(plain(confirm.textContent!)).toContain(plain(t('access.cancel_confirm', { target: 'srv01' })));
      // A vault request takes no reason.
      expect(within(confirm).queryByLabelText(t('access.cancel_reason'))).toBeNull();
      await user.click(within(confirm).getByRole('button', { name: t('common.cancel') }));
      expect(fake.cancelAccessRequest).not.toHaveBeenCalled();

      fake.cancelAccessRequest.mockResolvedValue(undefined);
      fake.accessRequests.mockResolvedValueOnce(list([request({ status: 'canceled' })]));
      await user.click(within(rows()[0]).getByRole('button', { name: tr('access.cancel_request') }));
      confirm = screen.getByRole('dialog', { name: t('access.cancel_request') });
      await user.click(within(confirm).getByRole('button', { name: t('access.cancel_request') }));
      expect(fake.cancelAccessRequest).toHaveBeenCalledWith(expect.objectContaining({ tenant: 'acme', source: 'vault', id: 'r1' }), '');
      expect(toasts()).toEqual([['success', t('access.canceled'), 'srv01']]);
      expect(fake.accessRequests).toHaveBeenCalledTimes(2);
      expect(within(rows()[0]).getByText(tr('access.status_canceled'))).toBeTruthy();
      expect(within(rows()[0]).queryByRole('button', { name: tr('access.cancel_request') })).toBeNull();
    });
  });
});

describe('access requests panel', () => {
  it('reports a refused cancel and still reads the list again', async () => {
    fake.accessRequests.mockResolvedValue(list([request({ source: 'zsp', id: 'z1' })]));
    fake.cancelAccessRequest.mockRejectedValue(new Error('already approved'));
    const { user } = renderUI(<Harness />);
    await user.click(screen.getByRole('button', { name: 'my requests' }));
    await waitFor(() => expect(rows().length).toBeGreaterThan(0));
    await user.click(within(rows()[0]).getByRole('button', { name: tr('access.cancel_request') }));
    const confirm = screen.getByRole('dialog', { name: t('access.cancel_request') });
    await user.type(within(confirm).getByLabelText(t('access.cancel_reason')), '  no longer needed ');
    await user.click(within(confirm).getByRole('button', { name: t('access.cancel_request') }));
    expect(fake.cancelAccessRequest).toHaveBeenCalledWith(expect.objectContaining({ source: 'zsp', id: 'z1' }), 'no longer needed');
    expect(toasts()).toEqual([['error', t('access.cancel_failed'), 'already approved']]);
    expect(fake.accessRequests).toHaveBeenCalledTimes(2);
  });

  it('shows the error of each source next to the requests of the others', async () => {
    fake.accessRequests.mockResolvedValue(list([request()], ['beta — vault: 403 Forbidden', 'acme — access requests service: timeout']));
    const { user } = renderUI(<Harness />);
    await user.click(screen.getByRole('button', { name: 'my requests' }));
    const alerts = within(panel()).getAllByRole('alert').map((a) => a.textContent);
    expect(alerts).toEqual([
      `${t('access.list_failed')} — beta — vault: 403 Forbidden`,
      `${t('access.list_failed')} — acme — access requests service: timeout`,
    ]);
    expect(rows()).toHaveLength(1);
  });

  it('warns of a rejection without reloading the portal; a failed poll keeps the list, the next one clears the error', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const onPortalChange = vi.fn();
    fake.accessRequests.mockResolvedValueOnce(list([request()]));
    const { user } = renderUI(<Harness onPortalChange={onPortalChange} />);
    await user.click(screen.getByRole('button', { name: 'my requests' }));
    expect(rows()).toHaveLength(1);

    fake.accessRequests.mockResolvedValueOnce(list([request({ status: 'rejected' })]));
    await act(async () => vi.advanceTimersByTime(ACCESS_POLL_MS));
    expect(toasts()).toEqual([['warning', t('access.request_rejected', { target: 'srv01' }), undefined]]);
    expect(onPortalChange).not.toHaveBeenCalled();

    fake.accessRequests.mockRejectedValueOnce(new Error('network down'));
    await act(async () => vi.advanceTimersByTime(ACCESS_POLL_MS));
    expect(within(panel()).getByRole('alert').textContent).toContain('network down');
    expect(within(rows()[0]).getByText(t('access.status_rejected'))).toBeTruthy();

    fake.accessRequests.mockResolvedValueOnce(list([request({ status: 'rejected' })]));
    await act(async () => vi.advanceTimersByTime(ACCESS_POLL_MS));
    expect(within(panel()).queryByRole('alert')).toBeNull();
    // Still rejected: not announced twice.
    expect(toasts()).toHaveLength(1);
    expect(fake.accessRequests).toHaveBeenCalledTimes(4);
  });

  it('polls again from the start when reopened', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    fake.accessRequests.mockResolvedValue(list([]));
    const { user } = renderUI(<Harness />);
    await user.click(screen.getByRole('button', { name: 'my requests' }));
    await user.click(within(panel()).getByRole('button', { name: t('common.close') }));
    await act(async () => vi.advanceTimersByTime(2 * ACCESS_POLL_MS));
    expect(fake.accessRequests).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole('button', { name: 'my requests' }));
    expect(fake.accessRequests).toHaveBeenCalledTimes(2);
    await act(async () => vi.advanceTimersByTime(ACCESS_POLL_MS));
    expect(fake.accessRequests).toHaveBeenCalledTimes(3);
  });

  it('opens a connection of the list and closes itself', async () => {
    const onOpen = vi.fn();
    fake.accessRequests.mockResolvedValue(list([request()]));
    const { user } = renderUI(<Harness onOpenConnection={onOpen} />);
    await user.click(screen.getByRole('button', { name: 'my requests' }));
    await waitFor(() => expect(rows().length).toBeGreaterThan(0));
    await user.click(within(rows()[0]).getByRole('button', { name: 'srv01' }));
    expect(onOpen).toHaveBeenCalledWith('pam:acme:173_5');
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});

describe('request of the connection shown', () => {
  it('reads the requests when a connection needing an approval is shown, at most every 30 s', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    fake.accessRequests.mockResolvedValue(list([]));
    const a = conn();
    const b = conn({ id: 'pam:acme:173_6', assetId: '173_6', name: 'srv02' });
    const free = conn({ id: 'pam:acme:173_7', assetId: '173_7', name: 'srv03', approvalStatus: 'Not_Required' });
    const view = renderUI(<Harness connections={[a, b, free]} selected={free} />);
    await act(async () => {});
    expect(fake.accessRequests).not.toHaveBeenCalled(); // no approval needed

    view.rerender(<Harness connections={[a, b, free]} selected={a} />);
    await act(async () => {});
    expect(fake.accessRequests).toHaveBeenCalledTimes(1);
    view.rerender(<Harness connections={[a, b, free]} selected={b} />);
    await act(async () => {});
    expect(fake.accessRequests).toHaveBeenCalledTimes(1); // read moments ago

    await act(async () => vi.advanceTimersByTime(ACCESS_POLL_MS + 1));
    view.rerender(<Harness connections={[a, b, free]} selected={a} />);
    await act(async () => {});
    expect(fake.accessRequests).toHaveBeenCalledTimes(2);
  });

  it('drops a read answered after signing out, and announces nothing seen before', async () => {
    const onPortalChange = vi.fn();
    const read = deferred<AccessRequestList>();
    fake.accessRequests.mockReturnValueOnce(read.promise);
    const view = renderUI(<Harness onPortalChange={onPortalChange} />);
    await view.user.click(screen.getByRole('button', { name: 'my requests' }));

    view.rerender(<Harness onPortalChange={onPortalChange} loggedIn={false} />);
    expect(screen.queryByRole('dialog')).toBeNull();
    await act(async () => read.resolve(list([request()])));

    // Signed in again: the first read is a new start (an approved request is not "new").
    view.rerender(<Harness onPortalChange={onPortalChange} />);
    fake.accessRequests.mockResolvedValueOnce(list([request({ status: 'approved' })]));
    await view.user.click(screen.getByRole('button', { name: 'my requests' }));
    await waitFor(() => expect(rows().length).toBeGreaterThan(0));
    await waitFor(() => expect(within(rows()[0]).getByText(t('access.status_approved'))).toBeTruthy());
    expect(toasts()).toEqual([]);
    expect(onPortalChange).not.toHaveBeenCalled();
  });
});
