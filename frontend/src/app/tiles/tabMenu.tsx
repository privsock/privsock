// Context menu of a session tab (right click, or the context-menu key /
// Shift+F10 on a focused tab): the keyboard alternative to dragging tabs.
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, Columns2, ExternalLink, MonitorUp, Rows2, SquareSplitHorizontal, X } from 'lucide-react';
import type { MenuItem } from '../../components/ContextMenu';
import { t } from '../../i18n';
import type { SessionTab } from '../../sessions';
import { shortcutLabel } from '../../shortcuts';
import { Direction, Layout, neighbours, Side, tileOfTab } from './layout';

const sep: MenuItem = { separator: true, label: '' };

/**
 * Whether a tab can be shown in a window of its own. SFTP tabs cannot; nor
 * PSM tabs: moving their gateway frame to another window reloads it, and its
 * one-time request is spent.
 */
export function canDetach(tab: SessionTab): boolean {
  if (tab.kind === 'sftp' || tab.kind === 'psm' || tab.detached) return false;
  if (tab.kind === 'rdp' && !tab.url) return false;
  return tab.status === 'connected';
}

/** Why a kind of tab cannot be detached (tooltip, notice), or undefined. */
export function detachUnavailable(tab: SessionTab): string | undefined {
  if (tab.kind === 'sftp') return t('tiles.detach_unavailable');
  if (tab.kind === 'psm') return t('tiles.detach_unavailable_psm');
  return undefined;
}

export interface TabMenuActions {
  split: (side: Side) => void;
  moveTo: (tileId: string) => void;
  detach: () => void;
  attach: () => void;
  close: () => void;
}

const DIRECTIONS: { dir: Direction; label: () => string; icon: MenuItem['icon'] }[] = [
  { dir: 'left', label: () => t('tiles.tile_left'), icon: <ArrowLeft size={14} /> },
  { dir: 'right', label: () => t('tiles.tile_right'), icon: <ArrowRight size={14} /> },
  { dir: 'up', label: () => t('tiles.tile_above'), icon: <ArrowUp size={14} /> },
  { dir: 'down', label: () => t('tiles.tile_below'), icon: <ArrowDown size={14} /> },
];

/**
 * Items of a tab's menu: split right / down (not with the only tab of a
 * tile), move to a neighbour tile, detach (or reattach), close.
 */
export function tabMenuItems(layout: Layout, tab: SessionTab, a: TabMenuActions): MenuItem[] {
  const tile = tileOfTab(layout, tab.tabId);
  const alone = !tile || tile.tabs.length < 2;
  const near = tile ? neighbours(layout, tile.id) : {};
  const moves: MenuItem[] = DIRECTIONS.filter((d) => near[d.dir]).map((d) => ({ label: d.label(), icon: d.icon, onClick: () => a.moveTo(near[d.dir]!) }));
  return [
    { label: t('tiles.split_right'), icon: <Columns2 size={14} />, onClick: () => a.split('right'), disabled: alone, shortcut: shortcutLabel('Mod+\\') },
    { label: t('tiles.split_down'), icon: <Rows2 size={14} />, onClick: () => a.split('bottom'), disabled: alone },
    moves.length
      ? { label: t('tiles.move_to_tile'), icon: <SquareSplitHorizontal size={14} />, submenu: moves }
      : { label: t('tiles.move_to_tile'), icon: <SquareSplitHorizontal size={14} />, disabled: true },
    sep,
    tab.detached
      ? { label: t('rdp.reattach'), icon: <MonitorUp size={14} />, onClick: a.attach }
      : {
          label: t('common.detach'),
          icon: <ExternalLink size={14} />,
          onClick: a.detach,
          disabled: !canDetach(tab),
          title: detachUnavailable(tab),
        },
    sep,
    { label: t('common.close'), icon: <X size={14} />, onClick: a.close, shortcut: shortcutLabel('Mod+Shift+W') },
  ];
}
