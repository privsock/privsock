import { act, cleanup, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, type Settings, type ViewerInfo } from '../api';
import { asFake } from '../test/fakeApi';
import ViewerRoot from './ViewerRoot';

vi.mock('../api', async (orig) => {
  const actual = await orig<typeof import('../api')>();
  const { createFakeApi } = await import('../test/fakeApi');
  return { ...actual, api: createFakeApi(actual.api) };
});
vi.mock('@wailsio/runtime', () => ({ Window: { IsFullscreen: () => Promise.resolve(false) }, Events: { On: () => () => {} }, Clipboard: {} }));
vi.mock('../filedrop', () => ({ isFileDrag: () => false, useFileDrop: () => {} }));

const fake = asFake(api);

class FakeSocket {
  static OPEN = 1;
  readyState = 0;
  send() {}
  close() {}
}

beforeEach(() => {
  vi.stubGlobal('WebSocket', FakeSocket);
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({} as unknown as CanvasRenderingContext2D);
  fake.keyboardInfo.mockResolvedValue({ detected: 0, layouts: [] });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const info: ViewerInfo = { kind: 'rdp', sessionId: 's1', url: 'ws://127.0.0.1/x', protocol: 'rdp', title: 'srv01', width: 800, height: 600 };
const settings = (over: Partial<Settings>) => ({ theme: 'dark', rdpKeyboard: 'scancode', rdpKeyboardLayout: '', ...over }) as Settings;

describe('ViewerRoot (detached remote desktop)', () => {
  it('follows the settings changed after it opened', async () => {
    fake.settings.mockResolvedValue(settings({ theme: 'dark' }));
    render(<ViewerRoot info={info} />);
    await act(async () => {});
    expect(document.documentElement.dataset.theme).toBe('dark');

    fake.settings.mockResolvedValue(settings({ theme: 'light' }));
    await act(async () => fake.$bus.emit('settings:changed'));
    expect(document.documentElement.dataset.theme).toBe('light');
  });

  it('stops listening once closed', async () => {
    fake.settings.mockResolvedValue(settings({}));
    const { unmount } = render(<ViewerRoot info={info} />);
    await act(async () => {});
    expect(fake.$bus.count('settings:changed')).toBe(1);
    unmount();
    expect(fake.$bus.count('settings:changed')).toBe(0);
  });
});
