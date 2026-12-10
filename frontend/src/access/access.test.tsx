import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AccessForm, AccessRequest, AccessRequestList, Connection } from '../api';
import { AskProvider } from '../components/Ask';
import { t } from '../i18n';
import { approvalState, defaultPeriod, formatDetails, humanizeKey, needsAccessRequest, periodError, requestFor, toLocalInput } from './access';
import { accessGated, AccessNotices } from './AccessParts';
import AccessRequestDialog from './AccessRequestDialog';
import AccessRequestsPanel from './AccessRequestsPanel';

const mocks = vi.hoisted(() => ({
  accessRequestForm: vi.fn(),
  requestAccess: vi.fn(),
  accessRequests: vi.fn(),
  cancelAccessRequest: vi.fn(),
}));
vi.mock('../api', async (orig) => ({ ...(await orig<typeof import('../api')>()), api: mocks }));

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const conn = (extra: Partial<Connection> = {}): Connection =>
  ({
    id: 'pam:acme:173_5', name: 'srv01', source: 'pam', tenant: 'acme', assetId: '173_5', protocol: 'rdp', address: 'srv01.corp', accessMethod: 'vaulted',
    requireReason: false, approvalStatus: 'Required', ticketingSystems: null, psmComponents: null, approvalScope: '', targetUser: '', favorite: false, lastUsed: '', ...extra,
  }) as Connection;

const vaultForm = (extra: Partial<AccessForm> = {}): AccessForm => ({ kind: 'vault', requireReason: false, ticketingSystems: [], multiple: true, fields: [], ...extra });

const request = (extra: Partial<AccessRequest> = {}): AccessRequest => ({
  id: 'r1', source: 'vault', tenant: 'acme', connectionId: 'pam:acme:173_5', target: 'srv01.corp', account: 'admin', status: 'pending', state: 'Waiting',
  result: '', from: '2026-12-08T09:00:00Z', to: '2026-12-08T11:00:00Z', reason: 'deploy', created: '', approvers: [], details: {}, ...extra,
});

describe('access helpers', () => {
  it('reads the portal approval status', () => {
    expect(approvalState('')).toBe('none');
    expect(approvalState('Not_Required')).toBe('none');
    expect(approvalState('Approval_Required')).toBe('required');
    expect(approvalState('Pending')).toBe('pending');
    expect(approvalState('Approved')).toBe('approved');
    expect(approvalState('Rejected')).toBe('rejected');
    expect(approvalState('Something_New')).toBe('required');
  });

  it('tells which connections need a request', () => {
    expect(needsAccessRequest(conn())).toBe(true);
    expect(needsAccessRequest(conn({ approvalStatus: 'Not_Required' }))).toBe(false);
    expect(needsAccessRequest(conn({ approvalStatus: 'Approved' }))).toBe(false);
    expect(needsAccessRequest(conn({ assetId: 'abc' }))).toBe(false); // not a vaulted account ID
    expect(needsAccessRequest(conn({ accessMethod: 'zsp', assetId: 'x', protocol: 'ssh' }))).toBe(true);
    expect(needsAccessRequest(conn({ accessMethod: 'zsp', protocol: 'postgres' }))).toBe(false);
    expect(needsAccessRequest(conn({ source: 'local' }))).toBe(false);
  });

  it('defaults to now → +2 h and validates periods', () => {
    const now = new Date(2026, 11, 8, 9, 17, 42);
    const p = defaultPeriod(now);
    expect(p).toEqual({ from: '2026-12-08T09:17', to: '2026-12-08T11:17' });
    expect(periodError(p.from, p.to, now)).toBe('');
    expect(periodError(p.to, p.from, now)).not.toBe('');
    expect(periodError(p.from, p.from, now)).not.toBe('');
    expect(periodError('', p.to, now)).not.toBe('');
    expect(periodError('2026-12-07T08:00', '2026-12-07T09:00', now)).not.toBe(''); // over
  });

  it('picks the pending request of a connection first', () => {
    const list = [request({ id: 'a', status: 'rejected' }), request({ id: 'b', status: 'pending' }), request({ id: 'c', connectionId: 'other', status: 'pending' })];
    expect(requestFor(list, 'pam:acme:173_5')?.id).toBe('b');
    expect(requestFor(list, 'none')).toBeUndefined();
  });
});

describe('AccessRequestDialog', () => {
  beforeEach(() => {
    mocks.accessRequestForm.mockReset();
    mocks.requestAccess.mockReset();
  });

  it('starts with now → +2 h (never an empty date) and sends the request', async () => {
    const user = userEvent.setup();
    mocks.accessRequestForm.mockResolvedValue(vaultForm({ ticketingSystems: ['ServiceNow', 'Jira'] }));
    mocks.requestAccess.mockResolvedValue(request());
    const onCreated = vi.fn();
    const before = new Date();
    render(<AccessRequestDialog conn={conn()} onClose={() => {}} onCreated={onCreated} />);
    const from = await screen.findByLabelText<HTMLInputElement>(t('access.from'));
    const to = screen.getByLabelText<HTMLInputElement>(t('access.to'));
    expect(from.value).not.toBe('');
    expect(new Date(to.value).getTime() - new Date(from.value).getTime()).toBe(2 * 3600_000);
    expect(Math.abs(new Date(from.value).getTime() - before.getTime())).toBeLessThan(120_000);

    await user.type(screen.getByLabelText(t('access.reason')), ' maintenance ');
    await user.click(screen.getByLabelText(t('access.multiple')));
    await user.selectOptions(screen.getByRole('combobox'), 'Jira');
    await user.type(screen.getByLabelText(t('access.ticket_id')), 'INC42');
    await user.click(screen.getByRole('button', { name: t('access.send') }));
    expect(mocks.requestAccess).toHaveBeenCalledTimes(1);
    const [id, input] = mocks.requestAccess.mock.calls[0];
    expect(id).toBe('pam:acme:173_5');
    expect(input).toMatchObject({ reason: 'maintenance', multiple: true, ticketingSystem: 'Jira', ticketId: 'INC42', fields: {} });
    expect(new Date(input.to).getTime() - new Date(input.from).getTime()).toBe(2 * 3600_000);
    expect(input.from).toMatch(/Z$/);
    expect(onCreated).toHaveBeenCalledWith(expect.objectContaining({ id: 'r1' }));
  });

  it('requires the reason when the platform asks for one, and a valid period', async () => {
    const user = userEvent.setup();
    mocks.accessRequestForm.mockResolvedValue(vaultForm({ requireReason: true }));
    render(<AccessRequestDialog conn={conn()} onClose={() => {}} onCreated={() => {}} />);
    const send = await screen.findByRole<HTMLButtonElement>('button', { name: t('access.send') });
    await screen.findByLabelText(t('access.from'));
    expect(send.disabled).toBe(true);
    await user.type(screen.getByLabelText(t('access.reason')), 'x');
    expect(send.disabled).toBe(false);
    // End before the start: refused, with the reason why.
    const from = screen.getByLabelText<HTMLInputElement>(t('access.from'));
    fireEvent.change(screen.getByLabelText(t('access.to')), { target: { value: from.value.slice(0, 10) + 'T00:00' } });
    fireEvent.change(from, { target: { value: from.value.slice(0, 10) + 'T23:59' } });
    expect(send.disabled).toBe(true);
    expect(screen.getByText(t('access.invalid_period'))).toBeTruthy();
    // Clearing a date keeps the previous value (an empty input shows a fake date).
    fireEvent.change(from, { target: { value: '' } });
    expect(from.value).not.toBe('');
    expect(mocks.requestAccess).not.toHaveBeenCalled();
  });

  it('shows the questions of the platform form (ZSP) and the error of a refused request', async () => {
    const user = userEvent.setup();
    mocks.accessRequestForm.mockResolvedValue({
      kind: 'zsp', requireReason: true, ticketingSystems: [], multiple: false,
      fields: [
        { key: 'reason', title: '', description: '', type: 'TEXT', required: true, choices: [], default: '', managed: true },
        { key: 'priority', title: 'Priority', description: '', type: 'CHOICE', required: true, choices: ['Low', 'High'], default: '', managed: false },
        { key: 'ticket', title: 'Ticket', description: '', type: 'STRING', required: true, choices: [], default: '', managed: false },
        { key: 'day', title: 'Day', description: '', type: 'DATE', required: false, choices: [], default: '', managed: false },
      ],
    } satisfies AccessForm);
    mocks.requestAccess.mockRejectedValueOnce(new Error('no approver')).mockResolvedValueOnce(request({ source: 'zsp' }));
    const onCreated = vi.fn();
    render(<AccessRequestDialog conn={conn({ accessMethod: 'zsp', protocol: 'ssh', assetId: 'z' })} onClose={() => {}} onCreated={onCreated} />);
    const priority = await screen.findByLabelText<HTMLSelectElement>(/Priority/);
    expect(priority.value).toBe('Low');
    expect(screen.queryByLabelText(t('access.multiple'))).toBeNull();
    expect(screen.getByLabelText<HTMLInputElement>(/Day/).value).toMatch(/^\d{4}-\d\d-\d\d$/);
    await user.type(screen.getByLabelText(t('access.reason')), 'deploy');
    const send = screen.getByRole<HTMLButtonElement>('button', { name: t('access.send') });
    expect(send.disabled).toBe(true); // ticket missing
    await user.type(screen.getByLabelText(/Ticket/), 'T-1');
    await user.selectOptions(priority, 'High');
    await user.click(send);
    expect(await screen.findByText('no approver')).toBeTruthy();
    expect(mocks.requestAccess.mock.calls[0][1].fields).toMatchObject({ priority: 'High', ticket: 'T-1' });
    await user.click(send);
    expect(onCreated).toHaveBeenCalledTimes(1);
  });

  it('reports a form that cannot be read', async () => {
    mocks.accessRequestForm.mockRejectedValue(new Error('service unavailable'));
    render(<AccessRequestDialog conn={conn()} onClose={() => {}} onCreated={() => {}} />);
    expect(await screen.findByText(/service unavailable/)).toBeTruthy();
  });
});

describe('AccessRequestsPanel', () => {
  const list = (requests: AccessRequest[], errors: string[] = []): AccessRequestList => ({ requests, errors });

  it('lists the requests with status, period and target; cancels a pending one with a reason', async () => {
    const user = userEvent.setup();
    const onCancel = vi.fn(() => Promise.resolve());
    const onOpen = vi.fn();
    render(
      <AskProvider>
        <AccessRequestsPanel
          list={list(
            [
              request({ id: 'z1', source: 'zsp', connectionId: 'pam:acme:z', target: 'web01.corp', status: 'pending', approvers: ['Bob'], details: { priority: 'High' } }),
              request({ id: 'v1', status: 'rejected', connectionId: '' }),
            ],
            ['beta — service unavailable'],
          )}
          loading={false}
          updatedAt={new Date()}
          connections={[conn({ id: 'pam:acme:z', name: 'web01', accessMethod: 'zsp' })]}
          onRefresh={() => {}}
          onCancel={onCancel}
          onOpenConnection={onOpen}
          onClose={() => {}}
        />
      </AskProvider>,
    );
    const rows = screen.getAllByRole('listitem');
    expect(rows).toHaveLength(2);
    expect(within(rows[0]).getByText(t('access.status_pending'))).toBeTruthy();
    expect(within(rows[0]).getByText('Bob')).toBeTruthy();
    expect(within(rows[0]).getByText(/→/)).toBeTruthy();
    expect(within(rows[1]).getByText(t('access.status_rejected'))).toBeTruthy();
    expect(within(rows[1]).queryByRole('button', { name: new RegExp(t('access.cancel_request')) })).toBeNull();
    expect(screen.getByText(/service unavailable/)).toBeTruthy();

    await user.click(within(rows[0]).getByRole('button', { name: 'web01' }));
    expect(onOpen).toHaveBeenCalledWith('pam:acme:z');

    await user.click(within(rows[0]).getByRole('button', { name: new RegExp(t('access.cancel_request')) }));
    const dialog = await screen.findByRole('dialog', { name: t('access.cancel_request') });
    await user.type(within(dialog).getByLabelText(t('access.cancel_reason')), 'not needed');
    await user.click(within(dialog).getByRole('button', { name: t('access.cancel_request') }));
    expect(onCancel).toHaveBeenCalledWith(expect.objectContaining({ id: 'z1' }), 'not needed');
  });

  it('shows an empty list, and refreshes on demand', async () => {
    const onRefresh = vi.fn();
    render(<AccessRequestsPanel list={list([])} loading={false} updatedAt={null} connections={[]} onRefresh={onRefresh} onCancel={async () => {}} onClose={() => {}} />);
    expect(screen.getByText(t('access.empty'))).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: new RegExp(t('common.refresh')) }));
    expect(onRefresh).toHaveBeenCalledOnce();
  });
});

describe('detail panel', () => {
  const actions = (r?: AccessRequest) => ({ requestFor: () => r, request: vi.fn(), showRequests: vi.fn(), psm: vi.fn() });

  it('gates a ZSP machine until its request is approved, a vaulted account only for connecting', () => {
    const zsp = (extra: Partial<Connection> = {}) => conn({ accessMethod: 'zsp', assetId: 'z', ...extra });
    expect(accessGated(zsp(), actions())).toBe(true);
    expect(accessGated(zsp(), actions(request({ status: 'approved' })))).toBe(false);
    expect(accessGated(zsp({ approvalStatus: 'Not_Required' }), actions())).toBe(false);
    expect(accessGated(zsp(), undefined)).toBe(false);
    // Not known yet whether the approval is for the password only: not gated.
    expect(accessGated(conn(), actions())).toBe(false);
  });

  it('shows the approval badge and the justification notice with PSM', async () => {
    const a = actions(request({ status: 'approved', to: new Date(Date.now() + 3600_000).toISOString() }));
    render(<AccessNotices c={conn({ requireReason: true, approvalStatus: 'Approved' })} a={a} />);
    const until = t('access.status_approved_until', { date: '' }).trim();
    expect(screen.getByText((text) => text.startsWith(until))).toBeTruthy();
    expect(screen.getByText(t('access.reason_notice_title'))).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: new RegExp(t('app.open_through_psm')) }));
    expect(a.psm).toHaveBeenCalledOnce();
  });

  it('offers a request in the notice when PSM is not possible', async () => {
    const a = actions();
    render(<AccessNotices c={conn({ requireReason: true, accessMethod: 'zsp', assetId: 'z', protocol: 'ssh', approvalStatus: 'Rejected' })} a={a} />);
    expect(screen.getByText(t('access.status_rejected'))).toBeTruthy();
    // Gated: the request is the primary action, not repeated in the notice.
    expect(screen.queryByRole('button', { name: new RegExp(t('access.request_access')) })).toBeNull();
    cleanup();
    render(<AccessNotices c={conn({ requireReason: true, accessMethod: 'zsp', assetId: 'z', protocol: 'ssh', approvalStatus: 'Approved' })} a={a} />);
    await userEvent.click(screen.getByRole('button', { name: new RegExp(t('access.request_access')) }));
    expect(a.request).toHaveBeenCalledOnce();
  });
});

describe('request details', () => {
  it('translates the known fields, makes the others readable, formats dates, leaves codes out', () => {
    const d = formatDetails({
      AccessType: 'OneTime', ConfirmationsLeft: '1', CurrentConfirmationLevel: '1', ExpirationDate: '1799421927', InvalidRequestReason: '0',
      Operation: 'Retrieve password', OperationType: '4', RequiredConfirmersCountLevel2: '1', SafeName: 'Windows Domain Admins', CustomThing_ID: 'x', Empty: ' ',
    });
    const byKey = Object.fromEntries(d.map((x) => [x.key, x]));
    expect(byKey.AccessType).toEqual({ key: 'AccessType', label: t('access.detail_access_type'), value: t('access.access_type_once') });
    expect(byKey.ExpirationDate.label).toBe(t('access.detail_expiration'));
    expect(byKey.ExpirationDate.value).not.toBe('1799421927');
    expect(byKey.RequiredConfirmersCountLevel2.label).toBe(t('access.detail_required_confirmers', { level: '2' }));
    expect(byKey.SafeName.value).toBe('Windows Domain Admins');
    expect(byKey.CustomThing_ID.label).toBe('Custom thing ID');
    for (const k of ['OperationType', 'InvalidRequestReason', 'Empty']) expect(byKey[k]).toBeUndefined();
  });

  it('humanizes keys', () => {
    expect(humanizeKey('CurrentConfirmationLevel')).toBe('Current confirmation level');
    expect(humanizeKey('request_details')).toBe('Request details');
    expect(humanizeKey('PSMServerID')).toBe('PSM server ID');
  });
});

describe('dates', () => {
  it('formats datetime-local values in local time', () => {
    expect(toLocalInput(new Date(2026, 0, 2, 3, 4))).toBe('2026-01-02T03:04');
  });
});

describe('Dashboard with access requests', () => {
  it('replaces Open with "Request access" while an approval is required, Open staying in the menu', async () => {
    const { default: Dashboard } = await import('../components/Dashboard');
    const a = { requestFor: () => undefined, request: vi.fn(), showRequests: vi.fn(), psm: vi.fn() };
    const onConnect = vi.fn();
    const c = conn({ accessMethod: 'zsp', assetId: 'z' });
    render(
      <Dashboard
        connections={[c]} selectedConn={c} selectedFolder={null} sessions={[]} tabs={[]} connecting={new Set()} errors={{}} mod="⌘"
        onConnect={onConnect} menuFor={() => []} onRowMenu={() => {}} onSelect={() => {}} onDismissError={() => {}} onKill={() => {}}
        onFocusTab={() => {}} onCloseTab={() => {}} onNewEntry={() => {}} onFocusSearch={() => {}} access={a}
      />,
    );
    expect(screen.queryByRole('button', { name: t('common.open') })).toBeNull();
    await userEvent.click(screen.getByRole('button', { name: new RegExp(t('access.request_access')) }));
    expect(a.request).toHaveBeenCalledWith(c);
    expect(screen.getByText(t('access.status_required'))).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: t('dashboard.more_actions') }));
    await userEvent.click(screen.getByRole('menuitem', { name: new RegExp(t('common.open_session')) }));
    expect(onConnect).toHaveBeenCalledWith(c);
  });
});

describe('approval scope of vaulted accounts (from the vault)', () => {
  const actions = (r?: AccessRequest) => ({ requestFor: () => r, request: vi.fn(), showRequests: vi.fn(), psm: vi.fn() });
  it('drops the badge and the request when the approval is for the password only, gates when it is for connecting', async () => {
    const a = actions();
    // Password only: no badge, no request, not gated.
    const pw = conn({ approvalScope: 'password' });
    expect(needsAccessRequest(pw)).toBe(false);
    expect(accessGated(pw, a)).toBe(false);
    render(<AccessNotices c={pw} a={a} />);
    expect(screen.queryByText(t('access.status_required'))).toBeNull();
    cleanup();
    // No request needed at all for this user.
    expect(needsAccessRequest(conn({ approvalScope: 'none' }))).toBe(false);
    // Connecting: gated like a ZSP machine, until approved.
    const cn = conn({ approvalScope: 'connect' });
    expect(accessGated(cn, a)).toBe(true);
    expect(accessGated(cn, actions(request({ status: 'approved' })))).toBe(false);
    render(<AccessNotices c={cn} a={a} />);
    expect(screen.getByText(t('access.status_required'))).toBeTruthy();
    // Not known yet: the badge, Open kept.
    expect(accessGated(conn(), a)).toBe(false);
    expect(needsAccessRequest(conn())).toBe(true);
  });
});

describe('Dashboard with a vaulted account requiring an approval', () => {
  it('keeps Open, and offers the request when the connection fails', async () => {
    const { default: Dashboard } = await import('../components/Dashboard');
    const a = { requestFor: () => undefined, request: vi.fn(), showRequests: vi.fn(), psm: vi.fn() };
    const onConnect = vi.fn();
    const c = conn();
    const props = {
      connections: [c], selectedConn: c, selectedFolder: null, sessions: [], tabs: [], connecting: new Set<string>(), mod: '⌘',
      onConnect, menuFor: () => [], onRowMenu: () => {}, onSelect: () => {}, onDismissError: () => {}, onKill: () => {},
      onFocusTab: () => {}, onCloseTab: () => {}, onNewEntry: () => {}, onFocusSearch: () => {}, access: a,
    };
    const { rerender } = render(<Dashboard {...props} errors={{}} />);
    expect(screen.getByText(t('access.status_required'))).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: t('common.open') }));
    expect(onConnect).toHaveBeenCalledWith(c);
    expect(screen.queryByRole('button', { name: new RegExp(t('access.request_access')) })).toBeNull();
    rerender(<Dashboard {...props} errors={{ [c.id]: 'approval required' }} />);
    await userEvent.click(screen.getByRole('button', { name: new RegExp(t('access.request_access')) }));
    expect(a.request).toHaveBeenCalledWith(c);
  });
});

describe('connection menu', () => {
  it('offers "Request access" only to connections needing an approval', async () => {
    const { connectionMenu } = await import('../app/treeMenus');
    const requestAccess = vi.fn();
    const actions = { connect: vi.fn(), sftp: vi.fn(), psql: vi.fn(), toggleFavorite: vi.fn(), info: vi.fn(), edit: vi.fn(), remove: vi.fn(), requestAccess };
    const item = connectionMenu(conn(), actions).find((x) => x.label === t('access.request_access'));
    item?.onClick?.();
    expect(requestAccess).toHaveBeenCalledOnce();
    expect(connectionMenu(conn({ approvalStatus: 'Not_Required' }), actions).some((x) => x.label === t('access.request_access'))).toBe(false);
    expect(connectionMenu(conn(), { ...actions, requestAccess: undefined }).some((x) => x.label === t('access.request_access'))).toBe(false);
  });
});
