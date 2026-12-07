import { act, cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AccessRequest, Connection } from '../api';
import { AskProvider } from '../components/Ask';
import { ToastProvider } from '../components/Toasts';
import { t } from '../i18n';
import { ACCESS_POLL_MS, useAccessRequests } from './useAccessRequests';
import { plain } from '../testText';

const mocks = vi.hoisted(() => ({ accessRequests: vi.fn(), accessRequestForm: vi.fn(), requestAccess: vi.fn(), cancelAccessRequest: vi.fn() }));
vi.mock('../api', async (orig) => ({ ...(await orig<typeof import('../api')>()), api: mocks }));

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const request = (status: AccessRequest['status']): AccessRequest => ({
  id: 'r1', source: 'vault', tenant: 'acme', connectionId: 'pam:acme:1_2', target: 'srv01.corp', account: '', status, state: '', result: '',
  from: '', to: '', reason: '', created: '', approvers: [], details: {},
});
const conn = { id: 'pam:acme:1_2', name: 'srv01' } as Connection;

function Harness({ onPortalChange, loggedIn = true }: { onPortalChange: () => void; loggedIn?: boolean }) {
  const access = useAccessRequests({ loggedIn, connections: [conn], selected: null, onPortalChange, onOpenConnection: () => {}, onPSM: () => {} });
  return (
    <>
      <button onClick={access.openPanel}>open</button>
      {access.elements}
    </>
  );
}

describe('useAccessRequests', () => {
  it('polls every 30 s while the panel is open and announces an approval', async () => {
    vi.useFakeTimers();
    mocks.accessRequests.mockResolvedValue({ requests: [request('pending')], errors: [] });
    const onPortalChange = vi.fn();
    render(
      <ToastProvider>
        <AskProvider>
          <Harness onPortalChange={onPortalChange} />
        </AskProvider>
      </ToastProvider>,
    );
    expect(mocks.accessRequests).not.toHaveBeenCalled(); // nothing read while closed
    await act(async () => screen.getByText('open').click());
    expect(mocks.accessRequests).toHaveBeenCalledTimes(1);
    expect(screen.getByText(plain(t('access.status_pending')))).toBeTruthy();

    mocks.accessRequests.mockResolvedValue({ requests: [request('approved')], errors: [] });
    await act(async () => vi.advanceTimersByTime(ACCESS_POLL_MS));
    expect(mocks.accessRequests).toHaveBeenCalledTimes(2);
    expect(screen.getByText(plain(t('access.request_approved', { target: 'srv01' })))).toBeTruthy();
    expect(onPortalChange).toHaveBeenCalledTimes(1);

    // Still approved: no second announcement.
    await act(async () => vi.advanceTimersByTime(ACCESS_POLL_MS));
    expect(mocks.accessRequests).toHaveBeenCalledTimes(3);
    expect(onPortalChange).toHaveBeenCalledTimes(1);

    // Closed: no more polling.
    await act(async () => screen.getByRole('button', { name: t('common.close') }).click());
    await act(async () => vi.advanceTimersByTime(3 * ACCESS_POLL_MS));
    expect(mocks.accessRequests).toHaveBeenCalledTimes(3);
  });

  it('reports a list that cannot be read', async () => {
    mocks.accessRequests.mockRejectedValue(new Error('offline'));
    render(
      <ToastProvider>
        <AskProvider>
          <Harness onPortalChange={() => {}} />
        </AskProvider>
      </ToastProvider>,
    );
    await act(async () => screen.getByText('open').click());
    expect(await screen.findByText(/offline/)).toBeTruthy();
  });
});
