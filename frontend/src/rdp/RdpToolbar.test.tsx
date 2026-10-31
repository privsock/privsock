import { act, cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createRef } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { t } from '../i18n';
import { RdpToolbar } from './RdpTab';
import type { RdpViewHandle } from './RdpView';

const mocks = vi.hoisted(() => ({
  keyboardInfo: vi.fn(),
  clipboardText: vi.fn(),
  openDropFolder: vi.fn(),
}));
vi.mock('../api', async (orig) => ({ ...(await orig<typeof import('../api')>()), api: mocks }));

// jsdom has no layout: the toolbar's room and the widths of its parts are set
// by the test (every button 100 px, the options group 600 px).
let room = 2000;
let observers: (() => void)[] = [];
beforeEach(() => {
  room = 2000;
  observers = [];
  mocks.keyboardInfo.mockResolvedValue({ detected: 0x40c, layouts: [] });
  vi.stubGlobal(
    'ResizeObserver',
    class {
      constructor(private cb: () => void) {
        observers.push(() => this.cb());
      }
      observe() {}
      disconnect() {}
    },
  );
  vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockImplementation(function (this: HTMLElement) {
    if (this.classList.contains('rdp-options')) return 600;
    return this.tagName === 'BUTTON' ? 100 : 0;
  });
  vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) {
    return this.classList.contains('rdp-toolbar') ? room : 0;
  });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

function setup() {
  const view = createRef<RdpViewHandle>() as React.MutableRefObject<RdpViewHandle | null>;
  const handle = { ctrlAltDel: vi.fn(), typeText: vi.fn(), focus: vi.fn(), refreshSize: vi.fn() };
  view.current = handle;
  render(
    <RdpToolbar title="srv01" status="connected" view={view} keyboard="scancode" onKeyboard={() => {}} serverLayout={0} onServerLayout={() => {}}>
      <button>Disconnect</button>
    </RdpToolbar>,
  );
  return handle;
}

const resize = (w: number) =>
  act(() => {
    room = w;
    observers.forEach((o) => o());
  });

describe('RdpToolbar', () => {
  it('shows the options inline when there is room', () => {
    setup();
    expect(screen.queryByTitle(t('rdp.session_options'))).toBeNull();
    expect(document.querySelector('.rdp-options')!.classList.contains('measure')).toBe(false);
  });

  it('moves the options into the "…" menu when the window is narrow, and back', async () => {
    const view = setup();
    resize(700);
    const options = document.querySelector('.rdp-options')!;
    expect(options.classList.contains('measure')).toBe(true);
    expect(options.hasAttribute('inert')).toBe(true);

    await userEvent.click(screen.getByTitle(t('rdp.session_options')));
    const item = screen.getByRole('menuitem', { name: t('rdp.refresh_resolution') });
    await userEvent.click(item);
    expect(view.refreshSize).toHaveBeenCalledOnce();
    expect(screen.queryByRole('menu')).toBeNull(); // closed after the action

    resize(2000);
    expect(screen.queryByTitle(t('rdp.session_options'))).toBeNull();
    expect(options.classList.contains('measure')).toBe(false);
  });

  it('closes the menu with Escape', async () => {
    setup();
    resize(700);
    await userEvent.click(screen.getByTitle(t('rdp.session_options')));
    expect(screen.getByRole('menu')).toBeTruthy();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('menu')).toBeNull();
  });
});
