// Context menu of the result grid: the caller's items first, then copies of
// the selection, the value viewer and the exports.
import { Braces, Copy, Download, Eye, FileJson, FileSpreadsheet, Tag } from 'lucide-react';
import type { MenuItem } from '../components/ContextMenu';
import { t } from '../i18n';
import { shortcutLabel } from '../shortcuts';

export type CopyFormat = 'tsv' | 'tsv-headers' | 'insert' | 'csv' | 'json';

export interface GridMenu {
  /** Items of the caller (data editor), shown first. */
  extra: MenuItem[];
  /** The selection holds cells to copy. */
  canCopy: boolean;
  /** Column whose name can be copied (header clicked, or the focus's). */
  column?: string;
  /** A cell is focused: its value can be viewed. */
  canView: boolean;
  /** The grid has rows to export. */
  canExport: boolean;
  copy: (format: CopyFormat) => void;
  copyText: (text: string) => void;
  view: () => void;
  exportAs: (format: 'csv' | 'json') => void;
}

const sep: MenuItem = { label: '', separator: true };

export function gridMenuItems(m: GridMenu): MenuItem[] {
  const items: MenuItem[] = [];
  if (m.extra.length) items.push(...m.extra, sep);
  const col = m.column;
  items.push(
    { label: t('common.copy'), icon: <Copy size={14} />, shortcut: shortcutLabel('Mod+C'), disabled: !m.canCopy, onClick: () => m.copy('tsv') },
    { label: t('db.copy_with_headers'), disabled: !m.canCopy, onClick: () => m.copy('tsv-headers') },
    { label: t('db.copy_as_insert'), icon: <Braces size={14} />, disabled: !m.canCopy, onClick: () => m.copy('insert') },
    { label: t('db.copy_as_csv'), icon: <FileSpreadsheet size={14} />, disabled: !m.canCopy, onClick: () => m.copy('csv') },
    { label: t('db.copy_as_json'), icon: <FileJson size={14} />, disabled: !m.canCopy, onClick: () => m.copy('json') },
    { label: t('db.copy_column_name'), icon: <Tag size={14} />, disabled: col === undefined, onClick: () => col !== undefined && m.copyText(col) },
    sep,
    { label: t('db.view_value'), icon: <Eye size={14} />, disabled: !m.canView, onClick: m.view },
    sep,
    { label: t('db.export_to_csv'), icon: <Download size={14} />, disabled: !m.canExport, onClick: () => m.exportAs('csv') },
    { label: t('db.export_to_json'), icon: <Download size={14} />, disabled: !m.canExport, onClick: () => m.exportAs('json') },
  );
  return items;
}
