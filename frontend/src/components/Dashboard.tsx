import {
  Clock,
  Copy,
  Folder,
  FolderSync,
  Link2,
  Monitor,
  Pencil,
  Play,
  ShieldCheck,
  SquareTerminal,
  Star,
  X,
  Database as DatabaseIcon,
} from 'lucide-react';
import { api, isDatabase } from '../api';
import type { AppState, Connection, ExternalSession } from '../api';
import type { FolderNode } from '../tree';
import { folderConnections } from '../tree';
import { accessLabel, defaultPort, ProtocolIcon, protocolLabel } from './icons';
import { locale, t } from '../i18n';

interface Props {
  state: AppState;
  connections: Connection[];
  selectedConn: Connection | null;
  selectedFolder: FolderNode | null;
  sessions: ExternalSession[];
  sshTabs: { kind: 'ssh' | 'rdp' | 'sftp' | 'db' | 'psql'; tabId: string; connectionId: string; title: string; status: string; detached?: boolean }[];
  connecting: Set<string>;
  onConnect: (c: Connection) => void;
  onSftp: (c: Connection) => void;
  onSelect: (id: string) => void;
  onToggleFavorite: (c: Connection) => void;
  onEdit: (c: Connection) => void;
  onInfo: (c: Connection) => void;
  onKill: (id: string) => void;
  onFocusTab: (tabId: string) => void;
  onCloseTab: (tabId: string) => void;
}

function since(iso: string): string {
  const d = new Date(iso);
  if (isNaN(d.getTime())) return '';
  const s = Math.round((Date.now() - d.getTime()) / 1000);
  if (s < 60) return t("dashboard.just_now");
  if (s < 3600) return t('dashboard.min_ago', { n: Math.floor(s / 60) });
  if (s < 86400) return t('dashboard.h_ago', { n: Math.floor(s / 3600) });
  return d.toLocaleDateString(locale(), { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
}

function Prop({ label, value, mono }: { label: string; value?: string | number; mono?: boolean }) {
  return (
    <div className="prop">
      <span className="prop-label">{label}</span>
      <span className={`prop-value ${mono ? 'mono' : ''}`}>{value || <span className="muted">—</span>}</span>
    </div>
  );
}

function ConnTile({ c, onSelect, onConnect, busy }: { c: Connection; onSelect: () => void; onConnect: () => void; busy: boolean }) {
  return (
    <div className="tile" onClick={onSelect} onDoubleClick={onConnect}>
      <ProtocolIcon protocol={c.protocol} size={22} />
      <div className="tile-text">
        <div className="tile-name">{c.name}</div>
        <div className="tile-sub">{c.targetUser ? `${c.targetUser} @ ${c.address}` : c.address}</div>
      </div>
      <button
        className="icon-btn tile-play"
        title={t('common.open_session')}
        disabled={busy}
        onClick={(e) => {
          e.stopPropagation();
          onConnect();
        }}
      >
        <Play size={15} />
      </button>
    </div>
  );
}

export default function Dashboard(p: Props) {
  const { selectedConn: c, selectedFolder: f } = p;

  const sessionsBlock = (p.sessions.length > 0 || p.sshTabs.length > 0) && (
    <section className="card">
      <h3>{t('dashboard.active_sessions')}</h3>
      <div className="session-list">
        {p.sshTabs.map((tab) => (
          <div key={tab.tabId} className="session-row" onDoubleClick={() => p.onFocusTab(tab.tabId)}>
            {tab.kind === 'rdp' ? (
              <span className="proto-icon proto-rdp small"><Monitor size={12} /></span>
            ) : tab.kind === 'sftp' ? (
              <span className="proto-icon proto-ssh small"><FolderSync size={12} /></span>
            ) : (
              <span className="proto-icon proto-ssh small"><SquareTerminal size={12} /></span>
            )}
            <span className="session-name">{tab.title}</span>
            <span className={`badge status-${tab.status}`}>{statusLabel(tab.status)}</span>
            <span className="muted">{tab.kind === 'rdp' ? (tab.detached ? t('dashboard.remote_desktop_detached_window') : t('dashboard.embedded_remote_desktop')) : tab.kind === 'sftp' ? t('dashboard.file_transfer') : tab.kind === 'db' ? t('common.database') : tab.kind === 'psql' ? t('dashboard.psql_command_line') : t('dashboard.embedded_terminal')}</span>
            <button className="btn small ghost" onClick={() => p.onFocusTab(tab.tabId)}>{t('common.show')}</button>
            <button className="icon-btn small" title={t('common.close')} onClick={() => p.onCloseTab(tab.tabId)}><X size={14} /></button>
          </div>
        ))}
        {p.sessions.map((s) => (
          <div key={s.id} className="session-row">
            <span className="proto-icon proto-rdp small"><Monitor size={12} /></span>
            <span className="session-name">{s.name}</span>
            <span className="badge status-connected">FreeRDP</span>
            <span className="muted">{s.target} · {since(s.startedAt)}</span>
            <span />
            <button className="icon-btn small" title={t('dashboard.end_session')} onClick={() => p.onKill(s.id)}><X size={14} /></button>
          </div>
        ))}
      </div>
    </section>
  );

  if (c) {
    const busy = p.connecting.has(c.id);
    return (
      <div className="dashboard">
        <div className="entry-hero">
          <ProtocolIcon protocol={c.protocol} size={34} />
          <div className="entry-hero-text">
            <h2>{c.name}</h2>
            <div className="muted">
              {protocolLabel(c.protocol)} · {c.address}
              {c.port ? `:${c.port}` : ''}
            </div>
          </div>
          <button className={`icon-btn big ${c.favorite ? 'fav-on' : ''}`} title={t('common.favourite')} onClick={() => p.onToggleFavorite(c)}>
            <Star size={18} />
          </button>
        </div>

        <div className="action-bar">
          <button className="btn primary large" disabled={busy} onClick={() => p.onConnect(c)}>
            <Play size={17} /> {busy ? t('dashboard.connecting') : t('common.open_session')}
          </button>
          {c.protocol === 'ssh' && (
            <button className="btn" onClick={() => p.onSftp(c)}>
              <FolderSync size={15} /> {t('dashboard.file_transfer')}
            </button>
          )}
          <button className="btn" onClick={() => p.onInfo(c)}>
            <Link2 size={15} /> {t('dashboard.pam_connection_string')}
          </button>
          <button className="btn" onClick={() => api.copy(c.address)}>
            <Copy size={15} /> {t("common.copy_address")}
          </button>
          {c.source === 'local' && (
            <button className="btn" onClick={() => p.onEdit(c)}>
              <Pencil size={15} /> {t('common.edit')}
            </button>
          )}
        </div>

        <div className="cards-grid">
          <section className="card">
            <h3>{t('common.general')}</h3>
            <Prop label={t('common.name')} value={c.name} />
            <Prop label={t('dashboard.host')} value={c.address} mono />
            <Prop label={t('common.port')} value={c.port || t('dashboard.default', { port: defaultPort(c.protocol) })} />
            <Prop label={t('dashboard.protocol')} value={protocolLabel(c.protocol)} />
            {c.description && <Prop label={t('common.description')} value={c.description} />}
          </section>
          <section className="card">
            <h3>{t('dashboard.credentials')}</h3>
            <Prop label={t('common.target_account')} value={c.targetUser || (c.accessMethod === 'zsp' ? t('dashboard.ephemeral_account_zsp') : '')} mono />
            <Prop label={t('common.domain')} value={c.domain} />
            <Prop label={t("dashboard.access_method")} value={accessLabel(c)} />
            <Prop label={t('dashboard.authentication')} value={c.protocol === 'rdp' ? t('dashboard.pam_mfa_caching_password') : isDatabase(c.protocol) ? t('dashboard.database_mfa_caching_token') : t('dashboard.pam_mfa_caching_ssh')} />
          </section>
          <section className="card">
            <h3>PAM</h3>
            <Prop label={t('dashboard.source')} value={c.source === 'pam' ? t('dashboard.pam_portal') : t('common.local_entry')} />
            <Prop label={t('dashboard.platform')} value={c.platformId || c.platformType || c.osType} />
            <Prop label={t('dashboard.network')} value={c.networkName} />
            <Prop label={t('dashboard.last_opened')} value={c.lastUsed ? since(c.lastUsed) : ''} />
          </section>
        </div>
        {sessionsBlock}
      </div>
    );
  }

  if (f) {
    const list = folderConnections(f);
    return (
      <div className="dashboard">
        <div className="entry-hero">
          <span className="folder-hero"><Folder size={28} /></span>
          <div className="entry-hero-text">
            <h2>{f.name}</h2>
            <div className="muted">
              {list.length > 1 ? t('common.entries', { n: list.length }) : t('dashboard.entry', { n: list.length })} · {list.filter((x) => x.protocol === 'rdp').length} RDP ·{' '}
              {list.filter((x) => x.protocol === 'ssh').length} SSH · {list.filter((x) => x.protocol === 'postgres').length} PostgreSQL
              {list.some((x) => x.protocol === 'mysql') ? ` · ${list.filter((x) => x.protocol === 'mysql').length} MySQL` : ''}
            </div>
          </div>
        </div>
        <div className="tile-grid">
          {list.map((x) => (
            <ConnTile key={x.id} c={x} busy={p.connecting.has(x.id)} onSelect={() => p.onSelect(x.id)} onConnect={() => p.onConnect(x)} />
          ))}
          {list.length === 0 && <div className="empty-state">{t('dashboard.folder_empty')}</div>}
        </div>
        {sessionsBlock}
      </div>
    );
  }

  const recent = p.connections.filter((x) => x.lastUsed).sort((a, b) => b.lastUsed.localeCompare(a.lastUsed)).slice(0, 8);
  const favorites = p.connections.filter((x) => x.favorite).slice(0, 8);
  return (
    <div className="dashboard">
      <div className="welcome">
        <div className="brand-mark"><ShieldCheck size={26} /></div>
        <div>
          <h2>{p.state.username ? t('dashboard.welcome_2', { name: p.state.username.split('@')[0] }) : t('dashboard.welcome')}</h2>
          <div className="muted">
            {t('dashboard.tenant')} <strong>{p.state.tenants.map((x) => x.subdomain || x.key).join(', ') || '—'}</strong> · {t('dashboard.connections_available', { n: p.connections.length })}
          </div>
        </div>
      </div>
      <div className="stats">
        <div className="stat"><Monitor size={18} /><strong>{p.connections.filter((x) => x.protocol === 'rdp').length}</strong><span>{t('dashboard.rdp_machines')}</span></div>
        <div className="stat"><SquareTerminal size={18} /><strong>{p.connections.filter((x) => x.protocol === 'ssh').length}</strong><span>{t('dashboard.ssh_machines')}</span></div>
        <div className="stat"><DatabaseIcon size={18} /><strong>{p.connections.filter((x) => isDatabase(x.protocol)).length}</strong><span>{t('dashboard.databases')}</span></div>
        <div className="stat"><Star size={18} /><strong>{p.connections.filter((x) => x.favorite).length}</strong><span>{t('common.favourites')}</span></div>
        <div className="stat"><Clock size={18} /><strong>{p.sessions.length + p.sshTabs.length}</strong><span>{t('dashboard.active_sessions')}</span></div>
      </div>
      {sessionsBlock}
      {favorites.length > 0 && (
        <section>
          <h3 className="section-title">{t('common.favourites')}</h3>
          <div className="tile-grid">
            {favorites.map((x) => (
              <ConnTile key={x.id} c={x} busy={p.connecting.has(x.id)} onSelect={() => p.onSelect(x.id)} onConnect={() => p.onConnect(x)} />
            ))}
          </div>
        </section>
      )}
      {recent.length > 0 && (
        <section>
          <h3 className="section-title">{t('dashboard.recently_used')}</h3>
          <div className="tile-grid">
            {recent.map((x) => (
              <ConnTile key={x.id} c={x} busy={p.connecting.has(x.id)} onSelect={() => p.onSelect(x.id)} onConnect={() => p.onConnect(x)} />
            ))}
          </div>
        </section>
      )}
      {recent.length === 0 && favorites.length === 0 && (
        <div className="empty-state">
          {t("dashboard.select_machine_in_tree")}
        </div>
      )}
    </div>
  );
}

function statusLabel(s: string) {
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
