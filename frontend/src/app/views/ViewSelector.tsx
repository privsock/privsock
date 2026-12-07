import type { ReactNode } from 'react';
import { Check, ChevronDown, Copy, LayoutList, ListTree, ListX, Pencil, Plus, Trash2 } from 'lucide-react';
import type { CustomView } from '../../api';
import { MenuButton, MenuItem } from '../../components/ContextMenu';
import { t } from '../../i18n';

const sep: MenuItem = { separator: true, label: '' };

export interface ViewSelectorProps {
  views: CustomView[];
  /** View shown, "" for every target (the tree). */
  currentId: string;
  /** Connections of the current view that no longer exist. */
  missing: number;
  onSelect: (id: string) => void;
  onNew: () => void;
  onRename: (id: string) => void;
  onDuplicate: (id: string) => void;
  onDelete: (id: string) => void;
  onAddSection: (id: string) => void;
  onRemoveMissing: (id: string) => void;
}

/**
 * View selector at the top of the sidebar: every target (the tree) or a
 * custom view, and the actions on views.
 */
export function ViewSelector({ views, currentId, missing, onSelect, onNew, onRename, onDuplicate, onDelete, onAddSection, onRemoveMissing }: ViewSelectorProps) {
  const current = views.find((v) => v.id === currentId) ?? null;
  const pick = (id: string, label: string, icon: ReactNode): MenuItem => ({
    label,
    icon: id === (current?.id ?? '') ? <Check size={14} /> : icon,
    onClick: () => onSelect(id),
  });
  const items = (): MenuItem[] => [
    pick('', t('views.all_targets'), <ListTree size={14} />),
    ...views.map((v) => pick(v.id, v.name, <LayoutList size={14} />)),
    sep,
    { label: t('views.new_view_ellipsis'), icon: <Plus size={14} />, onClick: onNew },
    ...(current
      ? [
          { label: t('views.add_section'), icon: <Plus size={14} />, onClick: () => onAddSection(current.id) },
          { label: t('views.rename_view_ellipsis'), icon: <Pencil size={14} />, onClick: () => onRename(current.id) },
          { label: t('views.duplicate_view_ellipsis'), icon: <Copy size={14} />, onClick: () => onDuplicate(current.id) },
          ...(missing > 0
            ? [{ label: t('views.remove_unavailable', { n: missing }), icon: <ListX size={14} />, onClick: () => onRemoveMissing(current.id) }]
            : []),
          sep,
          { label: t('views.delete_view_ellipsis'), icon: <Trash2 size={14} />, danger: true, onClick: () => onDelete(current.id) },
        ]
      : []),
  ];
  const name = current?.name ?? t('views.all_targets');
  return (
    <div className="view-selector">
      <MenuButton items={items} label={t('views.current_view', { name })} className="view-select" align="start">
        {current ? <LayoutList size={14} aria-hidden="true" /> : <ListTree size={14} aria-hidden="true" />}
        <span className="view-select-name">{name}</span>
        <ChevronDown size={14} aria-hidden="true" className="view-select-chevron" />
      </MenuButton>
    </div>
  );
}
