// User actions that fail: an error toast, never an unhandled rejection.
import { act, cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createRef } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { t } from '../i18n';
import { useKeyboardInfo } from '../rdp/hooks';
import { RdpToolbar } from '../rdp/RdpToolbar';
import type { RdpViewHandle } from '../rdp/RdpView';
import { asFake } from '../test/fakeApi';
import { plain } from '../testText';
import { Menu } from './ContextMenu';
import { CopyButton } from './CopyButton';
import { runAction } from './runAction';
import { ToastProvider } from './Toasts';

vi.mock('../api', async (orig) => {
  const actual = await orig<typeof import('../api')>();
  const { createFakeApi } = await import('../test/fakeApi');
  return { ...actual, api: createFakeApi(actual.api) };
});

const fake = asFake(api);
afterEach(cleanup);

const errorToast = () => document.querySelector('.toast-error')?.textContent ?? '';

// First: the layouts are cached by the module once read.
describe('keyboard layouts', () => {
  it('are asked again after a failure (the failed answer is not kept)', async () => {
    fake.keyboardInfo.mockRejectedValueOnce(new Error('not ready')).mockResolvedValue({ detected: 0x40c, layouts: [{ id: 0x40c, name: 'French' }] });
    const seen: unknown[] = [];
    function Probe() {
      seen.push(useKeyboardInfo());
      return null;
    }
    const first = render(<Probe />);
    await act(async () => {});
    first.unmount();
    render(<Probe />);
    await act(async () => {});
    expect(seen.at(-1)).toEqual({ detected: 0x40c, layouts: [{ id: 0x40c, name: 'French' }] });
  });
});

describe('runAction', () => {
  it('turns a failure into an error toast, and never rejects', async () => {
    const toast = vi.fn();
    await runAction(toast, 'Save', async () => {
      throw new Error('disk full');
    });
    await runAction(toast, 'Sync', () => {
      throw new Error('offline');
    });
    expect(toast.mock.calls).toEqual([
      ['error', 'Save', 'disk full'],
      ['error', 'Sync', 'offline'],
    ]);
  });
});

describe('menus', () => {
  it('report a menu action that fails, titled with its label', async () => {
    render(
      <ToastProvider>
        <Menu items={[{ label: 'Open folder', onClick: () => Promise.reject(new Error('no such folder')) }]} onClose={() => {}} />
      </ToastProvider>,
    );
    await userEvent.click(screen.getByRole('menuitem', { name: 'Open folder' }));
    expect(errorToast()).toContain('Open folder');
    expect(errorToast()).toContain('no such folder');
  });

  it('report the exchange folder that cannot be opened (remote desktop session bar)', async () => {
    fake.keyboardInfo.mockResolvedValue({ detected: 0, layouts: [] });
    fake.openDropFolder.mockRejectedValue(new Error('folder missing'));
    const view = createRef<RdpViewHandle>();
    render(
      <ToastProvider>
        <RdpToolbar title="srv01" status="connected" view={view} keyboard="scancode" onKeyboard={() => {}} serverLayout={0} onServerLayout={() => {}} />
      </ToastProvider>,
    );
    await userEvent.click(screen.getByRole('button', { name: t('rdp.session_options') }));
    await userEvent.click(screen.getByRole('menuitem', { name: t('common.exchange_folder') }));
    expect(errorToast()).toContain('folder missing');
  });
});

describe('copy buttons', () => {
  it('report a copy that fails', async () => {
    fake.copy.mockRejectedValue(new Error('clipboard busy'));
    render(
      <ToastProvider>
        <CopyButton text="secret" title="Copy" />
      </ToastProvider>,
    );
    await userEvent.click(screen.getByRole('button', { name: 'Copy' }));
    expect(errorToast()).toContain(plain(t('common.copy_failed')));
    expect(errorToast()).toContain('clipboard busy');
  });
});
