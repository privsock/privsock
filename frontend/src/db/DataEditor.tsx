import { KeyboardEvent as ReactKeyboardEvent, useCallback, useEffect, useRef, useState } from 'react';
import { CopyPlus, Eraser, Loader2, Pencil, Plus, RefreshCw, RotateCcw, Trash2, XCircle } from 'lucide-react';
import { errorMessage } from '../api';
import { useAsk } from '../components/Ask';
import { MenuItem } from '../components/ContextMenu';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import { shortcutLabel } from '../shortcuts';
import { Cell, dbapi, TableData } from './dbapi';
import { capsOf, qualifiedFor, useDialect } from './dialect';
import DataEditorToolbar, { Query } from './DataEditorToolbar';
import { buildChanges, duplicates, isDeleted, newRow, rowAfterRemoval } from './grid-changes';
import { CellEditor, ChangesPreview, Move } from './grid-editor';
import { isolateKeys } from './grid-keys';
import ResultGrid, { CellPos, GridHandle, GridSelection, selectedRows } from './ResultGrid';
import { useDataEditorPending } from './useDataEditorPending';
import { useLoad } from './useLoad';
import './console.css';

export interface DataEditorProps {
  tabId: string;
  db: string;
  schema: string;
  table: string;
  active: boolean;
  /** Opens a console with this SQL (e.g. the current SELECT). */
  onOpenConsole: (sql: string) => void;
  /** Reports whether changes are pending (closing the tab asks first). */
  onDirty?: (dirty: boolean) => void;
}

export default function DataEditor({ tabId, db, schema, table, active, onOpenConsole, onDirty }: DataEditorProps) {
  const toast = useToast();
  const ask = useAsk();
  const grid = useRef<GridHandle>(null);
  const [query, setQuery] = useState<Query>({ where: '', orderBy: '', limit: 100, offset: 0 });
  const [whereInput, setWhereInput] = useState('');
  const [orderInput, setOrderInput] = useState('');
  const [data, setData] = useState<TableData | null>(null);
  const [editing, setEditing] = useState<(CellPos & { typed?: string }) | null>(null);
  const [preview, setPreview] = useState<{ sql: string; error: string; loading: boolean; applying: boolean } | null>(null);
  const [selRows, setSelRows] = useState<number[]>([]);

  const dialect = useDialect();
  const name = qualifiedFor(dialect, schema, table);
  const editable = !!data?.editable;
  const changes = useDataEditorPending(data);
  const { pending, rows, columns, nIns, nChanges, dirty } = changes;
  const onDirtyRef = useRef(onDirty);
  onDirtyRef.current = onDirty;
  // Block body: the callback's result must not become the effect's cleanup.
  useEffect(() => {
    onDirtyRef.current?.(dirty);
  }, [dirty]);

  // ------------------------------------------------------------ loading
  const { loading, error, reload } = useLoad(
    () => dbapi.tableData(tabId, db, schema, table, query),
    [tabId, db, schema, table, query],
    (d) => {
      setData(d);
      changes.reset();
      setEditing(null);
    },
  );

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
  const refresh = () => guard(reload);
  const applyFilter = () => go({ where: whereInput.trim(), orderBy: orderInput.trim(), offset: 0 });

  const rowLabel = useCallback((r: number) => (r < nIns ? '+' : query.offset + r - nIns + 1), [nIns, query.offset]);

  // ------------------------------------------------------------ editing
  const startEdit = (row: number, col: number, typed?: string) => {
    if (!editable) return;
    if (isDeleted(pending, row)) return;
    grid.current?.selectCell(row, col);
    setEditing({ row, col, typed });
  };

  const commitEdit = (v: Cell, move: Move) => {
    if (!editing) return;
    const { row, col } = editing;
    const before = rows[row]?.[col];
    const isNewDefault = row < nIns && pending.inserts[row].values[col] === undefined;
    // An untouched default cell of a new row stays DEFAULT.
    if (!(isNewDefault && v === '' && before === '')) changes.setCell(row, col, v);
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
    changes.addRows([newRow(columns.map(() => undefined))]);
    requestAnimationFrame(() => {
      grid.current?.selectCell(0, 0);
      setEditing({ row: 0, col: 0 });
    });
  };

  const duplicate = (sel: number[]) => {
    if (!editable || !sel.length) return;
    changes.addRows(duplicates(pending, sel, rows, columns, data?.keyColumns || []));
    requestAnimationFrame(() => grid.current?.selectCell(0, 0));
  };

  /** New rows removed from the top: the selection stays on the same rows. */
  const keepSelection = (removed: number[]) => {
    const f = grid.current?.selection().focus;
    if (!removed.length || !f) return;
    grid.current?.selectCell(rowAfterRemoval(f.row, removed), f.col);
  };

  const toggleDelete = (sel: number[]) => {
    if (!editable || !sel.length) return;
    keepSelection(sel.filter((r) => r < nIns));
    changes.toggleDeleted(sel);
  };

  const revertRows = (sel: number[]) => {
    keepSelection(sel.filter((r) => r < nIns));
    changes.revertRows(sel);
  };

  const setNull = (sel: GridSelection) => {
    if (!editable) return;
    changes.setNulls(sel.ranges);
  };

  const revertAll = () => {
    changes.reset();
    setEditing(null);
  };

  // ------------------------------------------------------------ submit
  const submit = async () => {
    if (!data || !dirty) return;
    setEditing(null);
    const rowChanges = buildChanges(data, pending);
    setPreview({ sql: '', error: '', loading: true, applying: false });
    try {
      const sql = await dbapi.applyChanges(tabId, db, schema, table, rowChanges, true);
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
      toast('success', t('db.changes_saved'), t('db.changes', { n: nChanges }));
      setPreview(null);
      changes.reset();
      reload();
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

  const filterKey = (e: ReactKeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') applyFilter();
    else if (e.key === 'Escape') {
      setWhereInput(query.where);
      setOrderInput(query.orderBy);
    }
  };

  return (
    <div className="dbe" onKeyDown={isolateKeys}>
      <DataEditorToolbar
        query={query}
        page={data && { total: data.total, count: data.result.rows?.length || 0 }}
        loading={loading}
        editable={editable}
        selCount={selRows.length}
        nChanges={nChanges}
        go={go}
        onRefresh={refresh}
        onAddRow={addRow}
        onDuplicate={() => duplicate(selRows)}
        onDelete={() => toggleDelete(selRows)}
        onSubmit={submit}
        onRevert={revertAll}
        onOpenConsole={data ? () => onOpenConsole(data.sql) : undefined}
      />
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
              <button className="btn small" onClick={reload}>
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
            rowClass={changes.rowClass}
            cellClass={changes.cellClass}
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
                {data.keyColumns?.length ? <span className="muted">{t('db.key', { k: data.hiddenCtid ? capsOf(dialect).rowId : data.keyColumns.join(', ') })}</span> : null}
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
