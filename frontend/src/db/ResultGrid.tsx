import {
  KeyboardEvent as ReactKeyboardEvent,
  MouseEvent as ReactMouseEvent,
  ReactNode,
  Ref,
  useCallback,
  useEffect,
  useImperativeHandle,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { Braces, Copy, Download, Eye, FileJson, FileSpreadsheet, Tag } from 'lucide-react';
import { api, errorMessage } from '../api';
import ContextMenu, { MenuItem } from '../components/ContextMenu';
import { useToast } from '../components/Toasts';
import { locale, t } from '../i18n';
import type { Cell, ResultColumn } from './dbapi';
import { columnWidth, download, toCSV, toInsert, toJSON, toTSV } from './grid-format';
import { isolateKeys } from './grid-keys';
import ValueViewer from './grid-viewer';
import { quoteIdentFor, useDialect } from './dialect';
import './console.css';

export const ROW_H = 22;
const HEAD_H = 34;
const OVERSCAN = 8;

export interface CellPos {
  row: number;
  col: number;
}
/** Rectangle of cells; r1/c1 is the anchor, r2/c2 the moving end. */
export interface CellRange {
  r1: number;
  c1: number;
  r2: number;
  c2: number;
}
export interface GridSelection {
  ranges: CellRange[];
  focus: CellPos | null;
}

export interface GridHandle {
  focus: () => void;
  selection: () => GridSelection;
  selectCell: (row: number, col: number) => void;
}

const emptySel: GridSelection = { ranges: [], focus: null };

const lo = (a: number, b: number) => Math.min(a, b);
const hi = (a: number, b: number) => Math.max(a, b);
const inRange = (r: CellRange, row: number, col: number) => row >= lo(r.r1, r.r2) && row <= hi(r.r1, r.r2) && col >= lo(r.c1, r.c2) && col <= hi(r.c1, r.c2);

/** Rows touched by the selection, sorted. */
export function selectedRows(sel: GridSelection): number[] {
  const s = new Set<number>();
  for (const r of sel.ranges) for (let i = lo(r.r1, r.r2); i <= hi(r.r1, r.r2); i++) s.add(i);
  return [...s].sort((a, b) => a - b);
}

/** Columns touched by the selection, sorted. */
export function selectedCols(sel: GridSelection): number[] {
  const s = new Set<number>();
  for (const r of sel.ranges) for (let i = lo(r.c1, r.c2); i <= hi(r.c1, r.c2); i++) s.add(i);
  return [...s].sort((a, b) => a - b);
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

  // Column widths, kept while the column list stays the same.
  const signature = columns.map((c) => `${c.name}:${c.type}`).join('|');
  const [widths, setWidths] = useState<{ sig: string; w: number[] }>({ sig: '', w: [] });
  const w = widths.sig === signature ? widths.w : null;
  useLayoutEffect(() => {
    if (widths.sig !== signature) setWidths({ sig: signature, w: columns.map((c, i) => columnWidth(c, rows, i)) });
  }, [signature]); // eslint-disable-line react-hooks/exhaustive-deps
  const colW = w || columns.map((c, i) => columnWidth(c, rows, i));
  const offsets = useMemo(() => {
    const o: number[] = [];
    let x = 0;
    for (const cw of colW) {
      o.push(x);
      x += cw;
    }
    o.push(x);
    return o;
  }, [colW]);
  const gutter = Math.max(38, String(rows.length + (p.rowOffset || 0)).length * 7 + 18);
  const totalW = gutter + offsets[offsets.length - 1];

  const onSelChange = useRef(p.onSelectionChange);
  onSelChange.current = p.onSelectionChange;
  const setSel = useCallback((s: GridSelection) => {
    selRef.current = s;
    setSelState(s);
    onSelChange.current?.(s);
  }, []);

  // Keep the selection inside the data when rows or columns go away.
  useEffect(() => {
    const s = selRef.current;
    if (!s.focus) return;
    const maxR = rows.length - 1;
    const maxC = columns.length - 1;
    if (maxR < 0 || maxC < 0) return setSel(emptySel);
    if (s.focus.row <= maxR && s.focus.col <= maxC && s.ranges.every((r) => hi(r.r1, r.r2) <= maxR && hi(r.c1, r.c2) <= maxC)) return;
    const clamp = (v: number, m: number) => Math.min(v, m);
    setSel({
      focus: { row: clamp(s.focus.row, maxR), col: clamp(s.focus.col, maxC) },
      ranges: s.ranges.map((r) => ({ r1: clamp(r.r1, maxR), r2: clamp(r.r2, maxR), c1: clamp(r.c1, maxC), c2: clamp(r.c2, maxC) })),
    });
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
    setSel({ ranges: [{ r1: row, c1: col, r2: row, c2: col }], focus: { row, col } });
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

  // ------------------------------------------------------------ mouse
  const cellDown = (e: ReactMouseEvent, row: number, col: number) => {
    if ((e.target as HTMLElement).closest('input, textarea, select, button')) return;
    const s = selRef.current;
    if (e.button === 2) {
      if (!s.ranges.some((r) => inRange(r, row, col))) setSel({ ranges: [{ r1: row, c1: col, r2: row, c2: col }], focus: { row, col } });
      return;
    }
    if (e.shiftKey && s.focus) {
      const ranges = s.ranges.length ? s.ranges.slice() : [{ r1: s.focus.row, c1: s.focus.col, r2: row, c2: col }];
      const last = ranges[ranges.length - 1];
      ranges[ranges.length - 1] = { ...last, r2: row, c2: col };
      setSel({ ranges, focus: s.focus });
    } else if (e.metaKey || e.ctrlKey) {
      setSel({ ranges: [...s.ranges, { r1: row, c1: col, r2: row, c2: col }], focus: { row, col } });
    } else {
      setSel({ ranges: [{ r1: row, c1: col, r2: row, c2: col }], focus: { row, col } });
    }
    dragging.current = 'cells';
  };

  const cellEnter = (row: number, col: number) => {
    if (!dragging.current) return;
    const s = selRef.current;
    if (!s.ranges.length) return;
    const ranges = s.ranges.slice();
    const last = ranges[ranges.length - 1];
    ranges[ranges.length - 1] = dragging.current === 'rows' ? { ...last, r2: row } : { ...last, r2: row, c2: col };
    setSel({ ranges, focus: s.focus });
  };

  const rowDown = (e: ReactMouseEvent, row: number) => {
    const s = selRef.current;
    const lastCol = columns.length - 1;
    if (lastCol < 0) return;
    if (e.button === 2) {
      if (!s.ranges.some((r) => inRange(r, row, 0))) setSel({ ranges: [{ r1: row, c1: 0, r2: row, c2: lastCol }], focus: { row, col: 0 } });
      return;
    }
    const range = { r1: row, c1: 0, r2: row, c2: lastCol };
    if (e.shiftKey && s.focus) setSel({ ranges: [{ ...range, r1: s.focus.row }], focus: s.focus });
    else if (e.metaKey || e.ctrlKey) setSel({ ranges: [...s.ranges, range], focus: { row, col: 0 } });
    else setSel({ ranges: [range], focus: { row, col: 0 } });
    dragging.current = 'rows';
  };

  const headDown = (e: ReactMouseEvent, col: number) => {
    if (e.button !== 0 || !rows.length) return;
    const s = selRef.current;
    const range = { r1: 0, c1: col, r2: rows.length - 1, c2: col };
    if (e.shiftKey && s.focus) setSel({ ranges: [{ ...range, c1: s.focus.col }], focus: s.focus });
    else if (e.metaKey || e.ctrlKey) setSel({ ranges: [...s.ranges, range], focus: { row: 0, col } });
    else setSel({ ranges: [range], focus: { row: 0, col } });
  };

  const startResize = (e: ReactMouseEvent, col: number) => {
    e.preventDefault();
    e.stopPropagation();
    const x0 = e.clientX;
    const w0 = colW[col];
    const base = colW.slice();
    document.body.classList.add('resizing');
    const move = (ev: MouseEvent) => {
      const nw = base.slice();
      nw[col] = Math.max(40, w0 + ev.clientX - x0);
      setWidths({ sig: signature, w: nw });
    };
    const up = () => {
      document.body.classList.remove('resizing');
      window.removeEventListener('mousemove', move);
      window.removeEventListener('mouseup', up);
    };
    window.addEventListener('mousemove', move);
    window.addEventListener('mouseup', up);
  };

  const activate = (row: number, col: number) => {
    if (p.onActivate) p.onActivate(row, col);
    else setViewer({ row, col });
  };

  const openMenu = (e: ReactMouseEvent, headerCol?: number) => {
    e.preventDefault();
    const s = selRef.current;
    const data = selectionData(s);
    const has = data.rows.length > 0 && data.cols.length > 0;
    const col = headerCol ?? s.focus?.col;
    const items: MenuItem[] = [];
    const extra = p.menuItems?.(s) || [];
    if (extra.length) items.push(...extra, { label: '', separator: true });
    items.push(
      { label: t('common.copy'), icon: <Copy size={14} />, shortcut: '⌘C', disabled: !has, onClick: () => copyText(toTSV(data.cols, data.rows)) },
      { label: t('db.copy_with_headers'), disabled: !has, onClick: () => copyText(toTSV(data.cols, data.rows, true)) },
      { label: t('db.copy_as_insert'), icon: <Braces size={14} />, disabled: !has, onClick: () => copyText(toInsert(p.tableName || 'my_table', data.cols, data.rows, (n) => quoteIdentFor(dialect, n))) },
      { label: t('db.copy_as_csv'), icon: <FileSpreadsheet size={14} />, disabled: !has, onClick: () => copyText(toCSV(data.cols, data.rows)) },
      { label: t('db.copy_as_json'), icon: <FileJson size={14} />, disabled: !has, onClick: () => copyText(toJSON(data.cols, data.rows)) },
      { label: t('db.copy_column_name'), icon: <Tag size={14} />, disabled: col === undefined, onClick: () => col !== undefined && copyText(columns[col].name) },
      { label: '', separator: true },
      { label: t('db.view_value'), icon: <Eye size={14} />, disabled: !s.focus || !rows.length, onClick: () => s.focus && setViewer(s.focus) },
      { label: '', separator: true },
      { label: t('db.export_to_csv'), icon: <Download size={14} />, disabled: !rows.length, onClick: () => exportAs('csv') },
      { label: t('db.export_to_json'), icon: <Download size={14} />, disabled: !rows.length, onClick: () => exportAs('json') },
    );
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
      if (rows.length && columns.length) setSel({ ranges: [{ r1: 0, c1: 0, r2: rows.length - 1, c2: columns.length - 1 }], focus: s.focus || { row: 0, col: 0 } });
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
    const extend = e.shiftKey && k !== 'Tab' && s.ranges.length > 0;
    const end = s.ranges[s.ranges.length - 1];
    let row = extend ? end.r2 : f.row;
    let col = extend ? end.c2 : f.col;
    if (k === 'ArrowDown') row = mod ? rows.length - 1 : row + 1;
    else if (k === 'ArrowUp') row = mod ? 0 : row - 1;
    else if (k === 'ArrowRight') col = mod ? columns.length - 1 : col + 1;
    else if (k === 'ArrowLeft') col = mod ? 0 : col - 1;
    else if (k === 'PageDown') row += page;
    else if (k === 'PageUp') row -= page;
    else if (k === 'Home') {
      col = 0;
      if (mod) row = 0;
    } else if (k === 'End') {
      col = columns.length - 1;
      if (mod) row = rows.length - 1;
    } else if (k === 'Tab') col = e.shiftKey ? col - 1 : col + 1;
    else return;
    e.preventDefault();
    row = Math.max(0, Math.min(rows.length - 1, row));
    col = Math.max(0, Math.min(columns.length - 1, col));
    if (extend) {
      const ranges = s.ranges.slice();
      ranges[ranges.length - 1] = { ...end, r2: row, c2: col };
      setSel({ ranges, focus: s.focus || f });
      ensureVisible(row, col);
      return;
    }
    selectCell(row, col);
  };

  // ------------------------------------------------------------ render
  const first = Math.max(0, Math.floor(scrollTop / ROW_H) - OVERSCAN);
  const last = Math.min(rows.length, Math.ceil((scrollTop + height) / ROW_H) + OVERSCAN);
  const selRows = useMemo(() => new Set(selectedRows(sel)), [sel]);
  const focus = sel.focus;
  const nf = (n: number) => n.toLocaleString(locale());

  const body: ReactNode[] = [];
  for (let r = first; r < last; r++) {
    const row = rows[r];
    const rc = p.rowClass?.(r);
    body.push(
      <div key={r} className={`rg-row ${r % 2 ? 'odd' : ''} ${rc || ''} ${selRows.has(r) ? 'has-sel' : ''}`} style={{ top: r * ROW_H, width: totalW }}>
        <div className="rg-gutter" style={{ width: gutter }} onMouseDown={(e) => rowDown(e, r)} onMouseEnter={() => cellEnter(r, 0)}>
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
        onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)}
        onKeyDown={onKeyDown}
        onContextMenu={(e) => openMenu(e)}
      >
        <div className="rg-head" style={{ width: totalW, height: HEAD_H }}>
          <div
            className="rg-corner"
            style={{ width: gutter }}
            title={t('db.select_all')}
            onMouseDown={() => rows.length && columns.length && setSel({ ranges: [{ r1: 0, c1: 0, r2: rows.length - 1, c2: columns.length - 1 }], focus: { row: 0, col: 0 } })}
          />
          {columns.map((c, ci) => (
            <div
              key={ci}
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
        <div className="rg-body" style={{ width: totalW, height: rows.length * ROW_H }}>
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
