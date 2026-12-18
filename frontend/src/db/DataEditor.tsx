import { KeyboardEvent as ReactKeyboardEvent, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ChevronFirst,
  ChevronLast,
  ChevronLeft,
  ChevronRight,
  CopyPlus,
  Eraser,
  Loader2,
  Lock,
  Pencil,
  Plus,
  RefreshCw,
  RotateCcw,
  SquareTerminal,
  Trash2,
  Upload,
  XCircle,
} from 'lucide-react';
import { errorMessage } from '../api';
import { useAsk } from '../components/Ask';
import { MenuItem } from '../components/ContextMenu';
import { useToast } from '../components/Toasts';
import { locale, t } from '../i18n';
import { shortcutLabel } from '../shortcuts';
import { Cell, dbapi, RelationKind, TableData } from './dbapi';
import { qualifiedFor, rowIdName, useDialect } from './dialect';
import { buildChanges, changeCount, NewCell, newRow, noChanges, Pending, view } from './grid-changes';
import { CellEditor, ChangesPreview, Move } from './grid-editor';
import { isolateKeys } from './grid-keys';
import ResultGrid, { CellPos, GridHandle, GridSelection, selectedRows } from './ResultGrid';
import './console.css';

export interface DataEditorProps {
  tabId: string;
  db: string;
  schema: string;
  table: string;
  kind: RelationKind;
  active: boolean;
  /** Opens a console with this SQL (e.g. the current SELECT). */
  onOpenConsole: (sql: string) => void;
  /** Reports whether changes are pending (closing the tab asks first). */
  onDirty?: (dirty: boolean) => void;
}

const PAGE_SIZES = [100, 500, 1000];

interface Query {
  where: string;
  orderBy: string;
  limit: number;
  offset: number;
}

export default function DataEditor({ tabId, db, schema, table, active, onOpenConsole, onDirty }: DataEditorProps) {
  const toast = useToast();
  const ask = useAsk();
  const grid = useRef<GridHandle>(null);
  const [query, setQuery] = useState<Query>({ where: '', orderBy: '', limit: 100, offset: 0 });
  const [whereInput, setWhereInput] = useState('');
  const [orderInput, setOrderInput] = useState('');
  const [data, setData] = useState<TableData | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [reload, setReload] = useState(0);
  const [pending, setPending] = useState<Pending>(noChanges);
  const [editing, setEditing] = useState<(CellPos & { typed?: string }) | null>(null);
  const [preview, setPreview] = useState<{ sql: string; error: string; loading: boolean; applying: boolean } | null>(null);
  const [selRows, setSelRows] = useState<number[]>([]);

  const dialect = useDialect();
  const name = qualifiedFor(dialect, schema, table);
  const editable = !!data?.editable;
  const { skip, columns } = useMemo(() => view(data), [data]);
  const origRows = data?.result.rows || [];
  const nIns = pending.inserts.length;
  const dirty = changeCount(pending) > 0;
  const onDirtyRef = useRef(onDirty);
  onDirtyRef.current = onDirty;
  // Block body: the callback's result must not become the effect's cleanup.
  useEffect(() => {
    onDirtyRef.current?.(dirty);
  }, [dirty]);

  // ------------------------------------------------------------ loading
  useEffect(() => {
    let alive = true;
    setLoading(true);
    setError('');
    dbapi
      .tableData(tabId, db, schema, table, query)
      .then((d) => {
        if (!alive) return;
        setData(d);
        setPending(noChanges());
        setEditing(null);
      })
      .catch((e) => alive && setError(errorMessage(e)))
      .finally(() => alive && setLoading(false));
    return () => {
      alive = false;
    };
  }, [tabId, db, schema, table, query, reload]);

  useEffect(() => {
    if (active) requestAnimationFrame(() => grid.current?.focus());
  }, [active]);

  /** Runs f, after confirmation when changes would be lost. */
  const guard = async (f: () => void) => {
    if (dirty) {
      const ok = await ask.confirm({
        title: t('db.uncommitted_changes'),
        message: t('db.pending_changes_will_lost'),
        confirmLabel: t('db.discard_changes'),
        danger: true,
      });
      if (!ok) return;
    }
    f();
  };

  const go = (q: Partial<Query>) => guard(() => setQuery((old) => ({ ...old, ...q })));
  const refresh = () => guard(() => setReload((n) => n + 1));
  const applyFilter = () => go({ where: whereInput.trim(), orderBy: orderInput.trim(), offset: 0 });

  // ------------------------------------------------------------ displayed rows
  const rows: Cell[][] = useMemo(() => {
    const out: Cell[][] = pending.inserts.map((r) => r.values.map((v) => (v === undefined ? '' : v)));
    origRows.forEach((r, i) => {
      const vis = skip ? r.slice(skip) : r;
      const m = pending.edits.get(i);
      if (!m || !m.size) out.push(vis);
      else out.push(vis.map((v, c) => (m.has(c) ? (m.get(c) as Cell) : v)));
    });
    return out;
  }, [origRows, skip, pending]);

  const rowClass = useCallback(
    (r: number) => {
      if (r < nIns) return 'row-new';
      const o = r - nIns;
      if (pending.deleted.has(o)) return 'row-deleted';
      return pending.edits.get(o)?.size ? 'row-modified' : undefined;
    },
    [nIns, pending],
  );
  const cellClass = useCallback(
    (r: number, c: number) => {
      if (r < nIns) return pending.inserts[r].values[c] === undefined ? 'is-default' : 'cell-modified';
      return pending.edits.get(r - nIns)?.has(c) ? 'cell-modified' : undefined;
    },
    [nIns, pending],
  );
  const rowLabel = useCallback((r: number) => (r < nIns ? '+' : query.offset + r - nIns + 1), [nIns, query.offset]);

  // ------------------------------------------------------------ editing
  const setCell = (r: number, c: number, v: Cell) => {
    setPending((p) => {
      if (r < p.inserts.length) {
        const inserts = p.inserts.slice();
        const values = inserts[r].values.slice();
        values[c] = v;
        inserts[r] = { ...inserts[r], values };
        return { ...p, inserts };
      }
      const o = r - p.inserts.length;
      const orig = origRows[o]?.[c + skip];
      const edits = new Map(p.edits);
      const m = new Map(edits.get(o) || []);
      if (v === orig) m.delete(c);
      else m.set(c, v);
      if (m.size) edits.set(o, m);
      else edits.delete(o);
      return { ...p, edits };
    });
  };

  const startEdit = (row: number, col: number, typed?: string) => {
    if (!editable) return;
    if (row >= nIns && pending.deleted.has(row - nIns)) return;
    grid.current?.selectCell(row, col);
    setEditing({ row, col, typed });
  };

  const commitEdit = (v: Cell, move: Move) => {
    if (!editing) return;
    const { row, col } = editing;
    const before = rows[row]?.[col];
    const isNewDefault = row < nIns && pending.inserts[row].values[col] === undefined;
    // An untouched default cell of a new row stays DEFAULT.
    if (!(isNewDefault && v === '' && before === '')) setCell(row, col, v);
    setEditing(null);
    let r = row;
    let c = col;
    if (move === 'right') c = Math.min(columns.length - 1, col + 1);
    else if (move === 'left') c = Math.max(0, col - 1);
    else if (move === 'down') r = Math.min(rows.length - 1, row + 1);
    requestAnimationFrame(() => {
      grid.current?.selectCell(r, c);
      grid.current?.focus();
      if (move === 'right' || move === 'left') setEditing({ row: r, col: c });
    });
  };

  const cancelEdit = () => {
    setEditing(null);
    requestAnimationFrame(() => grid.current?.focus());
  };

  const addRow = () => {
    if (!editable) return;
    setPending((p) => ({ ...p, inserts: [newRow(columns.map(() => undefined)), ...p.inserts] }));
    requestAnimationFrame(() => {
      grid.current?.selectCell(0, 0);
      setEditing({ row: 0, col: 0 });
    });
  };

  const duplicate = (sel: number[]) => {
    if (!editable || !sel.length) return;
    const keys = new Set(data?.keyColumns || []);
    const copies = sel.map((r) => {
      const src = rows[r];
      return newRow(columns.map((c, i): NewCell => (keys.has(c.name) ? undefined : r < nIns ? pending.inserts[r].values[i] : src[i])));
    });
    setPending((p) => ({ ...p, inserts: [...copies, ...p.inserts] }));
    requestAnimationFrame(() => grid.current?.selectCell(0, 0));
  };

  /** New rows removed from the top: the selection stays on the same rows. */
  const keepSelection = (removed: number[]) => {
    const f = grid.current?.selection().focus;
    if (!removed.length || !f) return;
    const above = removed.filter((r) => r < f.row).length;
    grid.current?.selectCell(Math.max(0, f.row - above), f.col);
  };

  const toggleDelete = (sel: number[]) => {
    if (!editable || !sel.length) return;
    keepSelection(sel.filter((r) => r < nIns));
    setPending((p) => {
      const insIdx = new Set(sel.filter((r) => r < p.inserts.length));
      const orig = sel.filter((r) => r >= p.inserts.length).map((r) => r - p.inserts.length);
      const deleted = new Set(p.deleted);
      const allDeleted = orig.length > 0 && orig.every((o) => deleted.has(o));
      for (const o of orig) allDeleted ? deleted.delete(o) : deleted.add(o);
      return { ...p, deleted, inserts: p.inserts.filter((_, i) => !insIdx.has(i)) };
    });
  };

  const revertRows = (sel: number[]) => {
    keepSelection(sel.filter((r) => r < nIns));
    setPending((p) => {
      const insIdx = new Set(sel.filter((r) => r < p.inserts.length));
      const edits = new Map(p.edits);
      const deleted = new Set(p.deleted);
      for (const r of sel) {
        if (r < p.inserts.length) continue;
        edits.delete(r - p.inserts.length);
        deleted.delete(r - p.inserts.length);
      }
      return { edits, deleted, inserts: p.inserts.filter((_, i) => !insIdx.has(i)) };
    });
  };

  const setNull = (sel: GridSelection) => {
    if (!editable) return;
    for (const rg of sel.ranges) {
      for (let r = Math.min(rg.r1, rg.r2); r <= Math.max(rg.r1, rg.r2); r++) {
        if (r >= nIns && pending.deleted.has(r - nIns)) continue;
        for (let c = Math.min(rg.c1, rg.c2); c <= Math.max(rg.c1, rg.c2); c++) setCell(r, c, null);
      }
    }
  };

  const revertAll = () => {
    setPending(noChanges());
    setEditing(null);
  };

  // ------------------------------------------------------------ submit
  const submit = async () => {
    if (!data || !dirty) return;
    setEditing(null);
    const changes = buildChanges(data, pending);
    setPreview({ sql: '', error: '', loading: true, applying: false });
    try {
      const sql = await dbapi.applyChanges(tabId, db, schema, table, changes, true);
      setPreview({ sql, error: '', loading: false, applying: false });
    } catch (e) {
      setPreview({ sql: '', error: errorMessage(e), loading: false, applying: false });
    }
  };

  const apply = async () => {
    if (!data || !preview) return;
    setPreview({ ...preview, applying: true, error: '' });
    try {
      await dbapi.applyChanges(tabId, db, schema, table, buildChanges(data, pending), false);
      toast('success', t('db.changes_saved'), t('db.changes', { n: changeCount(pending) }));
      setPreview(null);
      setPending(noChanges());
      setReload((n) => n + 1);
    } catch (e) {
      setPreview((p) => p && { ...p, applying: false, error: errorMessage(e) });
    }
  };

  // ------------------------------------------------------------ grid integration
  const onKey = (e: ReactKeyboardEvent, sel: GridSelection) => {
    const mod = e.metaKey || e.ctrlKey;
    const f = sel.focus;
    if (e.key === 'F5' || (mod && e.key.toLowerCase() === 'r')) {
      refresh();
      return true;
    }
    if (!editable) return false;
    if (mod && e.key === 'Enter') {
      submit();
      return true;
    }
    if (e.key === 'Delete' || (mod && e.key === 'Backspace')) {
      toggleDelete(selectedRows(sel));
      return true;
    }
    if (mod && e.key.toLowerCase() === 'd') {
      duplicate(selectedRows(sel));
      return true;
    }
    if (e.altKey && e.key === 'Insert') {
      addRow();
      return true;
    }
    if (f && e.key.length === 1 && !mod && !e.altKey) {
      startEdit(f.row, f.col, e.key);
      return true;
    }
    return false;
  };

  const menuItems = (sel: GridSelection): MenuItem[] => {
    if (!editable) return [];
    const rs = selectedRows(sel);
    const f = sel.focus;
    return [
      { label: t('common.edit'), icon: <Pencil size={14} />, shortcut: shortcutLabel('F2'), disabled: !f, onClick: () => f && startEdit(f.row, f.col) },
      { label: t('db.set_null'), icon: <Eraser size={14} />, disabled: !rs.length, onClick: () => setNull(sel) },
      { label: t('db.add_row'), icon: <Plus size={14} />, onClick: addRow },
      { label: t('db.duplicate_row'), icon: <CopyPlus size={14} />, disabled: !rs.length, onClick: () => duplicate(rs) },
      { label: t('db.delete_rows'), icon: <Trash2 size={14} />, danger: true, disabled: !rs.length, onClick: () => toggleDelete(rs) },
      { label: t('db.revert_rows'), icon: <RotateCcw size={14} />, disabled: !rs.length, onClick: () => revertRows(rs) },
    ];
  };

  // ------------------------------------------------------------ paging
  const total = data ? data.total : -1;
  const count = origRows.length;
  const nf = (n: number) => n.toLocaleString(locale());
  const hasNext = total >= 0 ? query.offset + query.limit < total : count >= query.limit;
  const lastOffset = total > 0 ? Math.floor((total - 1) / query.limit) * query.limit : 0;
  const rangeLabel = !data
    ? ''
    : count === 0
      ? t('db.no_rows')
      : total >= 0
        ? t('db.of', { from: nf(query.offset + 1), to: nf(query.offset + count), total: nf(total) })
        : t('db.range', { from: nf(query.offset + 1), to: nf(query.offset + count) });

  const filterKey = (e: ReactKeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') applyFilter();
    else if (e.key === 'Escape') {
      setWhereInput(query.where);
      setOrderInput(query.orderBy);
    }
  };

  const nChanges = changeCount(pending);

  return (
    <div className="dbe" onKeyDown={isolateKeys}>
      <div className="dbc-toolbar">
        <div className="dbe-paging">
          <button className="icon-btn small" title={t('db.first_page')} aria-label={t('db.first_page')} disabled={loading || query.offset === 0} onClick={() => go({ offset: 0 })}>
            <ChevronFirst size={14} />
          </button>
          <button className="icon-btn small" title={t('db.previous_page')} aria-label={t('db.previous_page')} disabled={loading || query.offset === 0} onClick={() => go({ offset: Math.max(0, query.offset - query.limit) })}>
            <ChevronLeft size={14} />
          </button>
          <span className="dbe-range">{rangeLabel}</span>
          <button className="icon-btn small" title={t('db.next_page')} aria-label={t('db.next_page')} disabled={loading || !hasNext} onClick={() => go({ offset: query.offset + query.limit })}>
            <ChevronRight size={14} />
          </button>
          <button className="icon-btn small" title={t('db.last_page')} aria-label={t('db.last_page')} disabled={loading || total < 0 || query.offset >= lastOffset} onClick={() => go({ offset: lastOffset })}>
            <ChevronLast size={14} />
          </button>
          <select className="dbe-select" value={query.limit} title={t('db.rows_per_page')} onChange={(e) => go({ limit: Number(e.target.value), offset: 0 })}>
            {PAGE_SIZES.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </select>
        </div>
        <button className="icon-btn small" title={t('common.refresh_key', { key: shortcutLabel('F5') })} aria-label={t('common.refresh_key', { key: shortcutLabel('F5') })} disabled={loading} onClick={refresh}>
          <RefreshCw size={14} className={loading ? 'spin' : ''} />
        </button>
        <span className="dbc-sep" />
        {editable ? (
          <>
            <button className="icon-btn small" title={t('db.add_row')} aria-label={t('db.add_row')} onClick={addRow} disabled={loading}>
              <Plus size={14} />
            </button>
            <button className="icon-btn small" title={t('db.duplicate_row')} aria-label={t('db.duplicate_row')} onClick={() => duplicate(selRows)} disabled={loading || !selRows.length}>
              <CopyPlus size={14} />
            </button>
            <button className="icon-btn small" title={t('db.delete_rows')} aria-label={t('db.delete_rows')} onClick={() => toggleDelete(selRows)} disabled={loading || !selRows.length}>
              <Trash2 size={14} />
            </button>
            <span className="dbc-sep" />
            <button className="btn small primary" onClick={submit} disabled={!dirty || loading} title={t('db.submit_changes')}>
              <Upload size={14} />
              {t('common.submit')}
              {nChanges > 0 && <span className="dbe-count">{nChanges}</span>}
            </button>
            <button className="btn small" onClick={revertAll} disabled={!dirty}>
              <RotateCcw size={14} />
              {t('db.revert_changes')}
            </button>
          </>
        ) : (
          data && (
            <span className="dbc-badge" title={t('db.views_and_objects_without')}>
              <Lock size={11} />
              {t('db.read_only')}
            </span>
          )
        )}
        <span className="spacer" />
        <button className="btn small ghost" onClick={() => data && onOpenConsole(data.sql)} disabled={!data}>
          <SquareTerminal size={14} />
          {t('db.open_in_console')}
        </button>
      </div>
      <div className="dbe-filter">
        <label>
          <span>WHERE</span>
          <input className="mono" value={whereInput} placeholder={t('db.condition_e_g_id')} spellCheck={false} onChange={(e) => setWhereInput(e.target.value)} onKeyDown={filterKey} />
        </label>
        <label>
          <span>ORDER BY</span>
          <input className="mono" value={orderInput} placeholder={t('db.columns_e_g_name')} spellCheck={false} onChange={(e) => setOrderInput(e.target.value)} onKeyDown={filterKey} />
        </label>
      </div>
      <div className="dbe-grid">
        {error ? (
          <div className="dbe-error">
            <XCircle size={16} />
            <div>
              <div className="dbe-error-title">{t('db.unable_to_read_data')}</div>
              <div className="dbe-error-msg">{error}</div>
              <button className="btn small" onClick={() => setReload((n) => n + 1)}>
                <RefreshCw size={13} />
                {t('common.retry')}
              </button>
            </div>
          </div>
        ) : !data ? (
          <div className="dbc-empty">
            <Loader2 size={18} className="spin" />
            <span>{t('db.loading')}</span>
          </div>
        ) : (
          <ResultGrid
            handle={grid}
            columns={columns}
            rows={rows}
            tableName={name}
            exportName={`${schema}.${table}`}
            rowClass={rowClass}
            cellClass={cellClass}
            rowLabel={rowLabel}
            rowOffset={query.offset}
            onActivate={editable ? (r, c) => startEdit(r, c) : undefined}
            editing={editing}
            renderEditor={(r, c) => (
              <CellEditor
                key={`${r}:${c}`}
                initial={r < nIns && pending.inserts[r].values[c] === undefined ? '' : rows[r][c]}
                typed={editing?.typed}
                onCommit={commitEdit}
                onCancel={cancelEdit}
              />
            )}
            menuItems={menuItems}
            onKey={onKey}
            onSelectionChange={(s) => setSelRows(selectedRows(s))}
            emptyText={query.where ? t('db.no_rows_match_filter') : t('db.empty_table')}
            footer={
              <>
                {loading && <Loader2 size={12} className="spin" />}
                {data.keyColumns?.length ? <span className="muted">{t('db.key', { k: data.hiddenCtid ? rowIdName(dialect) : data.keyColumns.join(', ') })}</span> : null}
              </>
            }
          />
        )}
        {loading && data && <div className="dbe-loading" />}
      </div>
      {preview && (
        <ChangesPreview
          count={nChanges}
          sql={preview.sql}
          error={preview.error}
          loading={preview.loading}
          applying={preview.applying}
          onApply={apply}
          onClose={() => setPreview(null)}
        />
      )}
    </div>
  );
}
