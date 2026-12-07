import { cleanup, render, screen } from '@testing-library/react';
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

beforeEach(() => {
  mocks.keyboardInfo.mockResolvedValue({ detected: 0x40c, layouts: [] });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function setup(props: { status?: string; display?: boolean; onKeyboard?: (m: string) => void } = {}) {
  const view = createRef<RdpViewHandle>() as React.MutableRefObject<RdpViewHandle | null>;
  const handle = { ctrlAltDel: vi.fn(), typeText: vi.fn(), focus: vi.fn(), refreshSize: vi.fn() };
  view.current = handle;
  render(
    <RdpToolbar
      title="srv01"
      status={props.status ?? 'connected'}
      view={view}
      keyboard="scancode"
      onKeyboard={props.onKeyboard ?? (() => {})}
      serverLayout={0}
      onServerLayout={() => {}}
      display={props.display}
    >
      <button>Disconnect</button>
    </RdpToolbar>,
  );
  return handle;
}

const openMenu = () => userEvent.click(screen.getByRole('button', { name: t('rdp.session_options') }));

describe('RdpToolbar', () => {
  it('shows Ctrl+Alt+Del and the caller actions as buttons with accessible names', async () => {
    const view = setup();
    await userEvent.click(screen.getByRole('button', { name: t('rdp.send_ctrl_alt_del') }));
    expect(view.ctrlAltDel).toHaveBeenCalledOnce();
    expect(screen.getByRole('button', { name: 'Disconnect' })).toBeTruthy();
    // The session options are not in the bar itself.
    expect(screen.queryByRole('button', { name: t('rdp.refresh_resolution') })).toBeNull();
  });

  it('keeps the session options in the "…" menu and closes it after an action', async () => {
    const view = setup();
    await openMenu();
    await userEvent.click(screen.getByRole('menuitem', { name: t('rdp.refresh_resolution') }));
    expect(view.refreshSize).toHaveBeenCalledOnce();
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('switches the keyboard mode from the menu', async () => {
    const onKeyboard = vi.fn();
    setup({ onKeyboard });
    await openMenu();
    await userEvent.click(screen.getByRole('menuitem', { name: t('rdp.keyboard_physical') }));
    expect(onKeyboard).toHaveBeenCalledWith('unicode');
  });

  it('disables Resolution when the server has no dynamic resolution', async () => {
    setup({ display: false });
    await openMenu();
    const item = screen.getByRole('menuitem', { name: new RegExp(t('rdp.refresh_resolution')) }) as HTMLButtonElement;
    expect(item.disabled).toBe(true);
  });

  it('disables the session actions until connected', async () => {
    setup({ status: 'connecting' });
    expect((screen.getByRole('button', { name: t('rdp.send_ctrl_alt_del') }) as HTMLButtonElement).disabled).toBe(true);
    await openMenu();
    expect((screen.getByRole('menuitem', { name: t('rdp.type_clipboard') }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('closes the menu with Escape, focus back on its button', async () => {
    setup();
    await openMenu();
    expect(screen.getByRole('menu')).toBeTruthy();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('menu')).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: t('rdp.session_options') }));
  });
});
