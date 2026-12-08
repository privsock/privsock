import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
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
import PsmTab, { psmFrameName, PsmTabProps } from './PsmTab';
import { putPsmRequest, takePsmRequest } from './psmRequests';

const mocks = vi.hoisted(() => ({ psmOpenInBrowser: vi.fn(), setConfirmCloseSession: vi.fn() }));
vi.mock('../api', async (orig) => ({ ...(await orig<typeof import('../api')>()), api: mocks }));
vi.mock('@wailsio/runtime', () => ({ Events: { On: vi.fn(() => () => {}) }, Clipboard: {} }));

const GW = 'https://gw.example.test/guac/';

/** What each form submission sent: read at submit time (jsdom does not navigate). */
let posts: { action: string; method: string; target: string; fields: Record<string, string>; connected: boolean }[] = [];

beforeEach(() => {
  posts = [];
  mocks.psmOpenInBrowser.mockReset().mockResolvedValue(undefined);
  vi.spyOn(HTMLFormElement.prototype, 'submit').mockImplementation(function (this: HTMLFormElement) {
    const fields: Record<string, string> = {};
    new FormData(this).forEach((v, k) => (fields[k] = String(v)));
    posts.push({ action: this.action, method: this.method, target: this.target, fields, connected: this.isConnected });
  });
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
  status: 'connecting',
  url: GW,
  framed: true,
  attempt: 1,
  active: true,
  focused: true,
  onStatus: vi.fn(),
  onReload: vi.fn(),
  onClose: vi.fn(),
  ...over,
});

const frame = () => document.querySelector('iframe') as HTMLIFrameElement;

describe('PsmTab', () => {
  it('posts the one-time request once to its own frame, then forgets it', () => {
    putPsmRequest('psm-1', { url: GW, token: 'tok-secret' });
    const p = props();
    const { rerender } = render(<PsmTab {...p} />);
    expect(posts).toEqual([{ action: GW, method: 'post', target: psmFrameName('psm-1'), fields: { PSMGWRequest: 'tok-secret' }, connected: true }]);
    expect(frame().name).toBe(psmFrameName('psm-1'));
    // Nothing left: not in the DOM, not in the store.
    expect(document.querySelector('form')).toBeNull();
    expect(document.body.innerHTML).not.toContain('tok-secret');
    expect(takePsmRequest('psm-1')).toBeUndefined();
    // A new render of the same attempt posts nothing.
    rerender(<PsmTab {...p} status="connected" />);
    expect(posts).toHaveLength(1);
    // A new attempt (Reload) posts its own request, in a new frame.
    const first = frame();
    putPsmRequest('psm-1', { url: GW, token: 'tok-2' });
    rerender(<PsmTab {...p} attempt={2} />);
    expect(posts.map((x) => x.fields.PSMGWRequest)).toEqual(['tok-secret', 'tok-2']);
    expect(frame()).not.toBe(first);
  });

  it('sandboxes the gateway frame', () => {
    putPsmRequest('psm-1', { url: GW, token: 'x' });
    render(<PsmTab {...props()} />);
    const f = frame();
    const sandbox = f.getAttribute('sandbox')!.split(' ');
    expect(sandbox.sort()).toEqual(
      ['allow-downloads', 'allow-forms', 'allow-modals', 'allow-pointer-lock', 'allow-popups', 'allow-same-origin', 'allow-scripts'].sort(),
    );
    expect(sandbox.some((s) => s.startsWith('allow-top-navigation') || s === 'allow-popups-to-escape-sandbox')).toBe(false);
    expect(f.getAttribute('referrerpolicy')).toBe('no-referrer');
    expect(f.getAttribute('allow')).toBe('clipboard-read; clipboard-write; fullscreen');
    // Never a src: the gateway only gets the posted request.
    expect(f.getAttribute('src')).toBeNull();
  });

  it('shows the steps until the gateway page loads, then is connected', () => {
    putPsmRequest('psm-1', { url: GW, token: 'x' });
    connectStages.reset({ tabId: 'psm-1' });
    act(() => connectStages.handle({ tabId: 'psm-1', stage: 'credentials' }));
    act(() => connectStages.handle({ tabId: 'psm-1', stage: 'gateway' }));
    const p = props();
    render(<PsmTab {...p} />);
    const steps = screen.getAllByRole('listitem');
    expect(steps.map((li) => li.textContent)).toEqual([
      expect.stringContaining(t('connect.step_credentials')),
      expect.stringContaining(t('connect.step_html5_gateway')),
      expect.stringContaining(t('connect.step_psm_session')),
    ]);
    expect(steps[1].classList.contains('current')).toBe(true);
    // The gateway page is another origin: its location cannot be read.
    Object.defineProperty(frame(), 'contentWindow', {
      get: () => ({
        get location() {
          throw new DOMException('cross-origin', 'SecurityError');
        },
      }),
    });
    fireEvent.load(frame());
    expect(p.onStatus).toHaveBeenCalledWith('psm-1', 'connected');
    expect(connectStages.tab('psm-1')).toEqual({ stage: 'done' });
  });

  it('ignores the load of the empty frame', () => {
    putPsmRequest('psm-1', { url: GW, token: 'x' });
    const p = props();
    render(<PsmTab {...p} />);
    Object.defineProperty(frame(), 'contentWindow', { get: () => ({ location: { href: 'about:blank' } }) });
    fireEvent.load(frame());
    expect(p.onStatus).not.toHaveBeenCalled();
  });

  it('gives the keyboard to the frame when shown in the focused tile', async () => {
    vi.useFakeTimers();
    try {
      putPsmRequest('psm-1', { url: GW, token: 'x' });
      const p = props({ focused: false });
      const { rerender } = render(<PsmTab {...p} />);
      act(() => void vi.advanceTimersByTime(100));
      expect(document.activeElement).not.toBe(frame());
      rerender(<PsmTab {...p} focused />);
      act(() => void vi.advanceTimersByTime(100));
      expect(document.activeElement).toBe(frame());
    } finally {
      vi.useRealTimers();
    }
  });

  it('focuses its tile when the window loses the focus to the frame', () => {
    putPsmRequest('psm-1', { url: GW, token: 'x' });
    const onFocus = vi.fn();
    render(
      <div onFocusCapture={onFocus}>
        <PsmTab {...props({ focused: false })} />
      </div>,
    );
    frame().focus();
    onFocus.mockClear();
    fireEvent.blur(window);
    expect(onFocus).toHaveBeenCalledOnce();
  });

  it('offers the browser when the gateway refuses frames', async () => {
    const user = userEvent.setup();
    render(<PsmTab {...props({ framed: false, status: 'closed' })} />);
    expect(frame()).toBeNull();
    expect(posts).toHaveLength(0);
    expect(screen.getByText(t('psm.framing_refused'))).toBeTruthy();
    await user.click(screen.getByRole('button', { name: new RegExp(t('psm.open_in_browser')) }));
    expect(mocks.psmOpenInBrowser).toHaveBeenCalledWith('psm-1');
    expect(screen.getByText(t('psm.opened_in_browser'))).toBeTruthy();
    expect(screen.queryByRole('button', { name: new RegExp(t('psm.open_in_browser')) })).toBeNull();
  });

  it('shows the error of the browser fallback with Reload', async () => {
    const user = userEvent.setup();
    mocks.psmOpenInBrowser.mockRejectedValue(new Error('expired'));
    const p = props({ framed: false, status: 'closed' });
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
    const p = props({ url: undefined, framed: undefined, status: 'error', attempt: 0 });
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
  const [status, setStatus] = useState('connecting');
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
  it('asks before closing once the gateway session is shown', async () => {
    const user = userEvent.setup();
    const closed = vi.fn();
    putPsmRequest('psm-1', { url: GW, token: 'x' });
    render(
      <AskProvider>
        <Wired onClosed={closed} />
      </AskProvider>,
    );
    Object.defineProperty(frame(), 'contentWindow', { get: () => null });
    fireEvent.load(frame());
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
    const tab: SessionTab = { kind: 'psm', tabId: 'psm-1', connectionId: 'c', title: 'srv01 (PSM)', status: 'connected', tenant: 'acme', url: GW, framed: true };
    expect(canDetach(tab)).toBe(false);
    expect(detachUnavailable(tab)).toBe(t('tiles.detach_unavailable_psm'));
    const items = tabMenuItems(insertTab(initialLayout(), 'psm-1'), tab, { split: vi.fn(), moveTo: vi.fn(), detach: vi.fn(), attach: vi.fn(), close: vi.fn() });
    const detach = items.find((i) => i.label === t('common.detach'))!;
    expect(detach.disabled).toBe(true);
    expect(detach.title).toBe(t('tiles.detach_unavailable_psm'));
  });
});
