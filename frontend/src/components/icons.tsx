import { Monitor, SquareTerminal } from 'lucide-react';
import type { Connection, Protocol } from '../api';
import { t } from '../i18n';

export function ProtocolIcon({ protocol, size = 16 }: { protocol: Protocol; size?: number }) {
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
      return t('Compte vaulté');
    case 'zsp':
      return 'Zero Standing Privileges';
    case 'local':
      return t('Entrée locale');
    default:
      return c.accessMethod || '—';
  }
}

export function protocolLabel(p: Protocol): string {
  return p === 'rdp' ? t('RDP (Bureau à distance)') : t('SSH (Terminal)');
}
