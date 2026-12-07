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
  // Fetched once per module (cached): the same layouts for every test.
  mocks.keyboardInfo.mockResolvedValue({ detected: 0x40c, layouts: [{ id: 0x40c, name: 'French' }, { id: 0x409, name: 'US' }] });
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function setup(
  props: { status?: string; display?: boolean; keyboard?: 'scancode' | 'unicode'; serverLayout?: number; onKeyboard?: (m: string) => void; onServerLayout?: (id: number) => void } = {},
) {
  const view = createRef<RdpViewHandle>() as React.MutableRefObject<RdpViewHandle | null>;
  const handle = { ctrlAltDel: vi.fn(), typeText: vi.fn(), focus: vi.fn(), refreshSize: vi.fn() };
  view.current = handle;
  render(
    <RdpToolbar
      title="srv01"
      status={props.status ?? 'connected'}
      view={view}
      keyboard={props.keyboard ?? 'scancode'}
      onKeyboard={props.onKeyboard ?? (() => {})}
      serverLayout={props.serverLayout ?? 0}
      onServerLayout={props.onServerLayout ?? (() => {})}
      display={props.display}
    >
      <button>Disconnect</button>
    </RdpToolbar>,
  );
  return handle;
}

const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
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

  it('offers the keyboard modes as an explicit choice, each with what it means', async () => {
    const onKeyboard = vi.fn();
    const view = setup({ onKeyboard });
    await openMenu();
    // The item says the current mode; its submenu holds the two choices.
    await userEvent.click(screen.getByRole('menuitem', { name: new RegExp(`${t('rdp.keyboard')}.*${t('rdp.keyboard_mode_physical')}`) }));
    const physical = screen.getByRole('menuitemradio', { name: new RegExp(escape(t('rdp.keyboard_physical_keys'))) });
    const typed = screen.getByRole('menuitemradio', { name: new RegExp(escape(t('rdp.keyboard_typed_characters'))) });
    expect(physical.getAttribute('aria-checked')).toBe('true');
    expect(typed.getAttribute('aria-checked')).toBe('false');
    expect(physical.textContent).toContain(t('rdp.keyboard_physical_keys_hint'));
    expect(typed.textContent).toContain(t('rdp.keyboard_typed_characters_hint'));
    // No server layout choice in physical keys mode.
    expect(screen.queryByText(t('rdp.server_layout_heading'))).toBeNull();
    await userEvent.click(typed);
    expect(onKeyboard).toHaveBeenCalledWith('unicode');
    expect(view.focus).toHaveBeenCalled();
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('does not switch when the current mode is chosen again', async () => {
    const onKeyboard = vi.fn();
    setup({ onKeyboard });
    await openMenu();
    await userEvent.click(screen.getByRole('menuitem', { name: new RegExp(t('rdp.keyboard')) }));
    await userEvent.click(screen.getByRole('menuitemradio', { name: new RegExp(escape(t('rdp.keyboard_physical_keys'))) }));
    expect(onKeyboard).not.toHaveBeenCalled();
  });

  it('shows the server layouts next to the characters mode', async () => {
    const onServerLayout = vi.fn();
    setup({ keyboard: 'unicode', serverLayout: 0x40c, onServerLayout });
    await openMenu();
    await userEvent.click(screen.getByRole('menuitem', { name: new RegExp(t('rdp.keyboard_mode_characters')) }));
    expect(screen.getByRole('menuitemradio', { name: new RegExp(escape(t('rdp.keyboard_typed_characters'))) }).getAttribute('aria-checked')).toBe('true');
    expect(screen.getByText(t('rdp.server_layout_heading'))).toBeTruthy();
    expect(screen.getByRole('menuitemradio', { name: 'French' }).getAttribute('aria-checked')).toBe('true');
    await userEvent.click(screen.getByRole('menuitemradio', { name: 'US' }));
    expect(onServerLayout).toHaveBeenCalledWith(0x409);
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
