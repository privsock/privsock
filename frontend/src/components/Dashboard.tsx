import { MouseEvent as ReactMouseEvent, ReactNode, useMemo, useRef } from 'react';
import { Folder, Loader2, Play, Plus, RotateCw, Search, ShieldCheck, Star, X } from 'lucide-react';
import { isDatabase } from '../api';
import type { Connection, ExternalSession } from '../api';
import type { FolderNode } from '../tree';
import { folderConnections } from '../tree';
import { ConnectStepper } from './ConnectStepper';
import { useConnProgress } from './connectStages';
import { accessLabel, defaultPort, ProtocolIcon, protocolLabel, SessionIcon, statusLabel } from './icons';
import { MenuButton, MenuItem } from './ContextMenu';
import { IconButton } from './IconButton';
import { NetworkValue } from './NetworkDialog';
import { AccessActions, accessGated, AccessNotices, AccessPrimaryButton } from '../access/AccessParts';
import { needsAccessRequest } from '../access/access';
import { componentName } from '../psm/psmComponent';
import { rowOffsets, useVirtualRows } from './useVirtualRows';
import type { SessionTab } from '../sessions';
import { locale, t } from '../i18n';

interface Props {
  connections: Connection[];
  selectedConn: Connection | null;
  selectedFolder: FolderNode | null;
  sessions: ExternalSession[];
  tabs: SessionTab[];
  connecting: Set<string>;
  /** Last connection failure, by connection ID (shown until dismissed or retried). */
  errors: Record<string, string>;
  /** Modifier key as shown in shortcuts (⌘ or Ctrl+). */
  mod: string;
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

function since(iso: string): string {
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
function ConnRow({ c, busy, meta, onActivate, onOpen, onMenu }: { c: Connection; busy: boolean; meta?: string; onActivate: () => void; onOpen?: () => void; onMenu: (e: ReactMouseEvent) => void }) {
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

function Section({ title, count, children }: { title: string; count?: number; children: ReactNode }) {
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
function SessionList({ tabs, sessions, p }: { tabs: SessionTab[]; sessions: ExternalSession[]; p: Props }) {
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

/** Failure of the last attempt to open a connection, with Retry. */
function ConnectError({
  c,
  message,
  onRetry,
  onDismiss,
  onRequest,
}: {
  c: Connection;
  message: string;
  onRetry: () => void;
  onDismiss: () => void;
  onRequest?: () => void;
}) {
  return (
    <div className="inline-banner" role="alert">
      <span className="inline-banner-text">
        <strong>{t('app.unable_to_connect_to', { name: c.name })}</strong>
        {message}
      </span>
      <button type="button" className="btn small" onClick={onRetry}>
        <RotateCw size={14} /> {t('common.retry')}
      </button>
      {/* The platform asks for an approval (vaulted accounts are not gated: it may be for the password only). */}
      {onRequest && (
        <button type="button" className="btn small" onClick={onRequest}>
          <ShieldCheck size={14} /> {t('access.request_access')}
        </button>
      )}
      <IconButton small icon={<X size={14} />} label={t('common.close')} onClick={onDismiss} />
    </div>
  );
}

type Prop = [label: string, value: ReactNode, mono?: boolean];

/** Sectioned key / value list; empty values (and empty sections) are left out. */
function Properties({ sections }: { sections: [string, Prop[]][] }) {
  return (
    <div className="props">
      {sections.map(([title, props]) => {
        const shown = props.filter(([, v]) => v !== undefined && v !== '' && v !== 0);
        if (!shown.length) return null;
        return (
          <section key={title}>
            <h3 className="section-title">{title}</h3>
            <dl className="kv">
              {shown.map(([label, value, mono]) => (
                <div key={label} className="kv-row">
                  <dt>{label}</dt>
                  <dd className={mono ? 'mono' : ''}>{value}</dd>
                </div>
              ))}
            </dl>
          </section>
        );
      })}
    </div>
  );
}

function ConnectionDetail({ c, p }: { c: Connection; p: Props }) {
  const busy = p.connecting.has(c.id);
  const error = p.errors[c.id];
  const progress = useConnProgress(c.id);
  const own = p.tabs.filter((x) => x.connectionId === c.id);
  const external = p.sessions.filter((x) => x.connectionId === c.id);
  return (
    <div className="dashboard detail">
      <div className="detail-head">
        <ProtocolIcon protocol={c.protocol} size={20} box={40} />
        <div className="detail-title">
          <h2>
            {c.name}
            {c.favorite && <Star size={16} className="fav-fill" aria-label={t('common.favourite')} />}
          </h2>
          <div className="muted">
            {protocolLabel(c.protocol)} · {c.address}
            {c.port ? `:${c.port}` : ''}
          </div>
        </div>
      </div>

      <div className="detail-actions">
        {/* An approval is required first: "Request access" replaces Open (kept in the menu). */}
        {p.access && accessGated(c, p.access) ? (
          <AccessPrimaryButton c={c} a={p.access} />
        ) : (
          <button type="button" className="btn primary" disabled={busy} onClick={() => p.onConnect(c)}>
            <Play size={16} /> {busy ? t('dashboard.connecting') : t('common.open')}
          </button>
        )}
        <MenuButton
          className="btn icon-only"
          label={t('dashboard.more_actions')}
          items={() => [
            ...(accessGated(c, p.access) ? [{ label: t('common.open_session'), icon: <Play size={14} />, disabled: busy, onClick: () => p.onConnect(c) }] : []),
            ...p.menuFor(c),
          ]}
          align="start"
        />
      </div>

      {p.access && <AccessNotices c={c} a={p.access} />}

      {/* Steps of the connection being opened (or of its failure, explained below). */}
      {(busy || (error && progress?.error)) && (
        <div className="detail-progress">
          <ConnectStepper progress={progress} kind={c.protocol === 'rdp' || c.protocol === 'ssh' || c.protocol === 'psm' ? c.protocol : 'db'} />
        </div>
      )}

      {error && (
        <ConnectError
          c={c}
          message={error}
          onRetry={() => p.onConnect(c)}
          onDismiss={() => p.onDismissError(c.id)}
          onRequest={p.access && needsAccessRequest(c) ? () => p.access?.request(c) : undefined}
        />
      )}

      {(own.length > 0 || external.length > 0) && (
        <Section title={t('dashboard.active_sessions')} count={own.length + external.length}>
          <SessionList tabs={own} sessions={external} p={p} />
        </Section>
      )}

      <Properties
        sections={[
          [
            t('common.general'),
            [
              [t('dashboard.host'), c.address, true],
              [t('common.port'), c.port || (defaultPort(c.protocol) ? t('dashboard.default', { port: defaultPort(c.protocol) }) : '')],
              [t('common.description'), c.description],
            ],
          ],
          [
            t('dashboard.credentials'),
            [
              [t('common.target_account'), c.targetUser || (c.accessMethod === 'zsp' ? t('dashboard.ephemeral_account_zsp') : ''), true],
              [t('common.domain'), c.domain],
              [t('dashboard.access_method'), c.accessMethod ? accessLabel(c) : ''],
              [
                t('dashboard.authentication'),
                c.protocol === 'rdp'
                  ? t('dashboard.pam_mfa_caching_password')
                  : isDatabase(c.protocol)
                    ? t('dashboard.database_mfa_caching_token')
                    : c.protocol === 'psm'
                      ? t('dashboard.psm_html5_gateway')
                      : t('dashboard.pam_mfa_caching_ssh'),
              ],
            ],
          ],
          [
            t('dashboard.pam_section'),
            [
              [t('dashboard.source'), c.source === 'pam' ? t('dashboard.pam_portal') : t('common.local_entry')],
              [t('dashboard.platform'), c.platformId || c.platformType || c.osType],
              [t('dashboard.psm_components'), c.psmComponents?.map(componentName).join(', ')],
              [t('dashboard.network'), c.protocol === 'oracle' || c.protocol === 'psm' ? c.networkName : <NetworkValue c={c} onEdit={p.onSetNetwork} />],
              [t('dashboard.last_opened'), c.lastUsed ? since(c.lastUsed) : ''],
            ],
          ],
        ]}
      />
    </div>
  );
}

function FolderDetail({ f, p }: { f: FolderNode; p: Props }) {
  const list = folderConnections(f);
  return (
    <div className="dashboard detail">
      <div className="detail-head">
        <span className="folder-badge" aria-hidden="true">
          <Folder size={20} />
        </span>
        <div className="detail-title">
          <h2>{f.name}</h2>
          <div className="muted">{list.length > 1 ? t('common.entries', { n: list.length }) : t('dashboard.entry', { n: list.length })}</div>
        </div>
      </div>
      {list.length === 0 ? <p className="muted">{t('dashboard.folder_empty')}</p> : <FolderRows list={list} p={p} />}
    </div>
  );
}

// Height of a connection row (styles.css .conn-row): only the rows in view
// are rendered (a folder may hold tens of thousands of accounts).
const CONN_ROW_HEIGHT = 32;

/** A folder's connections, rendered as they scroll into view. */
function FolderRows({ list, p }: { list: Connection[]; p: Props }) {
  const ref = useRef<HTMLUListElement>(null);
  const offsets = useMemo(() => rowOffsets(list.length, () => CONN_ROW_HEIGHT), [list.length]);
  const { from, to } = useVirtualRows(ref, offsets);
  return (
    <ul className="row-list" ref={ref}>
      <li style={{ height: offsets[from] }} aria-hidden="true" />
      {list.slice(from, to).map((x) => (
        <ConnRow
          key={x.id}
          c={x}
          busy={p.connecting.has(x.id)}
          onActivate={() => p.onSelect(x.id)}
          onOpen={() => p.onConnect(x)}
          onMenu={(e) => p.onRowMenu(e, x)}
        />
      ))}
      <li style={{ height: offsets[list.length] - offsets[to] }} aria-hidden="true" />
    </ul>
  );
}

function EmptyHome({ p }: { p: Props }) {
  const shortcuts: [string, string][] = [
    [`${p.mod}F`, t('dashboard.search_machines')],
    ['↵', t('common.open_session')],
    [`${p.mod}N`, t('app.new_entry')],
    ['F5', t('common.refresh')],
    [`${p.mod === '⌘' ? '⌘⇧' : 'Ctrl+Shift+'}W`, t('dashboard.close_tab')],
  ];
  return (
    <div className="empty-home">
      <h2>{t('dashboard.empty_title')}</h2>
      <p className="muted">{t('dashboard.select_machine_in_tree')}</p>
      <div className="empty-actions">
        <button type="button" className="btn primary" onClick={p.onFocusSearch}>
          <Search size={16} /> {t('dashboard.search_machines')}
        </button>
        <button type="button" className="btn" onClick={p.onNewEntry}>
          <Plus size={16} /> {t('app.new_entry')}
        </button>
      </div>
      <dl className="shortcut-list" aria-label={t('dashboard.shortcuts')}>
        {shortcuts.map(([k, label]) => (
          <div key={k}>
            <dt>
              <kbd>{k}</kbd>
            </dt>
            <dd>{label}</dd>
          </div>
        ))}
      </dl>
    </div>
  );
}

/**
 * Content of the home tab: the selected connection (or folder), otherwise
 * the open sessions, favourites and recent connections as compact lists.
 */
export default function Dashboard(p: Props) {
  if (p.selectedConn) return <ConnectionDetail c={p.selectedConn} p={p} />;
  if (p.selectedFolder) return <FolderDetail f={p.selectedFolder} p={p} />;

  const recent = p.connections.filter((x) => x.lastUsed).sort((a, b) => b.lastUsed.localeCompare(a.lastUsed)).slice(0, 10);
  const favorites = p.connections.filter((x) => x.favorite).sort((a, b) => a.name.localeCompare(b.name));
  const hasSessions = p.tabs.length > 0 || p.sessions.length > 0;
  if (!hasSessions && !recent.length && !favorites.length) return <EmptyHome p={p} />;

  const row = (x: Connection, meta?: string) => (
    <ConnRow key={x.id} c={x} meta={meta} busy={p.connecting.has(x.id)} onActivate={() => !p.connecting.has(x.id) && p.onConnect(x)} onMenu={(e) => p.onRowMenu(e, x)} />
  );
  return (
    <div className="dashboard home">
      {hasSessions && (
        <Section title={t('dashboard.active_sessions')} count={p.tabs.length + p.sessions.length}>
          <SessionList tabs={p.tabs} sessions={p.sessions} p={p} />
        </Section>
      )}
      <div className="home-columns">
        {favorites.length > 0 && (
          <Section title={t('common.favourites')} count={favorites.length}>
            <ul className="row-list">{favorites.map((x) => row(x))}</ul>
          </Section>
        )}
        {recent.length > 0 && (
          <Section title={t('dashboard.recently_used')}>
            <ul className="row-list">{recent.map((x) => row(x, since(x.lastUsed)))}</ul>
          </Section>
        )}
      </div>
    </div>
  );
}
