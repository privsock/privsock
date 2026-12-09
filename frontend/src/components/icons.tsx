import { Database, FolderSync, Monitor, MonitorPlay, SquareTerminal } from 'lucide-react';
import type { Connection, Protocol } from '../api';
import type { TabKind } from '../sessions';
import { t } from '../i18n';

/** Protocol badge: glyph of the protocol on its colour's tint (size: glyph, box: badge, default size + 6). */
export function ProtocolIcon({ protocol, size = 14, box = size + 6 }: { protocol: Protocol; size?: number; box?: number }) {
  const Glyph = protocol === 'rdp' ? Monitor : protocol === 'ssh' ? SquareTerminal : protocol === 'psm' ? MonitorPlay : Database;
  return (
    <span className={`proto-icon proto-${protocol}`} style={{ width: box, height: box }} aria-hidden="true">
      <Glyph size={size} strokeWidth={2} />
    </span>
  );
}

export function accessLabel(c: Connection): string {
  switch (c.accessMethod) {
    case 'vaulted':
      return t('icons.vaulted_account');
    case 'zsp':
      return t('icons.zero_standing_privileges');
    case 'local':
      return t('common.local_entry');
    default:
      return c.accessMethod || '—';
  }
}

export function protocolLabel(p: Protocol): string {
  if (p === 'postgres') return t('icons.postgresql_database');
  if (p === 'mysql') return t('icons.mysql_database');
  if (p === 'oracle') return t('icons.oracle_database');
  if (p === 'psm') return t('icons.psm_session');
  return p === 'rdp' ? t('icons.rdp_remote_desktop') : t('icons.ssh_terminal');
}

/** Default port of the target for a protocol (0: none, PSM-only accounts). */
export const defaultPort = (p: Protocol) => (p === 'rdp' ? 3389 : p === 'postgres' ? 5432 : p === 'mysql' ? 3306 : p === 'oracle' ? 1521 : p === 'psm' ? 0 : 22);

/** Icon of a session tab kind (tab bar, dashboard). */
export function TabKindIcon({ kind, size = 14 }: { kind: TabKind; size?: number }) {
  switch (kind) {
    case 'rdp':
      return <Monitor size={size} />;
    case 'sftp':
      return <FolderSync size={size} />;
    case 'db':
      return <Database size={size} />;
    case 'psm':
      return <MonitorPlay size={size} />;
    default:
      return <SquareTerminal size={size} />;
  }
}

/**
 * Colour class of a session kind: its protocol's (database tabs: their
 * engine's, PostgreSQL when unknown; PSM tabs: their target's, RDP when unknown).
 */
export function kindColor(kind: TabKind, protocol?: Protocol): string {
  if (kind === 'db' || kind === 'psql') return `proto-${protocol && protocol !== 'rdp' && protocol !== 'ssh' ? protocol : 'postgres'}`;
  if (kind === 'psm') return `proto-${protocol || 'rdp'}`;
  return `proto-${kind}`;
}

/**
 * Icon of a session kind in its protocol's colour, with its status as a dot
 * (green connected, pulsing amber connecting, red failed; an ended session is
 * greyed, without dot): tab bar, session bars, dashboard.
 */
export function SessionIcon({ kind, status, protocol, size = 14 }: { kind: TabKind; status: string; protocol?: Protocol; size?: number }) {
  return (
    <span className={`session-icon ${kindColor(kind, protocol)} status-${status}`} aria-hidden="true">
      <TabKindIcon kind={kind} size={size} />
      <span className="session-dot" />
    </span>
  );
}

/** Status of a session, as a word. */
export function statusLabel(s: string) {
  switch (s) {
    case 'connecting':
      return t('dashboard.connecting');
    case 'connected':
      return t('dashboard.connected');
    case 'closed':
      return t('dashboard.ended');
    case 'error':
      return t('common.error');
    default:
      return s;
  }
}
