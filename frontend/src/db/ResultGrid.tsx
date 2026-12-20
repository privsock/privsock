import {
  KeyboardEvent as ReactKeyboardEvent,
  MouseEvent as ReactMouseEvent,
  ReactNode,
  Ref,
  useCallback,
  useEffect,
  useId,
  useImperativeHandle,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { FileJson, FileSpreadsheet } from 'lucide-react';
import { api, errorMessage } from '../api';
import ContextMenu, { MenuItem } from '../components/ContextMenu';
import { useToast } from '../components/Toasts';
import { locale, t } from '../i18n';
import type { Cell, ResultColumn } from './dbapi';
import { download, toCSV, toInsert, toJSON, toTSV } from './grid-format';
import { isolateKeys } from './grid-keys';
import { CopyFormat, gridMenuItems } from './grid-menu';
import { CellPos, emptySel, GridSelection, inRange, moveSelection, SelectionAction, selectedCols, selectedRows, selectionReducer } from './grid-selection';
import ValueViewer from './grid-viewer';
import { quoteIdentFor, useDialect } from './dialect';
import { useColumnWidths } from './useColumnWidths';
import './console.css';

export const ROW_H = 22;
const HEAD_H = 34;
const OVERSCAN = 8;

export type { CellPos, CellRange, GridSelection } from './grid-selection';
export { selectedCols, selectedRows } from './grid-selection';

export interface GridHandle {
  focus: () => void;
  selection: () => GridSelection;
  selectCell: (row: number, col: number) => void;
}

export interface ResultGridProps {
  columns: ResultColumn[];
  rows: Cell[][];
  /** Qualified table name used by "Copy as INSERT". */
  tableName?: string;
  /** Base name of exported files. */
  exportName?: string;
  truncated?: boolean;
  rowClass?: (row: number) => string | undefined;
  cellClass?: (row: number, col: number) => string | undefined;
  /** Gutter content (row number by default). */
  rowLabel?: (row: number) => ReactNode;
  /** Number of the first row minus one (gutter width when labels are paged). */
  rowOffset?: number;
  /** Double-click / Enter / F2 on a cell; the value viewer opens when unset. */
  onActivate?: (row: number, col: number) => void;
  /** Cell edited inline, rendered by renderEditor. */
  editing?: CellPos | null;
  renderEditor?: (row: number, col: number) => ReactNode;
  /** Extra context menu items, shown first. */
  menuItems?: (sel: GridSelection) => MenuItem[];
  /** Key handler run before the grid's own; returns true when handled. */
  onKey?: (e: ReactKeyboardEvent, sel: GridSelection) => boolean;
  onSelectionChange?: (sel: GridSelection) => void;
  /** Extra content of the status bar. */
  footer?: ReactNode;
  emptyText?: string;
  handle?: Ref<GridHandle>;
}

export default function ResultGrid(p: ResultGridProps) {
  const dialect = useDialect();
  const { columns, rows } = p;
  const toast = useToast();
  const scroll = useRef<HTMLDivElement>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const [height, setHeight] = useState(400);
  const [sel, setSelState] = useState<GridSelection>(emptySel);
  const selRef = useRef(sel);
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null);
  const [viewer, setViewer] = useState<CellPos | null>(null);
  const dragging = useRef<null | 'cells' | 'rows'>(null);

  const { colW, offsets, startResize } = useColumnWidths(columns, rows);
  const gutter = Math.max(38, String(rows.length + (p.rowOffset || 0)).length * 7 + 18);
  const totalW = gutter + offsets[offsets.length - 1];

  const onSelChange = useRef(p.onSelectionChange);
  onSelChange.current = p.onSelectionChange;
  const setSel = useCallback((s: GridSelection) => {
    selRef.current = s;
    setSelState(s);
    onSelChange.current?.(s);
  }, []);
  const size = { rows: rows.length, cols: columns.length };
  /** Applies a selection action; nothing when it changes nothing. */
  const dispatch = (a: SelectionAction) => {
    const s = selRef.current;
    const next = selectionReducer(s, a, size);
    if (next !== s) setSel(next);
  };

  // Keep the selection inside the data when rows or columns go away.
  useEffect(() => {
    const s = selRef.current;
    const next = selectionReducer(s, { type: 'clamp' }, { rows: rows.length, cols: columns.length });
    if (next !== s) setSel(next);
  }, [rows.length, columns.length, setSel]);

  useLayoutEffect(() => {
    const el = scroll.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setHeight(el.clientHeight));
    ro.observe(el);
    setHeight(el.clientHeight);
    return () => ro.disconnect();
  }, []);

  useEffect(() => {
    const up = () => (dragging.current = null);
    window.addEventListener('mouseup', up);
    return () => window.removeEventListener('mouseup', up);
  }, []);

  const ensureVisible = (row: number, col: number) => {
    const el = scroll.current;
    if (!el) return;
    const top = row * ROW_H;
    const bodyH = el.clientHeight - HEAD_H;
    if (top < el.scrollTop) el.scrollTop = top;
    else if (top + ROW_H > el.scrollTop + bodyH) el.scrollTop = top + ROW_H - bodyH;
    if (col >= 0 && col < columns.length) {
      const x = offsets[col];
      const cw = colW[col];
      if (x < el.scrollLeft) el.scrollLeft = x;
      else if (gutter + x + cw > el.scrollLeft + el.clientWidth) el.scrollLeft = gutter + x + cw - el.clientWidth;
    }
  };

  const selectCell = (row: number, col: number) => {
    setSel(selectionReducer(selRef.current, { type: 'select', row, col }, size));
    ensureVisible(row, col);
  };

  useImperativeHandle(p.handle, () => ({
    focus: () => scroll.current?.focus({ preventScroll: true }),
    selection: () => selRef.current,
    selectCell,
  }));

  // ------------------------------------------------------------ data of the selection
  const selectionData = (s: GridSelection) => {
    const rs = selectedRows(s);
    const cs = selectedCols(s);
    return { cols: cs.map((c) => columns[c]), rows: rs.map((r) => cs.map((c) => rows[r]?.[c] ?? null)) };
  };

  const copyText = async (text: string) => {
    try {
      await api.copy(text);
    } catch (e) {
      toast('error', t('db.copy_failed'), errorMessage(e));
    }
  };

  const exportAs = (fmt: 'csv' | 'json') => {
    const base = (p.exportName || 'result').replace(/[^\w.-]+/g, '_');
    if (fmt === 'csv') download(`${base}.csv`, toCSV(columns, rows), 'text/csv');
    else download(`${base}.json`, toJSON(columns, rows), 'application/json');
  };

  const copyAs = (format: CopyFormat, d: ReturnType<typeof selectionData>) => {
    switch (format) {
      case 'tsv':
        return copyText(toTSV(d.cols, d.rows));
      case 'tsv-headers':
        return copyText(toTSV(d.cols, d.rows, true));
      case 'insert':
        return copyText(toInsert(p.tableName || 'my_table', d.cols, d.rows, (n) => quoteIdentFor(dialect, n)));
      case 'csv':
        return copyText(toCSV(d.cols, d.rows));
      case 'json':
        return copyText(toJSON(d.cols, d.rows));
    }
  };

  // ------------------------------------------------------------ mouse
  const cellDown = (e: ReactMouseEvent, row: number, col: number) => {
    if ((e.target as HTMLElement).closest('input, textarea, select, button')) return;
    dispatch({ type: 'cell', row, col, button: e.button, shift: e.shiftKey, mod: e.metaKey || e.ctrlKey });
    if (e.button !== 2) dragging.current = 'cells';
  };

  const cellEnter = (row: number, col: number) => {
    if (!dragging.current) return;
    dispatch({ type: 'drag', row, col, rows: dragging.current === 'rows' });
  };

  const rowDown = (e: ReactMouseEvent, row: number) => {
    if (!columns.length) return;
    dispatch({ type: 'row', row, button: e.button, shift: e.shiftKey, mod: e.metaKey || e.ctrlKey });
    if (e.button !== 2) dragging.current = 'rows';
  };

  const headDown = (e: ReactMouseEvent, col: number) => {
    if (e.button !== 0) return;
    dispatch({ type: 'column', col, shift: e.shiftKey, mod: e.metaKey || e.ctrlKey });
  };

  const selectAll = () => dispatch({ type: 'all', resetFocus: true });

  const activate = (row: number, col: number) => {
    if (p.onActivate) p.onActivate(row, col);
    else setViewer({ row, col });
  };

  const openMenu = (e: ReactMouseEvent, headerCol?: number) => {
    e.preventDefault();
    const s = selRef.current;
    const data = selectionData(s);
    const col = headerCol ?? s.focus?.col;
    const items = gridMenuItems({
      extra: p.menuItems?.(s) || [],
      canCopy: data.rows.length > 0 && data.cols.length > 0,
      column: col === undefined ? undefined : columns[col]?.name,
      canView: !!s.focus && rows.length > 0,
      canExport: rows.length > 0,
      copy: (format) => copyAs(format, data),
      copyText,
      view: () => s.focus && setViewer(s.focus),
      exportAs,
    });
    setMenu({ x: e.clientX, y: e.clientY, items });
  };

  // ------------------------------------------------------------ keyboard
  const onKeyDown = (e: ReactKeyboardEvent) => {
    isolateKeys(e);
    if (e.target !== scroll.current) return; // inline editor
    const s = selRef.current;
    if (p.onKey?.(e, s)) {
      e.preventDefault();
      return;
    }
    const mod = e.metaKey || e.ctrlKey;
    const k = e.key;
    if (mod && k.toLowerCase() === 'c') {
      e.preventDefault();
      const d = selectionData(s);
      if (d.rows.length && d.cols.length) copyText(toTSV(d.cols, d.rows));
      return;
    }
    if (mod && k.toLowerCase() === 'a') {
      e.preventDefault();
      dispatch({ type: 'all' });
      return;
    }
    if (!rows.length || !columns.length) return;
    const f = s.focus || { row: 0, col: 0 };
    if ((k === 'Enter' || k === 'F2') && s.focus) {
      e.preventDefault();
      activate(f.row, f.col);
      return;
    }
    const page = Math.max(1, Math.floor((height - HEAD_H) / ROW_H) - 1);
    const move = moveSelection(s, { key: k, shift: e.shiftKey, mod }, size, page);
    if (!move) return; // Tab included: the focus leaves the grid (arrows move inside it)
    e.preventDefault();
    setSel(move.sel);
    ensureVisible(move.to.row, move.to.col);
  };

  // ------------------------------------------------------------ render
  const first = Math.max(0, Math.floor(scrollTop / ROW_H) - OVERSCAN);
  const last = Math.min(rows.length, Math.ceil((scrollTop + height) / ROW_H) + OVERSCAN);
  const selRows = useMemo(() => new Set(selectedRows(sel)), [sel]);
  const focus = sel.focus;
  const nf = (n: number) => n.toLocaleString(locale());
  // The keyboard focus stays on the grid: the focused cell is its active descendant.
  const gridId = useId();
  const cellId = (r: number, c: number) => `${gridId}-${r}-${c}`;
  const focusShown = !!focus && focus.row >= first && focus.row < last && focus.col < columns.length;

  const body: ReactNode[] = [];
  for (let r = first; r < last; r++) {
    const row = rows[r];
    const rc = p.rowClass?.(r);
    body.push(
      <div key={r} role="row" aria-rowindex={r + 2} className={`rg-row ${r % 2 ? 'odd' : ''} ${rc || ''} ${selRows.has(r) ? 'has-sel' : ''}`} style={{ top: r * ROW_H, width: totalW }}>
        <div role="rowheader" aria-colindex={1} className="rg-gutter" style={{ width: gutter }} onMouseDown={(e) => rowDown(e, r)} onMouseEnter={() => cellEnter(r, 0)}>
          {p.rowLabel ? p.rowLabel(r) : r + 1}
        </div>
        {columns.map((c, ci) => {
          const v = row[ci];
          const selected = selRows.has(r) && sel.ranges.some((x) => inRange(x, r, ci));
          const isFocus = focus?.row === r && focus.col === ci;
          const editing = p.editing?.row === r && p.editing.col === ci;
          const cls = `rg-cell ${c.numeric ? 'num' : ''} ${selected ? 'sel' : ''} ${isFocus ? 'focus' : ''} ${editing ? 'editing' : ''} ${p.cellClass?.(r, ci) || ''}`;
          return (
            <div
              key={ci}
              id={isFocus ? cellId(r, ci) : undefined}
              role="gridcell"
              aria-colindex={ci + 2}
              aria-selected={selected}
              className={cls}
              style={{ width: colW[ci] }}
              onMouseDown={(e) => cellDown(e, r, ci)}
              onMouseEnter={() => cellEnter(r, ci)}
              onDoubleClick={() => !editing && activate(r, ci)}
            >
              {editing && p.renderEditor ? p.renderEditor(r, ci) : v === null ? <span className="rg-null">NULL</span> : v.length > 300 ? v.slice(0, 300) + '…' : v}
            </div>
          );
        })}
      </div>,
    );
  }

  const selCount = sel.ranges.length ? selectedRows(sel).length : 0;

  return (
    <div className="rg">
      <div
        className="rg-scroll"
        ref={scroll}
        tabIndex={0}
        role="grid"
        aria-multiselectable
        aria-rowcount={rows.length + 1}
        aria-colcount={columns.length + 1}
        aria-activedescendant={focusShown ? cellId(focus.row, focus.col) : undefined}
        onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)}
        onKeyDown={onKeyDown}
        onContextMenu={(e) => openMenu(e)}
      >
        <div className="rg-head" role="row" aria-rowindex={1} style={{ width: totalW, height: HEAD_H }}>
          <div className="rg-corner" role="columnheader" aria-colindex={1} style={{ width: gutter }}>
            {/* Out of the tab order (Mod+A selects all from the grid); a mouse
                down keeps the keyboard on the grid, like a click on its cells. */}
            <button
              type="button"
              className="rg-corner-btn"
              tabIndex={-1}
              title={t('db.select_all')}
              aria-label={t('db.select_all')}
              onMouseDown={(e) => {
                e.preventDefault();
                scroll.current?.focus({ preventScroll: true });
                selectAll();
              }}
              onClick={(e) => e.detail === 0 && selectAll()}
            />
          </div>
          {columns.map((c, ci) => (
            <div
              key={ci}
              role="columnheader"
              aria-colindex={ci + 2}
              className={`rg-hcell ${c.numeric ? 'num' : ''} ${focus?.col === ci ? 'focus' : ''}`}
              style={{ width: colW[ci] }}
              title={`${c.name} (${c.type})`}
              onMouseDown={(e) => headDown(e, ci)}
              onContextMenu={(e) => {
                e.stopPropagation();
                openMenu(e, ci);
              }}
            >
              <span className="rg-hname">{c.name}</span>
              <span className="rg-htype">{c.type}</span>
              <span className="rg-resize" onMouseDown={(e) => startResize(e, ci)} onDoubleClick={(e) => e.stopPropagation()} />
            </div>
          ))}
        </div>
        <div className="rg-body" role="rowgroup" style={{ width: totalW, height: rows.length * ROW_H }}>
          {body}
        </div>
        {!rows.length && <div className="rg-empty">{p.emptyText || t('db.no_rows')}</div>}
      </div>
      <div className="rg-foot">
        <span>{t('db.rows', { n: nf(rows.length) })}</span>
        {p.truncated && <span className="rg-trunc">{t('db.first_rows', { n: nf(rows.length) })}</span>}
        {selCount > 1 && <span className="muted">{t('db.selected', { n: nf(selCount) })}</span>}
        {p.footer}
        <span className="spacer" />
        <button className="icon-btn small" title={t('db.export_to_csv')} disabled={!rows.length} onClick={() => exportAs('csv')}>
          <FileSpreadsheet size={13} />
        </button>
        <button className="icon-btn small" title={t('db.export_to_json')} disabled={!rows.length} onClick={() => exportAs('json')}>
          <FileJson size={13} />
        </button>
      </div>
      {menu && <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={() => setMenu(null)} />}
      {viewer && columns[viewer.col] && rows[viewer.row] && (
        <ValueViewer
          column={columns[viewer.col].name}
          type={columns[viewer.col].type}
          value={rows[viewer.row][viewer.col]}
          onClose={() => {
            setViewer(null);
            scroll.current?.focus({ preventScroll: true });
          }}
        />
      )}
    </div>
  );
}
