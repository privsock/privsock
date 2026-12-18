// The notifications panel over the window's own history, fed by the toasts
// (ToastProvider), in French and English: filters combined with the search,
// copy of an entry / of the shown list through the api, a failing copy
// reported in the history itself, clear with confirmation, Escape order and
// the focus given back.
import { act, cleanup, screen, within } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import { t } from '../i18n';
import { asFake } from '../test/fakeApi';
import { eachLanguage, renderUI, resetNotices, tr } from '../test/render';
import { plain } from '../testText';
import NotificationsPanel from './NotificationsPanel';
import { formatNotice, notices } from './notifications';
import { useToast } from './Toasts';

vi.mock('../api', async (orig) => {
  const actual = await orig<typeof import('../api')>();
  const { createFakeApi } = await import('../test/fakeApi');
  return { ...actual, api: createFakeApi(actual.api) };
});

const fake = asFake(api);

/** The header's bell and the panel, with a button raising toasts (as the sessions do). */
function Shell() {
  const [open, setOpen] = useState(false);
  const toast = useToast();
  return (
    <>
      <button onClick={() => setOpen((o) => !o)}>bell</button>
      <button onClick={() => toast('error', 'Unable to connect to srv1', 'connection refused', { source: 'srv1' })}>fail</button>
      <button onClick={() => toast('warning', 'Access rejected: db1')}>warn</button>
      <button onClick={() => toast('info', 'srv2', 'Dynamic resolution unavailable', { source: 'srv2' })}>inform</button>
      <button onClick={() => toast('success', 'Settings saved')}>save</button>
      {open && <NotificationsPanel onClose={() => setOpen(false)} />}
    </>
  );
}

const aside = () => screen.getByRole('complementary', { name: t('notifications.title') });
const titles = () => within(aside()).queryAllByRole('listitem').map((li) => li.querySelector('.notice-title')!.textContent);
const search = () => within(aside()).getByRole('textbox', { name: t('notifications.search') });

beforeEach(() => {
  resetNotices();
  notices.setOpen(false);
  fake.copy.mockResolvedValue(undefined);
});
afterEach(() => cleanup());

async function setup() {
  const view = renderUI(<Shell />);
  for (const name of ['fail', 'warn', 'inform', 'save']) await view.user.click(screen.getByRole('button', { name }));
  expect(notices.get().unread).toBe(4);
  await view.user.click(screen.getByRole('button', { name: 'bell' }));
  return view;
}

eachLanguage(['fr', 'en'], () => {
  describe('notifications panel', () => {
    it('reads the toasts of the session, combines a filter with the search, and says why the list is empty', async () => {
      const { user } = await setup();
      expect(notices.get().unread).toBe(0);
      expect(titles()).toEqual(['Settings saved', 'srv2', 'Access rejected: db1', 'Unable to connect to srv1']);

      // A toast raised while it is open is read at once.
      await user.click(screen.getByRole('button', { name: 'save' }));
      expect(titles()).toHaveLength(5);
      expect(notices.get().unread).toBe(0);

      await user.click(within(aside()).getByRole('button', { name: t('notifications.filter_info') }));
      expect(titles()).toEqual(['Settings saved', 'Settings saved', 'srv2']);
      // The search applies within the filter, ignoring blanks around it and the case.
      await user.type(search(), '  SRV2 ');
      expect(titles()).toEqual(['srv2']);
      await user.click(within(aside()).getByRole('button', { name: t('notifications.filter_errors') }));
      expect(titles()).toEqual([]);
      expect(within(aside()).getByText(tr('notifications.no_match'))).toBeTruthy();
      // Nothing shown: nothing to copy.
      expect((within(aside()).getByRole('button', { name: t('notifications.copy_all') }) as HTMLButtonElement).disabled).toBe(true);
      await user.click(within(aside()).getByRole('button', { name: t('notifications.filter_all') }));
      expect(titles()).toEqual(['srv2']);
    });

    it('copies the shown list oldest first, an entry alone, and reports a copy that fails', async () => {
      const { user } = await setup();
      const [error, warning] = notices.get().entries;
      await user.click(within(aside()).getByRole('button', { name: t('notifications.filter_warnings') }));
      await user.click(within(aside()).getByRole('button', { name: t('notifications.filter_all') }));
      await user.type(search(), 'srv1');
      await user.click(within(aside()).getByRole('button', { name: t('notifications.copy_all') }));
      expect(fake.copy).toHaveBeenLastCalledWith(formatNotice(error));
      expect(formatNotice(error)).toMatch(/^\[\d{4}-\d\d-\d\d \d\d:\d\d:\d\d\] ERROR srv1 — Unable to connect to srv1\nconnection refused$/);

      await user.clear(search());
      await user.click(within(aside()).getAllByRole('listitem')[2].querySelector<HTMLButtonElement>('.notice-copy')!);
      expect(fake.copy).toHaveBeenLastCalledWith(formatNotice(warning));
      expect(formatNotice(warning)).toMatch(/\] WARNING Access rejected: db1$/);

      // The clipboard refuses: the failure is a toast, so it lands in the list too.
      fake.copy.mockRejectedValueOnce(new Error('clipboard busy'));
      await user.click(within(aside()).getByRole('button', { name: t('notifications.copy_all') }));
      expect(titles()[0]).toBe(t('common.copy_failed'));
      expect(notices.get().entries.at(-1)).toMatchObject({ kind: 'error', title: t('common.copy_failed'), detail: 'clipboard busy' });
    });

    it('clears after confirmation, with the count in the message', async () => {
      const { user } = await setup();
      await user.click(within(aside()).getByRole('button', { name: t('notifications.clear') }));
      const dialog = screen.getByRole('dialog', { name: t('notifications.clear') });
      expect(plain(dialog.textContent!)).toContain(plain(t('notifications.clear_message', { n: 4 })));
      await user.click(within(dialog).getByRole('button', { name: t('common.cancel') }));
      expect(titles()).toHaveLength(4);
      await user.click(within(aside()).getByRole('button', { name: t('notifications.clear') }));
      await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: t('notifications.clear') }));
      expect(notices.get().entries).toEqual([]);
      expect(within(aside()).getByText(tr('notifications.empty'))).toBeTruthy();
      expect((within(aside()).getByRole('button', { name: t('notifications.clear') }) as HTMLButtonElement).disabled).toBe(true);
    });
  });
});

describe('notifications panel keyboard', () => {
  it('Escape clears the search, then closes the panel and gives the focus back to the bell', async () => {
    const { user } = await setup();
    const bell = screen.getByRole('button', { name: 'bell' });
    expect(document.activeElement).toBe(search());
    await user.type(search(), 'db1');
    expect(titles()).toEqual(['Access rejected: db1']);
    await user.keyboard('{Escape}');
    expect((search() as HTMLInputElement).value).toBe('');
    expect(titles()).toHaveLength(4);
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('complementary')).toBeNull();
    expect(document.activeElement).toBe(bell);
    // Closed again: new toasts are unread.
    await user.click(screen.getByRole('button', { name: 'fail' }));
    expect(notices.get().unread).toBe(1);
  });

  it('keeps the filter and the search of an open panel when entries arrive', async () => {
    const { user } = await setup();
    await user.click(within(aside()).getByRole('button', { name: t('notifications.filter_errors') }));
    await user.type(search(), 'srv');
    expect(titles()).toEqual(['Unable to connect to srv1']);
    act(() => void notices.add({ kind: 'error', title: 'srv9 down' }));
    act(() => void notices.add({ kind: 'info', title: 'srv9 back' }));
    expect(titles()).toEqual(['srv9 down', 'Unable to connect to srv1']);
    expect(within(aside()).getByRole('button', { name: t('notifications.filter_errors') }).getAttribute('aria-pressed')).toBe('true');
  });
});
