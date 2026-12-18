import { act, cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Settings, ViewerInfo } from '../api';
import { AskProvider } from '../components/Ask';
import TerminalTab from '../components/TerminalTab';
import { t } from '../i18n';
import DetachedTerminal from './DetachedTerminal';
import { plain } from '../testText';

// xterm needs a real layout: a fake terminal records what it is given.
const terms = vi.hoisted(() => [] as { written: string[]; dataCb?: (d: string) => void; resizeCb?: (s: { cols: number; rows: number }) => void }[]);
vi.mock('@xterm/xterm', () => ({
  Terminal: class {
    cols = 80;
    rows = 24;
    options: Record<string, unknown> = {};
    rec: (typeof terms)[number] = { written: [] };
    constructor() {
      terms.push(this.rec);
    }
    open() {}
    loadAddon() {}
    focus() {}
    dispose() {}
    write(b: Uint8Array | string) {
      this.rec.written.push(typeof b === 'string' ? b : new TextDecoder().decode(b));
    }
    onData(cb: (d: string) => void) {
      this.rec.dataCb = cb;
      return { dispose() {} };
    }
    onResize(cb: (s: { cols: number; rows: number }) => void) {
      this.rec.resizeCb = cb;
      return { dispose() {} };
    }
  },
}));
vi.mock('@xterm/addon-fit', () => ({ FitAddon: class { fit() {} } }));
vi.mock('@xterm/addon-web-links', () => ({ WebLinksAddon: class {} }));

const listeners = vi.hoisted(() => new Map<string, (...args: unknown[]) => void>());
const mocks = vi.hoisted(() => ({
  on: vi.fn((name: string, cb: (...args: unknown[]) => void) => {
    listeners.set(name, cb);
    return () => {};
  }),
  settings: vi.fn(),
  sshStart: vi.fn(),
  sshWrite: vi.fn(),
  sshResize: vi.fn(),
  sshClose: vi.fn(),
  sshScrollback: vi.fn(),
  sessionAttach: vi.fn(),
  setConfirmCloseSession: vi.fn(),
}));
vi.mock('../api', async (orig) => ({ ...(await orig<typeof import('../api')>()), api: mocks }));

const settings = { terminalFont: 'monospace', terminalFontSize: 14, theme: 'dark', terminalTheme: '', terminalThemes: [], confirmCloseSession: true } as unknown as Settings;
/** Buttons of the dialog's footer (the title bar has its own close button). */
const footer = () => within(document.querySelector<HTMLElement>('.modal-footer')!);
const b64 = (s: string) => btoa(s);
const emit = (name: string, ...args: unknown[]) => act(() => listeners.get(name)?.(...args));

beforeAll(() => {
  if (!('ResizeObserver' in globalThis)) {
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
  }
});
beforeEach(() => {
  terms.length = 0;
  for (const m of Object.values(mocks)) if (m !== mocks.on) m.mockReset();
  mocks.sshStart.mockResolvedValue(undefined);
  mocks.sshWrite.mockResolvedValue(undefined);
  mocks.sshResize.mockResolvedValue(undefined);
  mocks.sshClose.mockResolvedValue(undefined);
  mocks.settings.mockResolvedValue(settings);
  mocks.setConfirmCloseSession.mockResolvedValue(undefined);
});
afterEach(cleanup);

describe('TerminalTab session bar', () => {
  const tab = (p: Partial<React.ComponentProps<typeof TerminalTab>> = {}) => {
    const props = { tabId: 'ssh-1', connectionId: 'c1', title: 'srv01', active: true, settings, onStatus: vi.fn(), onDetach: vi.fn(), onAttach: vi.fn(), onClose: vi.fn(), ...p };
    const r = render(<TerminalTab {...props} />);
    return { ...props, ...r };
  };

  it('offers Detach once connected, and Disconnect', async () => {
    const p = tab();
    const detach = screen.getByRole('button', { name: t('common.detach') }) as HTMLButtonElement;
    expect(detach.disabled).toBe(true);
    await act(async () => {});
    expect(mocks.sshStart).toHaveBeenCalledWith('ssh-1', 'c1', 80, 24);
    expect(detach.disabled).toBe(false);
    await userEvent.click(detach);
    expect(p.onDetach).toHaveBeenCalledOnce();
    await userEvent.click(screen.getByRole('button', { name: t('rdp.disconnect') }));
    expect(p.onClose).toHaveBeenCalledOnce();
  });

  it('shows a notice with Reattach while detached, and leaves the size to the other window', async () => {
    const p = tab({ detached: true });
    await act(async () => {});
    expect(screen.getByText(plain(t('rdp.session_displayed_in_separate')))).toBeTruthy();
    expect(screen.queryByRole('button', { name: t('common.detach') })).toBeNull();
    mocks.sshResize.mockClear();
    terms[0].resizeCb?.({ cols: 100, rows: 30 });
    expect(mocks.sshResize).not.toHaveBeenCalled();
    // The output keeps coming into the tab's terminal.
    await emit('ssh:data', 'ssh-1', b64('still here'), 10);
    expect(terms[0].written.join('')).toContain('still here');
    await userEvent.click(screen.getByRole('button', { name: t('rdp.reattach') }));
    expect(p.onAttach).toHaveBeenCalledOnce();
  });
});

describe('DetachedTerminal', () => {
  const info: ViewerInfo = { kind: 'ssh', sessionId: 'ssh-9', url: '', protocol: 'ssh', title: 'srv09', width: 800, height: 600 };
  const renderWindow = () =>
    render(
      <AskProvider>
        <DetachedTerminal info={info} />
      </AskProvider>,
    );

  it('joins the running session: scrollback then live output, input and size to the session', async () => {
    let resolve!: (v: { data: string; end: number }) => void;
    mocks.sshScrollback.mockReturnValue(new Promise((r) => (resolve = r)));
    renderWindow();
    await act(async () => {});
    expect(mocks.sshStart).not.toHaveBeenCalled(); // no new connection
    // Output arriving while the scrollback is fetched.
    await emit('ssh:data', 'ssh-9', b64('lo!'), 8);
    await act(async () => resolve({ data: b64('$ hello'), end: 7 }));
    expect(terms[0].written.join('')).toBe('$ hello!');
    expect(mocks.sshResize).toHaveBeenCalledWith('ssh-9', 80, 24);
    terms[0].dataCb?.('ls\r');
    expect(mocks.sshWrite).toHaveBeenCalledWith('ssh-9', 'ls\r');
    // Reattach: the window closes, the tab shows the session.
    await userEvent.click(screen.getByRole('button', { name: t('rdp.reattach') }));
    expect(mocks.sessionAttach).toHaveBeenCalledWith('ssh-9');
  });

  it('asks before disconnecting a running session', async () => {
    mocks.sshScrollback.mockResolvedValue({ data: '', end: 0 });
    renderWindow();
    await act(async () => {});
    await userEvent.click(screen.getByRole('button', { name: t('rdp.disconnect') }));
    expect(screen.getByText(plain(t('app.close_session_message', { name: 'srv09' })))).toBeTruthy();
    await userEvent.click(footer().getByRole('button', { name: t('common.close') }));
    expect(mocks.sshClose).toHaveBeenCalledWith('ssh-9');
  });

  it('shows the end of the session', async () => {
    mocks.sshScrollback.mockRejectedValue(new Error('session closed'));
    renderWindow();
    await act(async () => {});
    expect(screen.getByText('session closed')).toBeTruthy();
  });
});
