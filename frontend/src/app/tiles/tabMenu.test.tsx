import { describe, expect, it, vi } from 'vitest';
import { t } from '../../i18n';
import type { SessionTab } from '../../sessions';
import { setPlatform } from '../../shortcuts';
import { HOME, Layout, syncTabs, initialLayout } from './layout';
import { canDetach, tabMenuItems } from './tabMenu';

const tab = (id: string, extra: Partial<SessionTab> = {}): SessionTab => ({ kind: 'ssh', tabId: id, connectionId: id, title: id, status: 'connected', tenant: '', ...extra });

const actions = () => ({ split: vi.fn(), moveTo: vi.fn(), detach: vi.fn(), attach: vi.fn(), close: vi.fn() });

const twoColumns = (): Layout => ({
  root: { kind: 'split', id: 's', dir: 'row', ratios: [0.5, 0.5], children: [{ kind: 'tile', id: 'home', tabs: [HOME, 'a'], active: 'a' }, { kind: 'tile', id: 'r', tabs: ['b'], active: 'b' }] },
  focused: 'home',
});

const item = (items: ReturnType<typeof tabMenuItems>, label: string) => items.find((x) => x.label === label)!;

describe('tab menu', () => {
  it('splits right or down, with the platform shortcut', () => {
    setPlatform('darwin');
    const a = actions();
    const items = tabMenuItems(syncTabs(initialLayout(), ['a']), tab('a'), a);
    const right = item(items, t('tiles.split_right'));
    expect(right.disabled).toBe(false);
    expect(right.shortcut).toBe('⌘\\');
    right.onClick!();
    item(items, t('tiles.split_down')).onClick!();
    expect(a.split.mock.calls).toEqual([['right'], ['bottom']]);
    setPlatform('linux');
    expect(item(tabMenuItems(syncTabs(initialLayout(), ['a']), tab('a'), a), t('tiles.split_right')).shortcut).toBe('Ctrl+\\');
  });

  it('cannot split a tile with its only tab', () => {
    const items = tabMenuItems(twoColumns(), tab('b'), actions());
    expect(item(items, t('tiles.split_right')).disabled).toBe(true);
    expect(item(items, t('tiles.split_down')).disabled).toBe(true);
  });

  it('moves to the neighbour tiles', () => {
    const a = actions();
    const move = item(tabMenuItems(twoColumns(), tab('a'), a), t('tiles.move_to_tile'));
    expect(move.submenu!.map((x) => x.label)).toEqual([t('tiles.tile_right')]);
    move.submenu![0].onClick!();
    expect(a.moveTo).toHaveBeenCalledWith('r');
    expect(item(tabMenuItems(syncTabs(initialLayout(), ['a']), tab('a'), a), t('tiles.move_to_tile')).disabled).toBe(true);
  });

  it('detaches, reattaches, closes', () => {
    const a = actions();
    const l = twoColumns();
    item(tabMenuItems(l, tab('a'), a), t('common.detach')).onClick!();
    item(tabMenuItems(l, tab('a', { detached: true }), a), t('rdp.reattach')).onClick!();
    item(tabMenuItems(l, tab('a'), a), t('common.close')).onClick!();
    expect(a.detach).toHaveBeenCalledOnce();
    expect(a.attach).toHaveBeenCalledOnce();
    expect(a.close).toHaveBeenCalledOnce();
  });

  it('offers no detach for file transfer tabs and sessions not connected', () => {
    const sftp = item(tabMenuItems(twoColumns(), tab('a', { kind: 'sftp' }), actions()), t('common.detach'));
    expect(sftp.disabled).toBe(true);
    expect(sftp.title).toBe(t('tiles.detach_unavailable'));
    expect(canDetach(tab('a', { status: 'connecting' }))).toBe(false);
    expect(canDetach(tab('a', { kind: 'rdp' }))).toBe(false); // no stream yet
    expect(canDetach(tab('a', { kind: 'rdp', url: 'ws://x' }))).toBe(true);
    expect(canDetach(tab('a', { kind: 'db' }))).toBe(true);
    expect(canDetach(tab('a', { detached: true }))).toBe(false);
  });
});
