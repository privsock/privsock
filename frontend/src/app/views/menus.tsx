// Context menus of the custom views.
import { ArrowDown, ArrowUp, Check, LayoutList, ListMinus, ListPlus, ListTree, Pencil, Plus, Trash2 } from 'lucide-react';
import type { Connection, CustomView, ViewSection } from '../../api';
import type { MenuItem } from '../../components/ContextMenu';
import { t } from '../../i18n';
import { canMoveItem, findItem } from './viewModel';
import { shortcutLabel } from '../../shortcuts';

const sep: MenuItem = { separator: true, label: '' };

/** "Add to view ▸": the views (checked when the connection is in it), then "New view…". */
export function addToViewItem(c: Connection, views: CustomView[], a: { add: (viewId: string, id: string) => void; create: (items: string[]) => void }): MenuItem {
  return {
    label: t('views.add_to_view'),
    icon: <ListPlus size={14} />,
    submenu: [
      ...views.map((v): MenuItem => {
        const inView = !!findItem(v, c.id);
        return {
          label: v.name,
          icon: inView ? <Check size={14} /> : <LayoutList size={14} />,
          disabled: inView,
          title: inView ? t('views.already_in_view', { name: v.name }) : undefined,
          onClick: () => a.add(v.id, c.id),
        };
      }),
      ...(views.length ? [sep] : []),
      { label: t('views.new_view_ellipsis'), icon: <Plus size={14} />, onClick: () => a.create([c.id]) },
    ],
  };
}

export interface ItemMenuActions {
  move: (id: string, delta: -1 | 1) => void;
  remove: (id: string) => void;
}

/** Entries of a connection of a view, after its connection menu (none for a missing one). */
export function viewItemMenu(v: CustomView, id: string, base: MenuItem[], a: ItemMenuActions): MenuItem[] {
  return [
    ...base,
    ...(base.length ? [sep] : []),
    { label: t('views.move_up'), icon: <ArrowUp size={14} />, shortcut: shortcutLabel('Alt+↑'), disabled: !canMoveItem(v, id, -1), onClick: () => a.move(id, -1) },
    { label: t('views.move_down'), icon: <ArrowDown size={14} />, shortcut: shortcutLabel('Alt+↓'), disabled: !canMoveItem(v, id, 1), onClick: () => a.move(id, 1) },
    { label: t('views.remove_from_view'), icon: <ListMinus size={14} />, onClick: () => a.remove(id) },
  ];
}

export interface SectionMenuActions {
  toggle: (s: ViewSection) => void;
  rename: (s: ViewSection) => void;
  add: (after: ViewSection) => void;
  move: (s: ViewSection, delta: -1 | 1) => void;
  remove: (s: ViewSection) => void;
}

/** Menu of a section header. */
export function sectionMenu(v: CustomView, s: ViewSection, a: SectionMenuActions): MenuItem[] {
  const i = v.sections.findIndex((x) => x.id === s.id);
  return [
    { label: s.collapsed ? t('app.expand') : t('app.collapse'), icon: <ListTree size={14} />, onClick: () => a.toggle(s) },
    { label: t('views.rename_section'), icon: <Pencil size={14} />, onClick: () => a.rename(s) },
    { label: t('views.add_section'), icon: <Plus size={14} />, onClick: () => a.add(s) },
    sep,
    { label: t('views.move_section_up'), icon: <ArrowUp size={14} />, shortcut: shortcutLabel('Alt+Shift+↑'), disabled: i <= 0, onClick: () => a.move(s, -1) },
    { label: t('views.move_section_down'), icon: <ArrowDown size={14} />, shortcut: shortcutLabel('Alt+Shift+↓'), disabled: i >= v.sections.length - 1, onClick: () => a.move(s, 1) },
    sep,
    { label: t('views.remove_section'), icon: <Trash2 size={14} />, danger: true, disabled: v.sections.length < 2, title: t('views.remove_section_hint'), onClick: () => a.remove(s) },
  ];
}
