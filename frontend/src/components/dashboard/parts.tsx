// Pieces shared by the views of the home tab (dashboard).
import { MouseEvent as ReactMouseEvent, ReactNode } from 'react';
import { Loader2, Star, X } from 'lucide-react';
import type { Connection, ExternalSession } from '../../api';
import type { FolderNode } from '../../tree';
import type { AccessActions } from '../../access/AccessParts';
import type { SessionTab } from '../../sessions';
import { locale, t } from '../../i18n';
import type { MenuItem } from '../ContextMenu';
import { IconButton } from '../IconButton';
import { ProtocolIcon, SessionIcon, statusLabel } from '../icons';

export interface DashboardProps {
  connections: Connection[];
  selectedConn: Connection | null;
  selectedFolder: FolderNode | null;
  sessions: ExternalSession[];
  tabs: SessionTab[];
  connecting: Set<string>;
  /** Last connection failure, by connection ID (shown until dismissed or retried). */
  errors: Record<string, string>;
  onConnect: (c: Connection) => void;
  /** Items of the "⋯" menu of a connection (everything but Open). */
  menuFor: (c: Connection) => MenuItem[];
  /** Context menu of a connection row. */
  onRowMenu: (e: ReactMouseEvent, c: Connection) => void;
  onSelect: (id: string) => void;
  onDismissError: (id: string) => void;
  onKill: (id: string) => void;
  onFocusTab: (tabId: string) => void;
  onCloseTab: (tabId: string) => void;
  onNewEntry: () => void;
  onFocusSearch: () => void;
  /** Opens the network dialog of a connection (the edit button of the Network row). */
  onSetNetwork?: (c: Connection) => void;
  /** Access requests (targets requiring an approval, frontend/src/access). */
  access?: AccessActions;
}

export function since(iso: string): string {
  const d = new Date(iso);
  if (isNaN(d.getTime())) return '';
  const s = Math.round((Date.now() - d.getTime()) / 1000);
  if (s < 60) return t('dashboard.just_now');
  if (s < 3600) return t('dashboard.min_ago', { n: Math.floor(s / 60) });
  if (s < 86400) return t('dashboard.h_ago', { n: Math.floor(s / 3600) });
  return d.toLocaleDateString(locale(), { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
}

const address = (c: Connection) => (c.targetUser ? `${c.targetUser} @ ${c.address}` : c.address);

/** Dense row of a connection: protocol, name, address; a click (or Enter) activates it. */
export function DashRow({ c, busy, meta, onActivate, onOpen, onMenu }: { c: Connection; busy: boolean; meta?: string; onActivate: () => void; onOpen?: () => void; onMenu: (e: ReactMouseEvent) => void }) {
  return (
    <li>
      <button type="button" className="conn-row" aria-busy={busy || undefined} onClick={onActivate} onDoubleClick={onOpen} onContextMenu={onMenu}>
        <ProtocolIcon protocol={c.protocol} size={14} box={24} />
        <span className="conn-row-name">{c.name}</span>
        <span className="conn-row-sub">{address(c)}</span>
        {busy ? <Loader2 size={14} className="spin conn-row-meta" aria-label={t('dashboard.connecting')} /> : meta && <span className="conn-row-meta">{meta}</span>}
        {c.favorite && <Star size={14} className="fav-fill" aria-label={t('common.favourite')} />}
      </button>
    </li>
  );
}

export function Section({ title, count, children }: { title: string; count?: number; children: ReactNode }) {
  return (
    <section className="home-section">
      <h3 className="section-title">
        {title}
        {count !== undefined && <span className="section-count">{count}</span>}
      </h3>
      {children}
    </section>
  );
}

function kindLabel(tab: SessionTab) {
  switch (tab.kind) {
    case 'rdp':
      return tab.detached ? t('dashboard.remote_desktop_detached_window') : t('dashboard.embedded_remote_desktop');
    case 'sftp':
      return t('dashboard.file_transfer');
    case 'db':
      return t('common.database');
    case 'psql':
      return t('dashboard.psql_command_line');
    default:
      return t('dashboard.embedded_terminal');
  }
}

/** Open sessions: tabs (shown on click or Enter) and external client processes. */
export function SessionList({ tabs, sessions, p }: { tabs: SessionTab[]; sessions: ExternalSession[]; p: DashboardProps }) {
  return (
    <ul className="row-list">
      {tabs.map((tab) => (
        <li key={tab.tabId} className="row-with-action">
          <button type="button" className="conn-row" onClick={() => p.onFocusTab(tab.tabId)} title={`${tab.title} — ${statusLabel(tab.status)}`}>
            <SessionIcon kind={tab.kind} status={tab.status} protocol={tab.protocol} size={16} />
            <span className="conn-row-name">{tab.title}</span>
            <span className="conn-row-sub">{kindLabel(tab)}</span>
            <span className="conn-row-meta">{statusLabel(tab.status)}</span>
          </button>
          <IconButton small icon={<X size={14} />} label={t('common.close')} onClick={() => p.onCloseTab(tab.tabId)} />
        </li>
      ))}
      {sessions.map((s) => (
        <li key={s.id} className="row-with-action">
          <div className="conn-row static">
            <SessionIcon kind="rdp" status="connected" size={16} />
            <span className="conn-row-name">{s.name}</span>
            <span className="conn-row-sub">{s.target}</span>
            <span className="conn-row-meta">{since(s.startedAt)}</span>
          </div>
          <IconButton small icon={<X size={14} />} label={t('dashboard.end_session')} onClick={() => p.onKill(s.id)} />
        </li>
      ))}
    </ul>
  );
}
