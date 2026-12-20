// Title of a database tab: a button showing the server information.
import { ChevronDown } from 'lucide-react';
import { PopoverButton } from '../components/Popover';
import { t } from '../i18n';
import type { Database, ServerInfo } from './dbapi';
import { formatSize } from './explorer-model';

export default function ServerInfoPopover({ title, server, serverName, currentDb, databases }: { title: string; server: ServerInfo | null; serverName: string; currentDb: string; databases: Database[] }) {
  const serverInfo = () =>
    server && (
      <dl className="kv">
        <dt>{t('db.server_version')}</dt>
        <dd>
          {serverName} {server.version}
        </dd>
        <dt>{t('db.current_user')}</dt>
        <dd>
          {server.currentUser}
          {server.superuser && <span className="db-badge warn">{t('db.superuser')}</span>}
        </dd>
        <dt>{t('db.selected_database')}</dt>
        <dd>{currentDb || '—'}</dd>
        <dt>{t('db.default_database')}</dt>
        <dd>{server.defaultDatabase || '—'}</dd>
        <dt>{t('common.databases')}</dt>
        <dd>
          {databases.length ? databases.map((d) => `${d.name}${d.sizeBytes >= 0 ? ` (${formatSize(d.sizeBytes)})` : ''}`).join(', ') : '—'}
        </dd>
      </dl>
    );
  return (
    <PopoverButton className="db-title-btn" label={t('db.server_information')} title={title} disabled={!server} content={serverInfo}>
      <span className="db-title-text">{title}</span>
      <ChevronDown size={14} />
    </PopoverButton>
  );
}
