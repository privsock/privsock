// Toolbar of the data editor: paging, refresh, row operations, submit /
// revert of the pending changes, and the page's SELECT in a console.
import { ChevronFirst, ChevronLast, ChevronLeft, ChevronRight, CopyPlus, Lock, Plus, RefreshCw, RotateCcw, SquareTerminal, Trash2, Upload } from 'lucide-react';
import { locale, t } from '../i18n';
import { shortcutLabel } from '../shortcuts';

export const PAGE_SIZES = [100, 500, 1000];

export interface Query {
  where: string;
  orderBy: string;
  limit: number;
  offset: number;
}

/**
 * Position of a page: `total` is -1 when the server did not count the rows (a
 * full page then means there may be a next one), `count` the rows read.
 */
export function pagingInfo(q: Pick<Query, 'offset' | 'limit'>, total: number, count: number) {
  return {
    hasNext: total >= 0 ? q.offset + q.limit < total : count >= q.limit,
    /** Offset of the last page (0 when unknown). */
    lastOffset: total > 0 ? Math.floor((total - 1) / q.limit) * q.limit : 0,
    /** First and last row numbers shown (1-based). */
    from: q.offset + 1,
    to: q.offset + count,
  };
}

export interface DataEditorToolbarProps {
  query: Query;
  /** Rows counted by the server (-1: not counted), rows of the page; null before the first page. */
  page: { total: number; count: number } | null;
  loading: boolean;
  editable: boolean;
  /** Selected rows. */
  selCount: number;
  nChanges: number;
  /** Changes the query (paging); the editor asks first when changes would be lost. */
  go: (q: Partial<Query>) => void;
  onRefresh: () => void;
  onAddRow: () => void;
  onDuplicate: () => void;
  onDelete: () => void;
  onSubmit: () => void;
  onRevert: () => void;
  /** Opens the page's SELECT in a console; unset before the first page. */
  onOpenConsole?: () => void;
}

export default function DataEditorToolbar(p: DataEditorToolbarProps) {
  const { query, page, loading } = p;
  const total = page ? page.total : -1;
  const count = page ? page.count : 0;
  const nf = (n: number) => n.toLocaleString(locale());
  const { hasNext, lastOffset, from, to } = pagingInfo(query, total, count);
  const rangeLabel = !page
    ? ''
    : count === 0
      ? t('db.no_rows')
      : total >= 0
        ? t('db.of', { from: nf(from), to: nf(to), total: nf(total) })
        : t('db.range', { from: nf(from), to: nf(to) });
  const dirty = p.nChanges > 0;

  return (
    <div className="dbc-toolbar">
      <div className="dbe-paging">
        <button className="icon-btn small" title={t('db.first_page')} aria-label={t('db.first_page')} disabled={loading || query.offset === 0} onClick={() => p.go({ offset: 0 })}>
          <ChevronFirst size={14} />
        </button>
        <button className="icon-btn small" title={t('db.previous_page')} aria-label={t('db.previous_page')} disabled={loading || query.offset === 0} onClick={() => p.go({ offset: Math.max(0, query.offset - query.limit) })}>
          <ChevronLeft size={14} />
        </button>
        <span className="dbe-range">{rangeLabel}</span>
        <button className="icon-btn small" title={t('db.next_page')} aria-label={t('db.next_page')} disabled={loading || !hasNext} onClick={() => p.go({ offset: query.offset + query.limit })}>
          <ChevronRight size={14} />
        </button>
        <button className="icon-btn small" title={t('db.last_page')} aria-label={t('db.last_page')} disabled={loading || total < 0 || query.offset >= lastOffset} onClick={() => p.go({ offset: lastOffset })}>
          <ChevronLast size={14} />
        </button>
        <select className="dbe-select" value={query.limit} title={t('db.rows_per_page')} onChange={(e) => p.go({ limit: Number(e.target.value), offset: 0 })}>
          {PAGE_SIZES.map((n) => (
            <option key={n} value={n}>
              {n}
            </option>
          ))}
        </select>
      </div>
      <button className="icon-btn small" title={t('common.refresh_key', { key: shortcutLabel('F5') })} aria-label={t('common.refresh_key', { key: shortcutLabel('F5') })} disabled={loading} onClick={p.onRefresh}>
        <RefreshCw size={14} className={loading ? 'spin' : ''} />
      </button>
      <span className="dbc-sep" />
      {p.editable ? (
        <>
          <button className="icon-btn small" title={t('db.add_row')} aria-label={t('db.add_row')} onClick={p.onAddRow} disabled={loading}>
            <Plus size={14} />
          </button>
          <button className="icon-btn small" title={t('db.duplicate_row')} aria-label={t('db.duplicate_row')} onClick={p.onDuplicate} disabled={loading || !p.selCount}>
            <CopyPlus size={14} />
          </button>
          <button className="icon-btn small" title={t('db.delete_rows')} aria-label={t('db.delete_rows')} onClick={p.onDelete} disabled={loading || !p.selCount}>
            <Trash2 size={14} />
          </button>
          <span className="dbc-sep" />
          <button className="btn small primary" onClick={p.onSubmit} disabled={!dirty || loading} title={t('db.submit_changes')}>
            <Upload size={14} />
            {t('common.submit')}
            {p.nChanges > 0 && <span className="dbe-count">{p.nChanges}</span>}
          </button>
          <button className="btn small" onClick={p.onRevert} disabled={!dirty}>
            <RotateCcw size={14} />
            {t('db.revert_changes')}
          </button>
        </>
      ) : (
        page && (
          <span className="dbc-badge" title={t('db.views_and_objects_without')}>
            <Lock size={11} />
            {t('db.read_only')}
          </span>
        )
      )}
      <span className="spacer" />
      <button className="btn small ghost" onClick={p.onOpenConsole} disabled={!p.onOpenConsole}>
        <SquareTerminal size={14} />
        {t('db.open_in_console')}
      </button>
    </div>
  );
}
