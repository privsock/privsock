import { act, cleanup, render, screen, within } from '@testing-library/react';
import { useState } from 'react';
import { AskProvider, useAsk } from '../components/Ask';
import { confirmCloseSession } from '../components/confirmClose';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { t } from '../i18n';
import { connectStages } from '../components/connectStages';
import { canDetach, detachUnavailable, tabMenuItems } from '../app/tiles/tabMenu';
import { initialLayout, insertTab } from '../app/tiles/layout';
import type { SessionTab } from '../sessions';
import PsmTab, { PsmTabProps } from './PsmTab';

const mocks = vi.hoisted(() => ({ psmOpenInBrowser: vi.fn(), psmFocus: vi.fn(), setConfirmCloseSession: vi.fn() }));
vi.mock('../api', async (orig) => ({ ...(await orig<typeof import('../api')>()), api: mocks }));
vi.mock('@wailsio/runtime', () => ({ Events: { On: vi.fn(() => () => {}) }, Clipboard: {} }));

const GW = 'https://gw.example.test/guac/';

beforeEach(() => {
  mocks.psmOpenInBrowser.mockReset().mockResolvedValue(undefined);
  mocks.psmFocus.mockReset().mockResolvedValue(true);
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const props = (over: Partial<PsmTabProps> = {}): PsmTabProps => ({
  tabId: 'psm-1',
  connectionId: 'pam:acme:173_5',
  title: 'srv01 (PSM)',
  protocol: 'rdp',
  status: 'connected',
  url: GW,
  window: true,
  active: true,
  onStatus: vi.fn(),
  onReload: vi.fn(),
  onClose: vi.fn(),
  ...over,
});

const notice = () => document.querySelector('.psm-notice strong')?.textContent;

describe('PsmTab', () => {
  it('never shows the gateway itself: no frame', () => {
    render(<PsmTab {...props()} />);
    expect(document.querySelector('iframe')).toBeNull();
  });

  it('follows the session window, and brings it to the front', async () => {
    const user = userEvent.setup();
    const p = props();
    render(<PsmTab {...p} />);
    expect(notice()).toBe(t('psm.window_open'));
    const buttons = screen.getAllByRole('button', { name: t('psm.show_window') });
    expect(buttons).toHaveLength(2); // session bar and notice
    await user.click(buttons[1]);
    expect(mocks.psmFocus).toHaveBeenCalledWith('psm-1');
    expect(p.onStatus).not.toHaveBeenCalled();
  });

  it('shows a window found closed as closed', async () => {
    const user = userEvent.setup();
    mocks.psmFocus.mockResolvedValue(false);
    const p = props();
    render(<PsmTab {...p} />);
    await user.click(screen.getAllByRole('button', { name: t('psm.show_window') })[0]);
    expect(p.onStatus).toHaveBeenCalledWith('psm-1', 'closed');
  });

  it('offers a new connection once the window is closed', async () => {
    const user = userEvent.setup();
    const p = props({ status: 'closed' });
    render(<PsmTab {...p} />);
    expect(notice()).toBe(t('psm.window_closed'));
    expect(screen.queryByRole('button', { name: t('psm.show_window') })).toBeNull();
    await user.click(within(document.querySelector<HTMLElement>('.psm-notice')!).getByRole('button'));
    expect(p.onReload).toHaveBeenCalledOnce();
  });

  it('shows the steps while connecting', () => {
    connectStages.reset({ tabId: 'psm-1' });
    act(() => connectStages.handle({ tabId: 'psm-1', stage: 'credentials' }));
    act(() => connectStages.handle({ tabId: 'psm-1', stage: 'gateway' }));
    render(<PsmTab {...props({ status: 'connecting', url: undefined, window: undefined })} />);
    const steps = screen.getAllByRole('listitem');
    expect(steps.map((li) => li.textContent)).toEqual([
      expect.stringContaining(t('connect.step_credentials')),
      expect.stringContaining(t('connect.step_html5_gateway')),
      expect.stringContaining(t('connect.step_psm_session')),
    ]);
    expect(steps[1].classList.contains('current')).toBe(true);
    expect(document.querySelector('.psm-notice')).toBeNull();
  });

  it('offers the browser without session windows', async () => {
    const user = userEvent.setup();
    render(<PsmTab {...props({ window: false, status: 'closed' })} />);
    expect(notice()).toBe(t('psm.browser_only'));
    await user.click(screen.getByRole('button', { name: new RegExp(t('psm.open_in_browser')) }));
    expect(mocks.psmOpenInBrowser).toHaveBeenCalledWith('psm-1');
    expect(screen.getByText(t('psm.opened_in_browser'))).toBeTruthy();
    expect(screen.queryByRole('button', { name: new RegExp(t('psm.open_in_browser')) })).toBeNull();
  });

  it('offers the browser again after Reload (a new one-time request)', async () => {
    const user = userEvent.setup();
    const p = props({ window: false, status: 'closed' });
    const { rerender } = render(<PsmTab {...p} />);
    await user.click(screen.getByRole('button', { name: new RegExp(t('psm.open_in_browser')) }));
    expect(screen.getByText(t('psm.opened_in_browser'))).toBeTruthy();
    // Reload: the same tab connects again, and gets a new request for the same gateway.
    rerender(<PsmTab {...p} status="connecting" url={undefined} window={undefined} />);
    rerender(<PsmTab {...p} />);
    await user.click(screen.getByRole('button', { name: new RegExp(t('psm.open_in_browser')) }));
    expect(mocks.psmOpenInBrowser).toHaveBeenCalledTimes(2);
  });

  it('shows the error of the browser fallback with Reload', async () => {
    const user = userEvent.setup();
    mocks.psmOpenInBrowser.mockRejectedValue(new Error('expired'));
    const p = props({ window: false, status: 'closed' });
    render(<PsmTab {...p} />);
    await user.click(screen.getByRole('button', { name: new RegExp(t('psm.open_in_browser')) }));
    expect(screen.getByText('expired')).toBeTruthy();
    await user.click(screen.getAllByRole('button', { name: new RegExp(t('psm.reload').replace(/[()]/g, '\\$&')) }).at(-1)!);
    expect(p.onReload).toHaveBeenCalled();
  });

  it('reports a failure with Retry, and closes from Disconnect', async () => {
    const user = userEvent.setup();
    connectStages.reset({ tabId: 'psm-1' });
    act(() => connectStages.fail({ tabId: 'psm-1' }, 'no gateway'));
    const p = props({ url: undefined, window: undefined, status: 'error' });
    render(<PsmTab {...p} />);
    expect(screen.getByText('no gateway')).toBeTruthy();
    await user.click(screen.getByRole('button', { name: new RegExp(t('common.reconnect')) }));
    expect(p.onReload).toHaveBeenCalledOnce();
    await user.click(screen.getByRole('button', { name: t('rdp.disconnect') }));
    expect(p.onClose).toHaveBeenCalledOnce();
  });
});

/** The tab as App wires it: its status in the tabs, Disconnect = closeTab (asks when connected). */
function Wired({ onClosed }: { onClosed: () => void }) {
  const ask = useAsk();
  const [status, setStatus] = useState('connected');
  return (
    <PsmTab
      {...props({ status, onStatus: (_, s) => setStatus(s) })}
      onClose={async () => {
        if (status === 'connected' && !(await confirmCloseSession(ask, { confirmCloseSession: true }, 'srv01 (PSM)'))) return;
        onClosed();
      }}
    />
  );
}

describe('PSM tab closing', () => {
  it('asks before closing while the session window is open', async () => {
    const user = userEvent.setup();
    const closed = vi.fn();
    render(
      <AskProvider>
        <Wired onClosed={closed} />
      </AskProvider>,
    );
    await user.click(screen.getByRole('button', { name: t('rdp.disconnect') }));
    const dialog = screen.getByRole('dialog');
    expect(dialog.textContent).toContain('srv01 (PSM)');
    expect(within(dialog).getByText(t('app.close_session'))).toBeTruthy();
    expect(closed).not.toHaveBeenCalled();
    await user.click(within(document.querySelector<HTMLElement>('.modal-footer')!).getByRole('button', { name: t('common.close') }));
    await act(() => new Promise((r) => setTimeout(r, 0)));
    expect(closed).toHaveBeenCalledOnce();
  });
});

describe('PSM tab menu', () => {
  it('cannot be detached, with the reason', () => {
    const tab: SessionTab = { kind: 'psm', tabId: 'psm-1', connectionId: 'c', title: 'srv01 (PSM)', status: 'connected', tenant: 'acme', url: GW, window: true };
    expect(canDetach(tab)).toBe(false);
    expect(detachUnavailable(tab)).toBe(t('tiles.detach_unavailable_psm'));
    const items = tabMenuItems(insertTab(initialLayout(), 'psm-1'), tab, { split: vi.fn(), moveTo: vi.fn(), detach: vi.fn(), attach: vi.fn(), close: vi.fn() });
    const detach = items.find((i) => i.label === t('common.detach'))!;
    expect(detach.disabled).toBe(true);
    expect(detach.title).toBe(t('tiles.detach_unavailable_psm'));
  });
});
