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
} from 'lucide-react';
import { api } from '../api';
import type { AppState, Connection, ExternalSession } from '../api';
import type { FolderNode } from '../tree';
import { folderConnections } from '../tree';
import { accessLabel, ProtocolIcon, protocolLabel } from './icons';

interface Props {
  state: AppState;
  connections: Connection[];
  selectedConn: Connection | null;
  selectedFolder: FolderNode | null;
  sessions: ExternalSession[];
  sshTabs: { kind: 'ssh' | 'rdp' | 'sftp'; tabId: string; connectionId: string; title: string; status: string; detached?: boolean }[];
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
  if (s < 60) return "à l'instant";
  if (s < 3600) return `il y a ${Math.floor(s / 60)} min`;
  if (s < 86400) return `il y a ${Math.floor(s / 3600)} h`;
  return d.toLocaleDateString('fr-FR', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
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
        title="Ouvrir la session"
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
      <h3>Sessions actives</h3>
      <div className="session-list">
        {p.sshTabs.map((t) => (
          <div key={t.tabId} className="session-row" onDoubleClick={() => p.onFocusTab(t.tabId)}>
            {t.kind === 'rdp' ? (
              <span className="proto-icon proto-rdp small"><Monitor size={12} /></span>
            ) : t.kind === 'sftp' ? (
              <span className="proto-icon proto-ssh small"><FolderSync size={12} /></span>
            ) : (
              <span className="proto-icon proto-ssh small"><SquareTerminal size={12} /></span>
            )}
            <span className="session-name">{t.title}</span>
            <span className={`badge status-${t.status}`}>{statusLabel(t.status)}</span>
            <span className="muted">{t.kind === 'rdp' ? (t.detached ? 'Bureau à distance (fenêtre détachée)' : 'Bureau à distance intégré') : t.kind === 'sftp' ? 'Transfert de fichiers' : 'Terminal intégré'}</span>
            <button className="btn small ghost" onClick={() => p.onFocusTab(t.tabId)}>Afficher</button>
            <button className="icon-btn small" title="Fermer" onClick={() => p.onCloseTab(t.tabId)}><X size={14} /></button>
          </div>
        ))}
        {p.sessions.map((s) => (
          <div key={s.id} className="session-row">
            <span className="proto-icon proto-rdp small"><Monitor size={12} /></span>
            <span className="session-name">{s.name}</span>
            <span className="badge status-connected">FreeRDP</span>
            <span className="muted">{s.target} · {since(s.startedAt)}</span>
            <span />
            <button className="icon-btn small" title="Terminer la session" onClick={() => p.onKill(s.id)}><X size={14} /></button>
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
          <button className={`icon-btn big ${c.favorite ? 'fav-on' : ''}`} title="Favori" onClick={() => p.onToggleFavorite(c)}>
            <Star size={18} />
          </button>
        </div>

        <div className="action-bar">
          <button className="btn primary large" disabled={busy} onClick={() => p.onConnect(c)}>
            <Play size={17} /> {busy ? 'Connexion…' : 'Ouvrir la session'}
          </button>
          {c.protocol === 'ssh' && (
            <button className="btn" onClick={() => p.onSftp(c)}>
              <FolderSync size={15} /> Transfert de fichiers
            </button>
          )}
          <button className="btn" onClick={() => p.onInfo(c)}>
            <Link2 size={15} /> Chaîne de connexion PAM
          </button>
          <button className="btn" onClick={() => api.copy(c.address)}>
            <Copy size={15} /> Copier l'adresse
          </button>
          {c.source === 'local' && (
            <button className="btn" onClick={() => p.onEdit(c)}>
              <Pencil size={15} /> Modifier
            </button>
          )}
        </div>

        <div className="cards-grid">
          <section className="card">
            <h3>Général</h3>
            <Prop label="Nom" value={c.name} />
            <Prop label="Hôte" value={c.address} mono />
            <Prop label="Port" value={c.port || (c.protocol === 'rdp' ? '3389 (défaut)' : '22 (défaut)')} />
            <Prop label="Protocole" value={protocolLabel(c.protocol)} />
            {c.description && <Prop label="Description" value={c.description} />}
          </section>
          <section className="card">
            <h3>Identifiants</h3>
            <Prop label="Compte cible" value={c.targetUser || (c.accessMethod === 'zsp' ? 'Compte éphémère (ZSP)' : '')} mono />
            <Prop label="Domaine" value={c.domain} />
            <Prop label="Méthode d'accès" value={accessLabel(c)} />
            <Prop label="Authentification" value={c.protocol === 'rdp' ? 'Mot de passe MFA caching PAM' : 'Clé SSH MFA caching PAM'} />
          </section>
          <section className="card">
            <h3>PAM</h3>
            <Prop label="Source" value={c.source === 'pam' ? 'Portail PAM' : 'Entrée locale'} />
            <Prop label="Plateforme" value={c.platformId || c.platformType || c.osType} />
            <Prop label="Réseau" value={c.networkName} />
            <Prop label="Dernière ouverture" value={c.lastUsed ? since(c.lastUsed) : ''} />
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
              {list.length} entrée{list.length > 1 ? 's' : ''} · {list.filter((x) => x.protocol === 'rdp').length} RDP ·{' '}
              {list.filter((x) => x.protocol === 'ssh').length} SSH
            </div>
          </div>
        </div>
        <div className="tile-grid">
          {list.map((x) => (
            <ConnTile key={x.id} c={x} busy={p.connecting.has(x.id)} onSelect={() => p.onSelect(x.id)} onConnect={() => p.onConnect(x)} />
          ))}
          {list.length === 0 && <div className="empty-state">Ce dossier est vide.</div>}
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
          <h2>Bienvenue{p.state.username ? `, ${p.state.username.split('@')[0]}` : ''}</h2>
          <div className="muted">
            Tenant <strong>{p.state.subdomain || '—'}</strong> · {p.connections.length} connexions disponibles
          </div>
        </div>
      </div>
      <div className="stats">
        <div className="stat"><Monitor size={18} /><strong>{p.connections.filter((x) => x.protocol === 'rdp').length}</strong><span>Machines RDP</span></div>
        <div className="stat"><SquareTerminal size={18} /><strong>{p.connections.filter((x) => x.protocol === 'ssh').length}</strong><span>Machines SSH</span></div>
        <div className="stat"><Star size={18} /><strong>{p.connections.filter((x) => x.favorite).length}</strong><span>Favoris</span></div>
        <div className="stat"><Clock size={18} /><strong>{p.sessions.length + p.sshTabs.length}</strong><span>Sessions actives</span></div>
      </div>
      {sessionsBlock}
      {favorites.length > 0 && (
        <section>
          <h3 className="section-title">Favoris</h3>
          <div className="tile-grid">
            {favorites.map((x) => (
              <ConnTile key={x.id} c={x} busy={p.connecting.has(x.id)} onSelect={() => p.onSelect(x.id)} onConnect={() => p.onConnect(x)} />
            ))}
          </div>
        </section>
      )}
      {recent.length > 0 && (
        <section>
          <h3 className="section-title">Récemment utilisées</h3>
          <div className="tile-grid">
            {recent.map((x) => (
              <ConnTile key={x.id} c={x} busy={p.connecting.has(x.id)} onSelect={() => p.onSelect(x.id)} onConnect={() => p.onConnect(x)} />
            ))}
          </div>
        </section>
      )}
      {recent.length === 0 && favorites.length === 0 && (
        <div className="empty-state">
          Sélectionnez une machine dans l'arborescence puis double-cliquez pour ouvrir la session.
        </div>
      )}
    </div>
  );
}

function statusLabel(s: string) {
  switch (s) {
    case 'connecting':
      return 'Connexion…';
    case 'connected':
      return 'Connecté';
    case 'closed':
      return 'Terminée';
    case 'error':
      return 'Erreur';
    default:
      return s;
  }
}
