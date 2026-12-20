// Context menu of a file pane (an entry, or the pane's background).
import { ArrowLeft, ArrowRight, Copy, ExternalLink, FolderOpen, FolderPlus, Pencil, RefreshCw, Trash2 } from 'lucide-react';
import type { FileEntry, FileSide } from '../api';
import type { MenuItem } from '../components/ContextMenu';
import { menu, sep } from '../components/menu';
import { t } from '../i18n';
import { deleteShortcut, shortcutLabel } from '../shortcuts';

export interface FileMenuActions {
  open: (entry: FileEntry) => void;
  transfer: (paths: string[]) => void;
  openLocal: (path: string) => void;
  rename: (entry: FileEntry) => void;
  remove: (paths: string[]) => void;
  copyPaths: (paths: string[]) => void;
  mkdir: () => void;
  refresh: () => void;
}

/**
 * Items for an entry (paths: what its actions apply to, the selection when
 * it is in it) — open, upload / download, open locally, rename, delete, copy
 * path — then the pane's own: new folder, refresh.
 */
export function fileMenu(side: FileSide, entry: FileEntry | undefined, paths: string[], connected: boolean, a: FileMenuActions): MenuItem[] {
  const toLabel =
    paths.length > 1
      ? side === 'local'
        ? t('sftp.upload_to_server_n', { count: paths.length })
        : t('sftp.download_here_n', { count: paths.length })
      : side === 'local'
        ? t('sftp.upload_to_server')
        : t('sftp.download_here');
  return menu(
    entry?.dir && { label: t('common.open'), icon: <FolderOpen size={14} />, onClick: () => a.open(entry), shortcut: shortcutLabel('Enter') },
    entry && {
      label: toLabel,
      icon: side === 'local' ? <ArrowRight size={14} /> : <ArrowLeft size={14} />,
      disabled: !connected,
      onClick: () => a.transfer(paths),
    },
    entry && side === 'local' && !entry.dir && { label: t('sftp.open_with_default_application'), icon: <ExternalLink size={14} />, onClick: () => a.openLocal(entry.path) },
    sep,
    entry && { label: t('common.rename'), icon: <Pencil size={14} />, disabled: paths.length > 1, onClick: () => a.rename(entry), shortcut: 'F2' },
    entry && { label: t('common.delete_2'), icon: <Trash2 size={14} />, danger: true, onClick: () => a.remove(paths), shortcut: deleteShortcut() },
    sep,
    entry && { label: t('sftp.copy_path'), icon: <Copy size={14} />, onClick: () => a.copyPaths(paths) },
    sep,
    { label: t('sftp.new_folder_2'), icon: <FolderPlus size={14} />, onClick: () => a.mkdir() },
    { label: t('common.refresh'), icon: <RefreshCw size={14} />, onClick: () => a.refresh(), shortcut: 'F5' },
  );
}
