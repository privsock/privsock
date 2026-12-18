import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { api as Api, Settings } from '../../api';
import { t } from '../../i18n';
import type { Fake } from '../../test/fakeDbApi';
import { ToastProvider } from '../Toasts';
import SettingsDialog from './SettingsDialog';

type AppApi = typeof Api;
const fake = vi.hoisted(() => ({ api: undefined as unknown as Fake<AppApi> }));
vi.mock('../../api', async (orig) => {
  const { makeFake } = await import('../../test/fakeDbApi');
  fake.api = makeFake<AppApi>('api');
  return { ...(await orig<typeof import('../../api')>()), api: fake.api.api };
});

const base = (extra: Partial<Settings> = {}) =>
  ({ theme: 'dark', language: '', closeToTray: true, trayNoticeDismissed: false, confirmCloseSession: true, freerdpPath: '', proxyMode: 'system', proxyUrl: '', proxyBypass: '', ...extra }) as Settings;

let saveSettings: ReturnType<typeof vi.fn>;
beforeEach(() => {
  saveSettings = vi.fn().mockResolvedValue(undefined);
  fake.api.reset({
    keyboardInfo: vi.fn().mockResolvedValue({ layouts: [], detected: 0 }),
    detectFreeRDP: vi.fn().mockResolvedValue('/usr/bin/sdl-freerdp3'),
    settings: vi.fn().mockResolvedValue(base()),
    saveSettings,
  });
});
afterEach(cleanup);

function setup(settings: Settings) {
  const onSaved = vi.fn();
  render(
    <ToastProvider>
      <SettingsDialog settings={settings} version="v1" rdpEmbedded onClose={() => {}} onSaved={onSaved} />
    </ToastProvider>,
  );
  return { onSaved };
}
const save = () => act(async () => fireEvent.click(screen.getByRole('button', { name: t('dialogs.save') })));

describe('SettingsDialog', () => {
  it('saves the fields edited here over the settings as saved now', async () => {
    const { onSaved } = setup(base());
    // Meanwhile, "Don't ask again" of a close confirmation and the tray notice's "Don't show again".
    fake.api.set({ settings: vi.fn().mockResolvedValue(base({ confirmCloseSession: false, trayNoticeDismissed: true })) });
    fireEvent.click(screen.getByRole('checkbox', { name: t('dialogs.close_to_tray') }));
    await save();
    const expected = base({ closeToTray: false, confirmCloseSession: false, trayNoticeDismissed: true });
    expect(saveSettings).toHaveBeenCalledWith(expected);
    expect(onSaved).toHaveBeenCalledWith(expected);
  });

  it('keeps the dialog open with the reason when saving fails', async () => {
    saveSettings.mockRejectedValue(new Error('disk full'));
    const { onSaved } = setup(base());
    await save();
    expect(await screen.findByText('disk full')).toBeTruthy();
    expect(onSaved).not.toHaveBeenCalled();
    expect((screen.getByRole('button', { name: t('dialogs.save') }) as HTMLButtonElement).disabled).toBe(false);
  });

  it('Defaults resets the options but keeps the proxy and the user content', async () => {
    fake.api.set({ defaultSettings: vi.fn().mockResolvedValue(base({ closeToTray: true, theme: 'dark' })) });
    const opened = base({ closeToTray: false, theme: 'light', proxyMode: 'manual', proxyUrl: 'http://proxy:3128' });
    fake.api.set({ settings: vi.fn().mockResolvedValue(opened) });
    setup(opened);
    await act(async () => fireEvent.click(screen.getByRole('button', { name: t('dialogs.defaults') })));
    expect((screen.getByRole('checkbox', { name: t('dialogs.close_to_tray') }) as HTMLInputElement).checked).toBe(true);
    await save();
    expect(saveSettings).toHaveBeenCalledWith(expect.objectContaining({ closeToTray: true, theme: 'dark', proxyMode: 'manual', proxyUrl: 'http://proxy:3128' }));
  });

  it('says why the defaults could not be read', async () => {
    fake.api.set({ defaultSettings: vi.fn().mockRejectedValue(new Error('backend gone')) });
    setup(base());
    fireEvent.click(screen.getByRole('button', { name: t('dialogs.defaults') }));
    expect(await screen.findByText('backend gone')).toBeTruthy();
  });

  it('shows only the latest external client detection', async () => {
    let first!: (v: string) => void;
    const detectFreeRDP = vi.fn().mockReturnValueOnce(new Promise<string>((r) => (first = r))).mockResolvedValue('/opt/new-client');
    fake.api.set({ detectFreeRDP });
    setup(base({ rdpClient: 'external' }));
    fireEvent.click(screen.getByRole('tab', { name: t('dialogs.tab_rdp') }));
    fireEvent.click(screen.getByRole('button', { name: t('dialogs.detect') }));
    expect(await screen.findByText('/opt/new-client')).toBeTruthy();
    await act(async () => first('/usr/bin/old-client'));
    await waitFor(() => expect(screen.queryByText('/usr/bin/old-client')).toBeNull());
    expect(screen.getByText('/opt/new-client')).toBeTruthy();
  });
});
