// The connection protocols, described once: glyph, label, default port and
// what they support.
import { Database, Monitor, MonitorPlay, SquareTerminal, type LucideIcon } from 'lucide-react';
import type { Protocol } from './api';
import { t } from './i18n';

export interface ProtocolInfo {
  glyph: LucideIcon;
  /** Kind of session, as shown in the detail ("RDP remote desktop"…). */
  label: () => string;
  /** Short name (entry dialog). */
  name: string;
  /** Default port of the target (0: none, PSM-only accounts). */
  defaultPort: number;
  /** Opened in a database tab. */
  database: boolean;
  /** Takes a PAM network (#network of the gateway strings): not Oracle (unknown format) nor PSM-only accounts. */
  networks: boolean;
  /** Possible for a local entry. */
  entry: boolean;
}

export const PROTOCOLS: Record<Protocol, ProtocolInfo> = {
  rdp: { glyph: Monitor, label: () => t('icons.rdp_remote_desktop'), name: 'RDP', defaultPort: 3389, database: false, networks: true, entry: true },
  ssh: { glyph: SquareTerminal, label: () => t('icons.ssh_terminal'), name: 'SSH', defaultPort: 22, database: false, networks: true, entry: true },
  postgres: { glyph: Database, label: () => t('icons.postgresql_database'), name: 'PostgreSQL', defaultPort: 5432, database: true, networks: true, entry: true },
  mysql: { glyph: Database, label: () => t('icons.mysql_database'), name: 'MySQL', defaultPort: 3306, database: true, networks: true, entry: true },
  oracle: { glyph: Database, label: () => t('icons.oracle_database'), name: 'Oracle', defaultPort: 1521, database: true, networks: false, entry: true },
  psm: { glyph: MonitorPlay, label: () => t('icons.psm_session'), name: 'PSM', defaultPort: 0, database: false, networks: false, entry: false },
};

/** A protocol name sent by the backend, or undefined when unknown. */
export const asProtocol = (p: string | undefined): Protocol | undefined => (p && Object.hasOwn(PROTOCOLS, p) ? (p as Protocol) : undefined);

/** Database protocols (opened in a database tab). */
export const isDatabase = (p: Protocol) => !!PROTOCOLS[p]?.database;
