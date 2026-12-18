import { act, cleanup, render, renderHook, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { t } from '../i18n';
import { ConnectCard, ConnectStepper } from './ConnectStepper';
import { advance, connectStages, Progress, useConnProgress, useTabProgress } from './connectStages';
import { tr } from '../test/render';

vi.mock('@wailsio/runtime', () => ({ Events: { On: vi.fn(() => () => {}) }, Clipboard: {} }));
afterEach(cleanup);

/** State of each step, from its class. */
const states = () =>
  screen.getAllByRole('listitem').map((li) => ['done', 'current', 'failed', 'todo'].find((s) => li.classList.contains(s)));

describe('advance', () => {
  it('moves forward only, skipping missed stages', () => {
    let p = advance(undefined, { stage: 'credentials' });
    expect(p).toEqual({ stage: 'credentials' });
    p = advance(p, { stage: 'session' }); // gateway never reported
    expect(p).toEqual({ stage: 'session' });
    expect(advance(p, { stage: 'gateway' })).toBe(p); // late event ignored
    expect(advance(p, { stage: 'nonsense' })).toBe(p);
    p = advance(p, { stage: 'done' });
    expect(p).toEqual({ stage: 'done' });
    expect(advance(p, { stage: 'session', error: 'late' })).toBe(p);
  });

  it('keeps a failure at the furthest stage reached, until reset', () => {
    const p = advance({ stage: 'session' }, { stage: 'gateway', error: 'refused' });
    expect(p).toEqual({ stage: 'session', error: 'refused' });
    expect(advance(p, { stage: 'done' })).toBe(p);
    expect(advance(undefined, { stage: 'gateway', error: 'x' })).toEqual({ stage: 'gateway', error: 'x' });
  });
});

describe('connectStages store', () => {
  it('follows tabs and connections, and a pending RDP tab through its connection', () => {
    const tab = renderHook(() => useTabProgress('pending-1', 'c1'));
    const conn = renderHook(() => useConnProgress('c1'));
    act(() => connectStages.handle({ connectionId: 'c1', stage: 'credentials' }));
    expect(tab.result.current).toEqual({ stage: 'credentials' });
    expect(conn.result.current).toEqual({ stage: 'credentials' });
    // The session's own events carry its tab: the tab of that ID follows them.
    const session = renderHook(() => useTabProgress('rdp-9', 'c1'));
    act(() => connectStages.handle({ tabId: 'rdp-9', connectionId: 'c1', stage: 'gateway' }));
    expect(session.result.current).toEqual({ stage: 'gateway' });
    expect(tab.result.current).toEqual({ stage: 'gateway' });
    // Another tab of the connection does not borrow its progress.
    expect(renderHook(() => useTabProgress('ssh-2', 'c1')).result.current).toBeUndefined();
    act(() => connectStages.reset({ tabId: 'rdp-9', connectionId: 'c1' }));
    expect(session.result.current).toBeUndefined();
    expect(conn.result.current).toBeUndefined();
  });

  it('records a failure seen by the interface unless the backend reported one', () => {
    connectStages.handle({ tabId: 't1', stage: 'gateway' });
    connectStages.fail({ tabId: 't1' }, 'call failed');
    expect(connectStages.tab('t1')).toEqual({ stage: 'gateway', error: 'call failed' });
    connectStages.handle({ tabId: 't2', stage: 'session', error: 'from Go' });
    connectStages.fail({ tabId: 't2' }, 'call failed');
    expect(connectStages.tab('t2')).toEqual({ stage: 'session', error: 'from Go' });
    connectStages.fail({ tabId: 't3' }, 'no event');
    expect(connectStages.tab('t3')).toEqual({ stage: 'credentials', error: 'no event' });
    ['t1', 't2', 't3'].forEach((tabId) => connectStages.reset({ tabId }));
  });
});

describe('ConnectStepper', () => {
  const stepper = (progress?: Progress, error?: string) => render(<ConnectStepper progress={progress} kind="rdp" error={error} />);

  it('shows the three steps left to right, the first current without progress', () => {
    stepper();
    const list = screen.getByRole('list', { name: t('connect.progress') });
    expect(within(list).getAllByRole('listitem').map((li) => li.querySelector('.step-label')!.firstChild!.textContent)).toEqual([
      t('connect.step_credentials'),
      t('connect.step_gateway'),
      t('connect.step_desktop'),
    ]);
    expect(states()).toEqual(['current', 'todo', 'todo']);
    expect(screen.getAllByRole('listitem')[0].getAttribute('aria-current')).toBe('step');
  });

  it('checks the passed steps and animates the line towards the next one', () => {
    const { container } = stepper({ stage: 'gateway' });
    expect(states()).toEqual(['done', 'current', 'todo']);
    const lines = container.querySelectorAll('.step-line');
    expect(lines[0].classList.contains('done')).toBe(true);
    expect(lines[1].classList.contains('active')).toBe(true);
  });

  it('checks every step once done', () => {
    stepper({ stage: 'done' });
    expect(states()).toEqual(['done', 'done', 'done']);
  });

  it('shows the failed step in red, the later ones not reached', () => {
    const { container } = stepper({ stage: 'session', error: 'refused' });
    expect(states()).toEqual(['done', 'done', 'failed']);
    expect(container.querySelector('.stepper')!.classList.contains('failed')).toBe(true);
    expect(container.querySelector('.step-line.active')).toBeNull();
    cleanup();
    stepper(undefined, 'binding failed');
    expect(states()).toEqual(['failed', 'todo', 'todo']);
  });

  it('names the session step after the kind', () => {
    render(<ConnectStepper kind="db" />);
    expect(screen.getByText(t('connect.step_database'))).toBeTruthy();
  });
});

describe('ConnectCard', () => {
  it('shows the target and the steps while connecting', () => {
    render(<ConnectCard title="srv1" kind="ssh" progress={{ stage: 'gateway' }} />);
    expect(screen.getByRole('status').textContent).toContain(t('connect.connecting_to', { name: 'srv1' }));
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('shows the failure, its message and Retry', async () => {
    const onRetry = vi.fn();
    render(
      <ConnectCard title="srv1" kind="sftp" progress={{ stage: 'gateway', error: 'connection refused' }} onRetry={onRetry}>
        <button type="button">extra</button>
      </ConnectCard>,
    );
    const alert = screen.getByRole('alert');
    expect(alert.textContent).toContain(t('connect.failed_to', { name: 'srv1' }));
    expect(alert.textContent).toContain('connection refused');
    expect(states()).toEqual(['done', 'failed', 'todo']);
    expect(screen.getByRole('button', { name: 'extra' })).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: tr('common.retry') }));
    expect(onRetry).toHaveBeenCalledOnce();
  });

  it("prefers the tab's message to the backend's", () => {
    render(<ConnectCard title="db" kind="db" progress={{ stage: 'session', error: 'raw' }} error="explained" />);
    expect(screen.getByRole('alert').textContent).toContain('explained');
    expect(screen.getByRole('alert').textContent).not.toContain('raw');
  });
});
