import { Database, Monitor, SquareTerminal } from 'lucide-react';
import type { Connection, Protocol } from '../api';
import { t } from '../i18n';

export function ProtocolIcon({ protocol, size = 16 }: { protocol: Protocol; size?: number }) {
  if (protocol === 'postgres' || protocol === 'mysql') {
    return (
      <span className={`proto-icon ${protocol === 'mysql' ? 'proto-mysql' : 'proto-db'}`} style={{ width: size + 6, height: size + 6 }}>
        <Database size={size - 2} strokeWidth={2.2} />
      </span>
    );
  }
  return protocol === 'rdp' ? (
    <span className="proto-icon proto-rdp" style={{ width: size + 6, height: size + 6 }}>
      <Monitor size={size - 2} strokeWidth={2.2} />
    </span>
  ) : (
    <span className="proto-icon proto-ssh" style={{ width: size + 6, height: size + 6 }}>
      <SquareTerminal size={size - 2} strokeWidth={2.2} />
    </span>
  );
}

export function accessLabel(c: Connection): string {
  switch (c.accessMethod) {
    case 'vaulted':
      return t('icons.vaulted_account');
    case 'zsp':
      return 'Zero Standing Privileges';
    case 'local':
      return t('common.local_entry');
    default:
      return c.accessMethod || '—';
  }
}

export function protocolLabel(p: Protocol): string {
  if (p === 'postgres') return t('icons.postgresql_database');
  if (p === 'mysql') return t('icons.mysql_database');
  return p === 'rdp' ? t('icons.rdp_remote_desktop') : t('icons.ssh_terminal');
}

/** Default port of the target for a protocol. */
export const defaultPort = (p: Protocol) => (p === 'rdp' ? 3389 : p === 'postgres' ? 5432 : p === 'mysql' ? 3306 : 22);
