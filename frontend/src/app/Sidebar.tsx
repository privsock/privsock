import type { RefObject } from 'react';
import { AlertTriangle, Clock, RotateCw, Search, Star, X } from 'lucide-react';
import { IconButton } from '../components/IconButton';
import { t } from '../i18n';
import type { View } from '../tree';
import { ariaShortcut, shortcutLabel } from '../shortcuts';

/**
 * Search field of the navigation (⌘F), with the favourites / recent filters
 * as two toggles inside it (pressing the active one shows everything again).
 */
export function SearchBox({
  inputRef,
  query,
  onQuery,
  view,
  onView,
  filters = true,
}: {
  inputRef: RefObject<HTMLInputElement | null>;
  query: string;
  onQuery: (q: string) => void;
  view: View;
  onView: (v: View) => void;
  /** Shows the favourites / recent toggles (not in a custom view). */
  filters?: boolean;
}) {
  const toggle = (v: View) => onView(view === v ? 'all' : v);
  return (
    <div className="search-box">
      <Search size={14} aria-hidden="true" />
      <input
        ref={inputRef}
        placeholder={t('app.search_f', { key: shortcutLabel('Mod+F') })}
        aria-label={t('app.search')}
        aria-keyshortcuts={ariaShortcut('Mod+F')}
        value={query}
        onChange={(e) => onQuery(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Escape' && query) {
            e.preventDefault();
            onQuery('');
          }
        }}
        spellCheck={false}
      />
      {query && <IconButton small icon={<X size={14} />} label={t('db.clear')} onClick={() => onQuery('')} />}
      {filters && (
        <span className="search-filters" role="group" aria-label={t('app.filter')}>
          <IconButton small icon={<Star size={14} />} label={t('common.favourites')} pressed={view === 'favorites'} onClick={() => toggle('favorites')} />
          <IconButton small icon={<Clock size={14} />} label={t('common.recent')} pressed={view === 'recent'} onClick={() => toggle('recent')} />
        </span>
      )}
    </div>
  );
}

/** Inventory that could not be loaded: the error, with a retry button. */
export function InventoryError({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <div className="inline-banner tree-banner" role="alert">
      <AlertTriangle size={14} />
      <span className="inline-banner-text">
        <strong>{t('app.inventory_failed')}</strong>
        {message}
      </span>
      <button type="button" className="btn small" onClick={onRetry}>
        <RotateCw size={14} /> {t('common.retry')}
      </button>
    </div>
  );
}

/** Placeholder rows while the inventory loads. */
export function TreeSkeleton() {
  const widths = [55, 70, 45, 80, 60, 50, 75, 40];
  return (
    <div className="tree" aria-busy="true" aria-label={t('app.loading_machines')}>
      {widths.map((w, i) => (
        <div key={i} className="skeleton-row" style={{ ['--w' as string]: `${w}%`, paddingLeft: i === 0 ? 8 : 24 }} />
      ))}
    </div>
  );
}
