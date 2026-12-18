import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { AlertTriangle, Check, CheckCircle2, Copy, Info, Search, Trash2, X, XCircle } from 'lucide-react';
import { t } from '../i18n';
import { shortcutLabel } from '../shortcuts';
import { useAsk } from './Ask';
import { CopyButton, useCopied } from './CopyButton';
import { IconButton } from './IconButton';
import { useLayer } from './layers';
import { filterNotices, formatNotice, Notice, NoticeFilter, NoticeHistory, noticeTime, notices, useNotices } from './notifications';

const icons = {
  success: CheckCircle2,
  error: XCircle,
  info: Info,
  warning: AlertTriangle,
};

function kindLabel(kind: Notice['kind']) {
  switch (kind) {
    case 'error':
      return t('common.error');
    case 'warning':
      return t('notifications.kind_warning');
    case 'success':
      return t('notifications.kind_success');
    default:
      return t('notifications.kind_info');
  }
}

/**
 * Side panel of the notifications shown during the session (every toast):
 * filter by kind, search, copy an entry or the list, clear. Over the right of
 * the window, under the header; Escape closes it (when it is the top layer).
 * Its entries are read while it is open.
 */
export default function NotificationsPanel({ onClose, history = notices }: { onClose: () => void; history?: NoticeHistory }) {
  const ask = useAsk();
  const { entries } = useNotices(history);
  const [filter, setFilter] = useState<NoticeFilter>('all');
  const [query, setQuery] = useState('');
  const [copiedAll, copyAll] = useCopied();
  const ref = useRef<HTMLElement>(null);
  const search = useRef<HTMLInputElement>(null);
  const titleId = useId();
  useLayer(onClose);

  const shown = useMemo(() => filterNotices(entries, filter, query), [entries, filter, query]);

  // Read while open; the focus goes to the search field, and back to where it
  // was (the header button) when the panel closes.
  useEffect(() => {
    history.setOpen(true);
    const previous = document.activeElement as HTMLElement | null;
    search.current?.focus();
    return () => {
      history.setOpen(false);
      const root = ref.current;
      const lost = !document.activeElement || document.activeElement === document.body || !!root?.contains(document.activeElement);
      if (lost && previous?.isConnected) previous.focus();
    };
  }, [history]);

  const clear = async () => {
    const ok = await ask.confirm({ title: t('notifications.clear'), message: t('notifications.clear_message', { n: entries.length }), confirmLabel: t('notifications.clear'), danger: true });
    if (ok) history.clear();
  };

  const filters: [NoticeFilter, string][] = [
    ['all', t('notifications.filter_all')],
    ['errors', t('notifications.filter_errors')],
    ['warnings', t('notifications.filter_warnings')],
    ['info', t('notifications.filter_info')],
  ];

  return (
    <aside className="notices-panel" ref={ref} aria-labelledby={titleId}>
      <div className="notices-head">
        <h2 id={titleId}>{t('notifications.title')}</h2>
        <span className="section-count">{entries.length}</span>
        <span className="spacer" />
        <IconButton
          small
          icon={copiedAll ? <Check size={14} className="ok" /> : <Copy size={14} />}
          label={t('notifications.copy_all')}
          disabled={!shown.length}
          onClick={() => copyAll(shown.slice().reverse().map(formatNotice).join('\n\n'))}
        />
        <IconButton small icon={<Trash2 size={14} />} label={t('notifications.clear')} disabled={!entries.length} onClick={clear} />
        <IconButton small icon={<X size={14} />} label={t('common.close')} shortcut={shortcutLabel('Escape')} onClick={onClose} />
      </div>
      <div className="notices-tools">
        <div className="segmented notices-filters" role="group" aria-label={t('notifications.filter')}>
          {filters.map(([f, label]) => (
            <button key={f} type="button" className={filter === f ? 'on' : ''} aria-pressed={filter === f} onClick={() => setFilter(f)}>
              {label}
            </button>
          ))}
        </div>
        <label className="search-box notices-search">
          <Search size={14} aria-hidden="true" />
          <input
            ref={search}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              // Escape clears the search first, then closes the panel.
              if (e.key === 'Escape' && query) {
                e.preventDefault();
                setQuery('');
              }
            }}
            placeholder={t('notifications.search')}
            aria-label={t('notifications.search')}
            spellCheck={false}
          />
        </label>
      </div>
      {shown.length ? (
        <ul className="notices-list">
          {shown.map((n) => {
            const Icon = icons[n.kind];
            return (
              <li key={n.id} className={`notice notice-${n.kind}`}>
                <Icon size={16} className="notice-icon" aria-label={kindLabel(n.kind)} />
                <div className="notice-body">
                  <div className="notice-top">
                    <span className="notice-title">{n.title}</span>
                    <time className="notice-time" dateTime={new Date(n.time).toISOString()}>
                      {noticeTime(n)}
                    </time>
                  </div>
                  {n.source && <div className="notice-source">{n.source}</div>}
                  {n.detail && <div className="notice-detail">{n.detail}</div>}
                </div>
                <CopyButton className="icon-btn small notice-copy" size={14} text={formatNotice(n)} title={t('notifications.copy')} />
              </li>
            );
          })}
        </ul>
      ) : (
        <div className="notices-empty">{entries.length ? t('notifications.no_match') : t('notifications.empty')}</div>
      )}
    </aside>
  );
}
