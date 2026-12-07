import { act, cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { t } from '../i18n';
import { AskProvider } from './Ask';
import NotificationsPanel from './NotificationsPanel';
import { filterNotices, formatNotice, HISTORY_CAP, NoticeHistory } from './notifications';

const clip = vi.hoisted(() => ({ SetText: vi.fn(async (_: string) => {}) }));
vi.mock('@wailsio/runtime', () => ({ Clipboard: clip, Events: { On: vi.fn(() => () => {}) } }));
afterEach(() => {
  cleanup();
  clip.SetText.mockClear();
});

/** A history with an error, a warning, an info and a success. */
function sample() {
  const h = new NoticeHistory();
  h.add({ kind: 'error', title: 'Unable to connect to srv1', detail: 'connection refused', source: 'srv1', time: new Date(2026, 11, 7, 9, 5, 3).getTime() });
  h.add({ kind: 'warning', title: 'Access rejected: db1' });
  h.add({ kind: 'info', title: 'srv2', detail: 'Dynamic resolution unavailable', source: 'srv2' });
  h.add({ kind: 'success', title: 'Settings saved' });
  return h;
}

describe('NoticeHistory', () => {
  it('keeps the latest entries up to the cap', () => {
    const h = new NoticeHistory(3);
    for (let i = 1; i <= 5; i++) h.add({ kind: 'info', title: `n${i}` });
    expect(h.get().entries.map((n) => n.title)).toEqual(['n3', 'n4', 'n5']);
    expect(h.get().unread).toBe(3);
    expect(new NoticeHistory().get().entries).toEqual([]);
    expect(HISTORY_CAP).toBe(500);
  });

  it('counts the unread entries while closed, none while open', () => {
    const h = sample();
    expect(h.get().unread).toBe(4);
    h.setOpen(true);
    expect(h.get().unread).toBe(0);
    h.add({ kind: 'error', title: 'seen at once' });
    expect(h.get().unread).toBe(0);
    h.setOpen(false);
    h.add({ kind: 'error', title: 'later' });
    expect(h.get().unread).toBe(1);
    h.clear();
    expect(h.get()).toEqual({ entries: [], unread: 0 });
  });

  it('filters by kind and search, newest first', () => {
    const { entries } = sample().get();
    const titles = (f: Parameters<typeof filterNotices>[1], q = '') => filterNotices(entries, f, q).map((n) => n.title);
    expect(titles('all')).toEqual(['Settings saved', 'srv2', 'Access rejected: db1', 'Unable to connect to srv1']);
    expect(titles('errors')).toEqual(['Unable to connect to srv1']);
    expect(titles('warnings')).toEqual(['Access rejected: db1']);
    expect(titles('info')).toEqual(['Settings saved', 'srv2']);
    expect(titles('all', 'REFUSED')).toEqual(['Unable to connect to srv1']); // detail, any case
    expect(titles('all', 'srv2')).toEqual(['srv2']); // source
    expect(titles('errors', 'resolution')).toEqual([]);
  });

  it('formats an entry for the clipboard', () => {
    const [first] = sample().get().entries;
    expect(formatNotice(first)).toBe('[2026-12-07 09:05:03] ERROR srv1 — Unable to connect to srv1\nconnection refused');
  });
});

describe('NotificationsPanel', () => {
  function panel(h = sample()) {
    const onClose = vi.fn();
    render(
      <AskProvider>
        <NotificationsPanel history={h} onClose={onClose} />
      </AskProvider>,
    );
    return { h, onClose };
  }
  const items = () => within(screen.getByRole('list')).getAllByRole('listitem');

  it('lists the entries newest first with their time, source and detail, and reads them', () => {
    const { h } = panel();
    expect(screen.getByRole('complementary', { name: t('notifications.title') })).toBeTruthy();
    expect(items().map((li) => li.querySelector('.notice-title')!.textContent)).toEqual(['Settings saved', 'srv2', 'Access rejected: db1', 'Unable to connect to srv1']);
    const err = items()[3];
    expect(err.textContent).toContain('09:05:03');
    expect(err.textContent).toContain('connection refused');
    expect(err.querySelector('.notice-source')!.textContent).toBe('srv1');
    expect(h.get().unread).toBe(0);
    // The search field has the focus.
    expect(document.activeElement).toBe(screen.getByRole('textbox', { name: t('notifications.search') }));
  });

  it('filters by kind and by search', async () => {
    panel();
    await userEvent.click(screen.getByRole('button', { name: t('notifications.filter_errors') }));
    expect(screen.getByRole('button', { name: t('notifications.filter_errors') }).getAttribute('aria-pressed')).toBe('true');
    expect(items()).toHaveLength(1);
    await userEvent.click(screen.getByRole('button', { name: t('notifications.filter_info') }));
    expect(items()).toHaveLength(2);
    await userEvent.click(screen.getByRole('button', { name: t('notifications.filter_all') }));
    await userEvent.type(screen.getByRole('textbox', { name: t('notifications.search') }), 'rejected');
    expect(items().map((li) => li.querySelector('.notice-title')!.textContent)).toEqual(['Access rejected: db1']);
    await userEvent.type(screen.getByRole('textbox', { name: t('notifications.search') }), 'zzz');
    expect(screen.getByText(t('notifications.no_match'))).toBeTruthy();
  });

  it('copies an entry and the shown list', async () => {
    const { h } = panel();
    await userEvent.click(within(items()[3]).getByRole('button', { name: t('notifications.copy') }));
    expect(clip.SetText).toHaveBeenLastCalledWith(formatNotice(h.get().entries[0]));
    await userEvent.click(screen.getByRole('button', { name: t('notifications.filter_info') }));
    await userEvent.click(screen.getByRole('button', { name: t('notifications.copy_all') }));
    // Oldest first, as a log.
    expect(clip.SetText).toHaveBeenLastCalledWith([h.get().entries[2], h.get().entries[3]].map(formatNotice).join('\n\n'));
  });

  it('clears the history after confirmation', async () => {
    const { h } = panel();
    await userEvent.click(screen.getByRole('button', { name: t('notifications.clear') }));
    const dialog = screen.getByRole('dialog');
    expect(dialog.textContent).toContain(t('notifications.clear_message', { n: 4 }));
    await userEvent.click(within(dialog).getByRole('button', { name: t('common.cancel') }));
    expect(h.get().entries).toHaveLength(4);
    await userEvent.click(screen.getByRole('button', { name: t('notifications.clear') }));
    await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: t('notifications.clear') }));
    expect(h.get().entries).toHaveLength(0);
    expect(screen.getByText(t('notifications.empty'))).toBeTruthy();
  });

  it('shows new entries as they come', () => {
    const { h } = panel(new NoticeHistory());
    expect(screen.getByText(t('notifications.empty'))).toBeTruthy();
    act(() => void h.add({ kind: 'error', title: 'live' }));
    expect(items()).toHaveLength(1);
    expect(h.get().unread).toBe(0);
  });

  it('closes on Escape, after clearing the search first, and from its button', async () => {
    const { onClose } = panel();
    const search = screen.getByRole('textbox', { name: t('notifications.search') });
    await userEvent.type(search, 'srv');
    await userEvent.keyboard('{Escape}');
    expect((search as HTMLInputElement).value).toBe('');
    expect(onClose).not.toHaveBeenCalled();
    await userEvent.keyboard('{Escape}');
    expect(onClose).toHaveBeenCalledOnce();
    await userEvent.click(screen.getByRole('button', { name: t('common.close') }));
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it('lets a confirmation over it take Escape first', async () => {
    const { onClose, h } = panel();
    await userEvent.click(screen.getByRole('button', { name: t('notifications.clear') }));
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
    expect(h.get().entries).toHaveLength(4);
  });
});

describe('toasts', () => {
  it('go to the history, with the source of their tab', async () => {
    const { ToastProvider, ToastSource, useToast } = await import('./Toasts');
    const { notices } = await import('./notifications');
    notices.clear();
    function Probe({ source }: { source?: string }) {
      const toast = useToast();
      return <button onClick={() => toast('error', 'Copy failed', 'disk full', source ? { source } : undefined)}>go</button>;
    }
    render(
      <ToastProvider>
        <ToastSource.Provider value="srv1">
          <Probe />
        </ToastSource.Provider>
        <Probe source="explicit" />
      </ToastProvider>,
    );
    const [inTab, outside] = screen.getAllByRole('button', { name: 'go' });
    await userEvent.click(inTab);
    await userEvent.click(outside);
    // The toast itself still shows.
    expect(screen.getAllByRole('alert')[0].textContent).toContain('Copy failed');
    expect(notices.get().entries.map((n) => [n.kind, n.title, n.detail, n.source])).toEqual([
      ['error', 'Copy failed', 'disk full', 'srv1'],
      ['error', 'Copy failed', 'disk full', 'explicit'],
    ]);
    expect(notices.get().unread).toBe(2);
    notices.clear();
  });
});
