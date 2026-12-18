import { act, cleanup, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, type Settings, type ViewerInfo } from '../api';
import { AskProvider } from '../components/Ask';
import TerminalTab from '../components/TerminalTab';
import { asFake, deferred } from '../test/fakeApi';
import DetachedTerminal from './DetachedTerminal';

vi.mock('../api', async (orig) => {
  const actual = await orig<typeof import('../api')>();
  const { createFakeApi } = await import('../test/fakeApi');
  return { ...actual, api: createFakeApi(actual.api) };
});
// xterm needs a real layout: a fake terminal records its options.
const terms = vi.hoisted(() => [] as { options: Record<string, unknown> }[]);
vi.mock('@xterm/xterm', () => ({
  Terminal: class {
    cols = 80;
    rows = 24;
    options: Record<string, unknown> = {};
    constructor() {
      terms.push(this);
    }
    open() {}
    loadAddon() {}
    focus() {}
    dispose() {}
    write() {}
    onData() {
      return { dispose() {} };
    }
    onResize() {
      return { dispose() {} };
    }
  },
}));
vi.mock('@xterm/addon-fit', () => ({ FitAddon: class { fit() {} } }));
vi.mock('@xterm/addon-web-links', () => ({ WebLinksAddon: class {} }));

const fake = asFake(api);
const settings = { terminalFont: 'monospace', terminalFontSize: 14, theme: 'dark', terminalTheme: '', terminalThemes: [] } as unknown as Settings;

beforeEach(() => {
  terms.length = 0;
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
  fake.sshClose.mockResolvedValue(undefined);
  fake.sshResize.mockResolvedValue(undefined);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const renderTab = (onStatus = vi.fn()) => render(<TerminalTab tabId="ssh-1" connectionId="c1" title="srv01" active settings={settings} onStatus={onStatus} />);

describe('TerminalTab lifecycle', () => {
  it('closes a session whose start answers after the tab was closed', async () => {
    const start = deferred<void>();
    fake.sshStart.mockReturnValue(start.promise);
    const { unmount } = renderTab();
    unmount();
    // Closed while connecting: the backend did not know the session yet.
    expect(fake.sshClose).toHaveBeenCalledTimes(1);
    await act(async () => start.resolve());
    expect(fake.sshClose).toHaveBeenCalledTimes(2);
    expect(fake.sshClose).toHaveBeenLastCalledWith('ssh-1');
  });

  it('stays closed when the session ends before its start answers', async () => {
    const start = deferred<void>();
    fake.sshStart.mockReturnValue(start.promise);
    const onStatus = vi.fn();
    renderTab(onStatus);
    await act(async () => fake.$bus.emit('ssh:closed', 'ssh-1', 'Connection refused'));
    await act(async () => start.resolve());
    expect(onStatus).toHaveBeenLastCalledWith('ssh-1', 'closed');
    expect(onStatus).not.toHaveBeenCalledWith('ssh-1', 'connected');
  });

  it('shows connected once started', async () => {
    fake.sshStart.mockResolvedValue(undefined);
    const onStatus = vi.fn();
    renderTab(onStatus);
    await act(async () => {});
    expect(onStatus).toHaveBeenLastCalledWith('ssh-1', 'connected');
  });
});

describe('DetachedTerminal settings', () => {
  it('follows the settings changed after it opened', async () => {
    const info: ViewerInfo = { kind: 'ssh', sessionId: 'ssh-9', url: '', protocol: 'ssh', title: 'srv09', width: 800, height: 600 };
    fake.settings.mockResolvedValue(settings);
    fake.sshScrollback.mockResolvedValue({ data: '', end: 0 });
    render(
      <AskProvider>
        <DetachedTerminal info={info} />
      </AskProvider>,
    );
    await act(async () => {});
    fake.settings.mockResolvedValue({ ...settings, theme: 'light', terminalFontSize: 18 });
    await act(async () => fake.$bus.emit('settings:changed'));
    expect(document.documentElement.dataset.theme).toBe('light');
    expect(terms[0].options.fontSize).toBe(18);
  });
});
