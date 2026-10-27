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
import { api } from '../api';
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
  if (s < 60) return t("à l'instant");
  if (s < 3600) return t('il y a {n} min', { n: Math.floor(s / 60) });
  if (s < 86400) return t('il y a {n} h', { n: Math.floor(s / 3600) });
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
        title={t('Ouvrir la session')}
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
      <h3>{t('Sessions actives')}</h3>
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
            <span className="muted">{tab.kind === 'rdp' ? (tab.detached ? t('Bureau à distance (fenêtre détachée)') : t('Bureau à distance intégré')) : tab.kind === 'sftp' ? t('Transfert de fichiers') : tab.kind === 'db' ? t('Base de données') : tab.kind === 'psql' ? t('psql (ligne de commande)') : t('Terminal intégré')}</span>
            <button className="btn small ghost" onClick={() => p.onFocusTab(tab.tabId)}>{t('Afficher')}</button>
            <button className="icon-btn small" title={t('Fermer')} onClick={() => p.onCloseTab(tab.tabId)}><X size={14} /></button>
          </div>
        ))}
        {p.sessions.map((s) => (
          <div key={s.id} className="session-row">
            <span className="proto-icon proto-rdp small"><Monitor size={12} /></span>
            <span className="session-name">{s.name}</span>
            <span className="badge status-connected">FreeRDP</span>
            <span className="muted">{s.target} · {since(s.startedAt)}</span>
            <span />
            <button className="icon-btn small" title={t('Terminer la session')} onClick={() => p.onKill(s.id)}><X size={14} /></button>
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
          <button className={`icon-btn big ${c.favorite ? 'fav-on' : ''}`} title={t('Favori')} onClick={() => p.onToggleFavorite(c)}>
            <Star size={18} />
          </button>
        </div>

        <div className="action-bar">
          <button className="btn primary large" disabled={busy} onClick={() => p.onConnect(c)}>
            <Play size={17} /> {busy ? t('Connexion…') : t('Ouvrir la session')}
          </button>
          {c.protocol === 'ssh' && (
            <button className="btn" onClick={() => p.onSftp(c)}>
              <FolderSync size={15} /> {t('Transfert de fichiers')}
            </button>
          )}
          <button className="btn" onClick={() => p.onInfo(c)}>
            <Link2 size={15} /> {t('Chaîne de connexion PAM')}
          </button>
          <button className="btn" onClick={() => api.copy(c.address)}>
            <Copy size={15} /> {t("Copier l'adresse")}
          </button>
          {c.source === 'local' && (
            <button className="btn" onClick={() => p.onEdit(c)}>
              <Pencil size={15} /> {t('Modifier')}
            </button>
          )}
        </div>

        <div className="cards-grid">
          <section className="card">
            <h3>{t('Général')}</h3>
            <Prop label={t('Nom')} value={c.name} />
            <Prop label={t('Hôte')} value={c.address} mono />
            <Prop label={t('Port')} value={c.port || t('{port} (défaut)', { port: defaultPort(c.protocol) })} />
            <Prop label={t('Protocole')} value={protocolLabel(c.protocol)} />
            {c.description && <Prop label={t('Description')} value={c.description} />}
          </section>
          <section className="card">
            <h3>{t('Identifiants')}</h3>
            <Prop label={t('Compte cible')} value={c.targetUser || (c.accessMethod === 'zsp' ? t('Compte éphémère (ZSP)') : '')} mono />
            <Prop label={t('Domaine')} value={c.domain} />
            <Prop label={t("Méthode d'accès")} value={accessLabel(c)} />
            <Prop label={t('Authentification')} value={c.protocol === 'rdp' ? t('Mot de passe MFA caching PAM') : c.protocol === 'postgres' ? t('Jeton MFA caching de base de données') : t('Clé SSH MFA caching PAM')} />
          </section>
          <section className="card">
            <h3>PAM</h3>
            <Prop label={t('Source')} value={c.source === 'pam' ? t('Portail PAM') : t('Entrée locale')} />
            <Prop label={t('Plateforme')} value={c.platformId || c.platformType || c.osType} />
            <Prop label={t('Réseau')} value={c.networkName} />
            <Prop label={t('Dernière ouverture')} value={c.lastUsed ? since(c.lastUsed) : ''} />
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
              {list.length > 1 ? t('{n} entrées', { n: list.length }) : t('{n} entrée', { n: list.length })} · {list.filter((x) => x.protocol === 'rdp').length} RDP ·{' '}
              {list.filter((x) => x.protocol === 'ssh').length} SSH · {list.filter((x) => x.protocol === 'postgres').length} PostgreSQL
            </div>
          </div>
        </div>
        <div className="tile-grid">
          {list.map((x) => (
            <ConnTile key={x.id} c={x} busy={p.connecting.has(x.id)} onSelect={() => p.onSelect(x.id)} onConnect={() => p.onConnect(x)} />
          ))}
          {list.length === 0 && <div className="empty-state">{t('Ce dossier est vide.')}</div>}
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
          <h2>{p.state.username ? t('Bienvenue, {name}', { name: p.state.username.split('@')[0] }) : t('Bienvenue')}</h2>
          <div className="muted">
            {t('Tenant')} <strong>{p.state.subdomain || '—'}</strong> · {t('{n} connexions disponibles', { n: p.connections.length })}
          </div>
        </div>
      </div>
      <div className="stats">
        <div className="stat"><Monitor size={18} /><strong>{p.connections.filter((x) => x.protocol === 'rdp').length}</strong><span>{t('Machines RDP')}</span></div>
        <div className="stat"><SquareTerminal size={18} /><strong>{p.connections.filter((x) => x.protocol === 'ssh').length}</strong><span>{t('Machines SSH')}</span></div>
        <div className="stat"><DatabaseIcon size={18} /><strong>{p.connections.filter((x) => x.protocol === 'postgres').length}</strong><span>{t('Bases PostgreSQL')}</span></div>
        <div className="stat"><Star size={18} /><strong>{p.connections.filter((x) => x.favorite).length}</strong><span>{t('Favoris')}</span></div>
        <div className="stat"><Clock size={18} /><strong>{p.sessions.length + p.sshTabs.length}</strong><span>{t('Sessions actives')}</span></div>
      </div>
      {sessionsBlock}
      {favorites.length > 0 && (
        <section>
          <h3 className="section-title">{t('Favoris')}</h3>
          <div className="tile-grid">
            {favorites.map((x) => (
              <ConnTile key={x.id} c={x} busy={p.connecting.has(x.id)} onSelect={() => p.onSelect(x.id)} onConnect={() => p.onConnect(x)} />
            ))}
          </div>
        </section>
      )}
      {recent.length > 0 && (
        <section>
          <h3 className="section-title">{t('Récemment utilisées')}</h3>
          <div className="tile-grid">
            {recent.map((x) => (
              <ConnTile key={x.id} c={x} busy={p.connecting.has(x.id)} onSelect={() => p.onSelect(x.id)} onConnect={() => p.onConnect(x)} />
            ))}
          </div>
        </section>
      )}
      {recent.length === 0 && favorites.length === 0 && (
        <div className="empty-state">
          {t("Sélectionnez une machine dans l'arborescence puis double-cliquez pour ouvrir la session.")}
        </div>
      )}
    </div>
  );
}

function statusLabel(s: string) {
  switch (s) {
    case 'connecting':
      return t('Connexion…');
    case 'connected':
      return t('Connecté');
    case 'closed':
      return t('Terminée');
    case 'error':
      return t('Erreur');
    default:
      return s;
  }
}
