// Context menus of the navigation tree.
import { Copy, FolderSync, Link2, ListTree, MonitorPlay, Network, Pencil, Play, Plus, RefreshCw, ShieldCheck, SquareTerminal, Star, Trash2 } from 'lucide-react';
import { api, canUsePSM, Connection } from '../api';
import type { MenuItem } from '../components/ContextMenu';
import { canSetNetwork } from '../components/NetworkDialog';
import { needsAccessRequest } from '../access/access';
import { t } from '../i18n';
import { ROOT_LOCAL } from '../tree';
import { shortcutLabel } from '../shortcuts';

const sep: MenuItem = { separator: true, label: '' };

/** Menu of a folder: expand / collapse, new local entry (local folders), refresh. */
export function folderMenu(id: string, expanded: boolean, a: { toggle: () => void; newEntry: (folder: string) => void; refresh: () => void }): MenuItem[] {
  const local = id.startsWith(ROOT_LOCAL);
  return [
    { label: expanded ? t('app.collapse') : t('app.expand'), icon: <ListTree size={14} />, onClick: a.toggle },
    sep,
    {
      label: t('app.new_entry_here'),
      icon: <Plus size={14} />,
      disabled: !local,
      onClick: () => a.newEntry(id.startsWith(ROOT_LOCAL + '/') ? id.slice(ROOT_LOCAL.length + 1) : ''),
    },
    { label: t('common.refresh'), icon: <RefreshCw size={14} />, onClick: a.refresh },
  ];
}

export interface ConnectionMenuActions {
  connect: (c: Connection, via: 'pam' | 'psm') => void;
  sftp: (c: Connection) => void;
  /** Command-line client (db: PostgreSQL database; undefined = the default one). */
  psql: (c: Connection, db?: string) => void;
  toggleFavorite: (c: Connection) => void;
  info: (c: Connection) => void;
  /** Opens the network dialog (network chosen on this computer). */
  setNetwork?: (c: Connection) => void;
  edit: (c: Connection) => void;
  remove: (c: Connection) => void;
  /** "Add to view ▸" entry (custom views, frontend/src/app/views). */
  addToView?: (c: Connection) => MenuItem;
  /** Access request dialog (targets requiring an approval, frontend/src/access). */
  requestAccess?: (c: Connection) => void;
}

/**
 * Menu of a connection: sessions, file transfer, consoles, favorite, strings,
 * local entry edition. withOpen: false leaves out "Open session" (the "⋯"
 * menu of the detail panel, next to its Open button).
 */
export function connectionMenu(c: Connection, a: ConnectionMenuActions, withOpen = true): MenuItem[] {
  return [
    ...(withOpen ? [{ label: t('common.open_session'), icon: <Play size={14} />, onClick: () => a.connect(c, 'pam'), shortcut: shortcutLabel('Enter') }] : []),
    // A PSM-only account opens through PSM anyway ("Open session").
    ...(canUsePSM(c) && c.protocol !== 'psm' ? [{ label: t('app.open_through_psm'), icon: <MonitorPlay size={14} />, onClick: () => a.connect(c, 'psm') }] : []),
    ...(a.requestAccess && needsAccessRequest(c) ? [{ label: t('access.request_access'), icon: <ShieldCheck size={14} />, onClick: () => a.requestAccess?.(c) }] : []),
    ...(c.protocol === 'ssh' ? [{ label: t('app.file_transfer_sftp'), icon: <FolderSync size={14} />, onClick: () => a.sftp(c) }] : []),
    ...(c.protocol === 'postgres'
      ? [{ label: t('app.psql_console'), icon: <SquareTerminal size={14} />, onClick: () => a.psql(c) }]
      : c.protocol === 'mysql'
        ? [{ label: t('app.mysql_console'), icon: <SquareTerminal size={14} />, onClick: () => a.psql(c, '') }]
        : c.protocol === 'oracle'
          ? [{ label: t('app.oracle_console'), icon: <SquareTerminal size={14} />, onClick: () => a.psql(c, '') }]
          : []),
    sep,
    { label: c.favorite ? t('app.remove_from_favourites') : t('app.add_to_favourites'), icon: <Star size={14} />, onClick: () => a.toggleFavorite(c) },
    ...(a.addToView ? [a.addToView(c)] : []),
    { label: t('common.copy_address'), icon: <Copy size={14} />, onClick: () => api.copy(c.address) },
    ...(c.protocol !== 'psm' ? [{ label: t('app.pam_connection_string'), icon: <Link2 size={14} />, onClick: () => a.info(c) }] : []),
    ...networkItem(c, a.setNetwork),
    sep,
    { label: t('common.edit_2'), icon: <Pencil size={14} />, disabled: c.source !== 'local', onClick: () => a.edit(c) },
    { label: t('common.delete'), icon: <Trash2 size={14} />, danger: true, disabled: c.source !== 'local', onClick: () => a.remove(c) },
  ];
}

/** "Set network…": disabled when the portal gives the network, absent for Oracle (unknown format). */
function networkItem(c: Connection, setNetwork?: (c: Connection) => void): MenuItem[] {
  if (!setNetwork || c.protocol === 'oracle' || c.protocol === 'psm') return [];
  return [{ label: t('network.set_network'), icon: <Network size={14} />, disabled: !canSetNetwork(c), onClick: () => setNetwork(c) }];
}
