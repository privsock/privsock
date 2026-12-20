// Dialogs of the main window: settings, another tenant's sign-in, a local
// entry, a connection's PAM strings and its network.
import type { AppState, Connection, Entry, Settings } from '../api';
import ConnectionInfoDialog from '../components/ConnectionInfoDialog';
import EntryDialog from '../components/EntryDialog';
import Login from '../components/Login';
import NetworkDialog from '../components/NetworkDialog';
import SettingsDialog from '../components/settings/SettingsDialog';

export type Dialog =
  | { kind: 'settings' }
  | { kind: 'add-tenant' }
  | { kind: 'entry'; entry: Entry }
  | { kind: 'info'; conn: Connection }
  | { kind: 'network'; conn: Connection }
  | null;

export const emptyEntry = (folder = ''): Entry => ({
  id: '',
  name: '',
  folder,
  protocol: 'rdp',
  address: '',
  port: 0,
  targetUser: '',
  domain: '',
  networkName: '',
  description: '',
});

/** The local entry behind a connection, for its edition (the network: the entry's own, not one chosen here). */
export const entryFromConnection = (c: Connection): Entry => ({
  id: c.id, name: c.name, folder: c.folder, protocol: c.protocol, address: c.address, port: c.port,
  targetUser: c.targetUser, domain: c.domain, networkName: c.networkSource === 'portal' ? c.networkName : '', description: c.description, tenant: c.tenant,
});

export interface AppDialogsProps {
  dialog: Dialog;
  onClose: () => void;
  state: AppState;
  settings: Settings;
  /** Folders of the local entries (entry dialog). */
  folders: string[];
  onLoggedIn: () => void;
  onSettingsSaved: (s: Settings) => void;
  onNetworkSaved: () => void;
  onEntrySaved: (e: Entry) => void;
}

export default function AppDialogs({ dialog, onClose, state, settings, folders, onLoggedIn, onSettingsSaved, onNetworkSaved, onEntrySaved }: AppDialogsProps) {
  switch (dialog?.kind) {
    case 'settings':
      return <SettingsDialog settings={settings} version={state.version} rdpEmbedded={state.rdpEmbedded} onClose={onClose} onSaved={onSettingsSaved} />;
    case 'add-tenant':
      return <Login settings={settings} onLoggedIn={onLoggedIn} onClose={onClose} />;
    case 'info':
      return <ConnectionInfoDialog conn={dialog.conn} onClose={onClose} />;
    case 'network':
      return <NetworkDialog conn={dialog.conn} onClose={onClose} onSaved={onNetworkSaved} />;
    case 'entry':
      return <EntryDialog entry={dialog.entry} tenants={state.tenants} folders={folders} onClose={onClose} onSaved={onEntrySaved} />;
    default:
      return null;
  }
}
