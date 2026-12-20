// Home tab without selection: sessions, favourites, recent connections.
import { Plus, Search } from 'lucide-react';
import type { Connection } from '../../api';
import { t } from '../../i18n';
import { shortcutLabel } from '../../shortcuts';
import { DashboardProps, DashRow, Section, SessionList, since } from './parts';

function EmptyHome({ p }: { p: DashboardProps }) {
  const shortcuts: [string, string][] = [
    [shortcutLabel('Mod+F'), t('dashboard.search_machines')],
    [shortcutLabel('Enter'), t('common.open_session')],
    [shortcutLabel('Mod+N'), t('app.new_entry')],
    ['F5', t('common.refresh')],
    [shortcutLabel('Mod+Shift+W'), t('dashboard.close_tab')],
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

/** The open sessions, favourites and recent connections as compact lists (or a welcome without any). */
export default function Home(p: DashboardProps) {
  const recent = p.connections.filter((x) => x.lastUsed).sort((a, b) => b.lastUsed.localeCompare(a.lastUsed)).slice(0, 10);
  const favorites = p.connections.filter((x) => x.favorite).sort((a, b) => a.name.localeCompare(b.name));
  const hasSessions = p.tabs.length > 0 || p.sessions.length > 0;
  if (!hasSessions && !recent.length && !favorites.length) return <EmptyHome p={p} />;

  const row = (x: Connection, meta?: string) => (
    <DashRow key={x.id} c={x} meta={meta} busy={p.connecting.has(x.id)} onActivate={() => !p.connecting.has(x.id) && p.onConnect(x)} onMenu={(e) => p.onRowMenu(e, x)} />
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
