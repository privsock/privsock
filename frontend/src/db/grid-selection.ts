// Selection model of the result grid: rectangles of cells and a focus cell,
// changed by pure functions (mouse on cells, gutter and headers, drag, select
// all, keyboard moves) so the transitions are tested without a DOM.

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

/** Size of the data: row and column counts. */
export interface GridSize {
  rows: number;
  cols: number;
}

export const emptySel: GridSelection = { ranges: [], focus: null };

const lo = (a: number, b: number) => Math.min(a, b);
const hi = (a: number, b: number) => Math.max(a, b);
export const inRange = (r: CellRange, row: number, col: number) => row >= lo(r.r1, r.r2) && row <= hi(r.r1, r.r2) && col >= lo(r.c1, r.c2) && col <= hi(r.c1, r.c2);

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

/** Modifiers of a click: Shift extends the last range, Mod (⌘ / Ctrl) adds one. */
interface Click {
  button: number;
  shift: boolean;
  mod: boolean;
}

export type SelectionAction =
  /** One cell. */
  | { type: 'select'; row: number; col: number }
  /** Mouse down on a cell. */
  | ({ type: 'cell'; row: number; col: number } & Click)
  /** Mouse down on a row's gutter: the whole row. */
  | ({ type: 'row'; row: number } & Click)
  /** Mouse down on a column header (left button): the whole column. */
  | { type: 'column'; col: number; shift: boolean; mod: boolean }
  /** Pointer entering a cell while dragging from cells or from the gutter (whole rows). */
  | { type: 'drag'; row: number; col: number; rows: boolean }
  /** Every cell; the focus stays (or goes to the first cell). */
  | { type: 'all'; resetFocus?: boolean }
  /** Rows or columns went away: the selection is kept inside the data. */
  | { type: 'clamp' };

const cell = (row: number, col: number): GridSelection => ({ ranges: [{ r1: row, c1: col, r2: row, c2: col }], focus: { row, col } });

/** Selection after an action; the same object when nothing changes. */
export function selectionReducer(s: GridSelection, a: SelectionAction, size: GridSize): GridSelection {
  switch (a.type) {
    case 'select':
      return cell(a.row, a.col);
    case 'cell': {
      const { row, col } = a;
      if (a.button === 2) return s.ranges.some((r) => inRange(r, row, col)) ? s : cell(row, col);
      if (a.shift && s.focus) {
        const ranges = s.ranges.length ? s.ranges.slice() : [{ r1: s.focus.row, c1: s.focus.col, r2: row, c2: col }];
        const last = ranges[ranges.length - 1];
        ranges[ranges.length - 1] = { ...last, r2: row, c2: col };
        return { ranges, focus: s.focus };
      }
      if (a.mod) return { ranges: [...s.ranges, { r1: row, c1: col, r2: row, c2: col }], focus: { row, col } };
      return cell(row, col);
    }
    case 'row': {
      const { row } = a;
      const lastCol = size.cols - 1;
      if (lastCol < 0) return s;
      const range = { r1: row, c1: 0, r2: row, c2: lastCol };
      if (a.button === 2) return s.ranges.some((r) => inRange(r, row, 0)) ? s : { ranges: [range], focus: { row, col: 0 } };
      if (a.shift && s.focus) return { ranges: [{ ...range, r1: s.focus.row }], focus: s.focus };
      if (a.mod) return { ranges: [...s.ranges, range], focus: { row, col: 0 } };
      return { ranges: [range], focus: { row, col: 0 } };
    }
    case 'column': {
      if (!size.rows) return s;
      const { col } = a;
      const range = { r1: 0, c1: col, r2: size.rows - 1, c2: col };
      if (a.shift && s.focus) return { ranges: [{ ...range, c1: s.focus.col }], focus: s.focus };
      if (a.mod) return { ranges: [...s.ranges, range], focus: { row: 0, col } };
      return { ranges: [range], focus: { row: 0, col } };
    }
    case 'drag': {
      if (!s.ranges.length) return s;
      const ranges = s.ranges.slice();
      const last = ranges[ranges.length - 1];
      ranges[ranges.length - 1] = a.rows ? { ...last, r2: a.row } : { ...last, r2: a.row, c2: a.col };
      return { ranges, focus: s.focus };
    }
    case 'all':
      if (!size.rows || !size.cols) return s;
      return { ranges: [{ r1: 0, c1: 0, r2: size.rows - 1, c2: size.cols - 1 }], focus: (!a.resetFocus && s.focus) || { row: 0, col: 0 } };
    case 'clamp': {
      if (!s.focus) return s;
      const maxR = size.rows - 1;
      const maxC = size.cols - 1;
      if (maxR < 0 || maxC < 0) return emptySel;
      if (s.focus.row <= maxR && s.focus.col <= maxC && s.ranges.every((r) => hi(r.r1, r.r2) <= maxR && hi(r.c1, r.c2) <= maxC)) return s;
      const clamp = (v: number, m: number) => Math.min(v, m);
      return {
        focus: { row: clamp(s.focus.row, maxR), col: clamp(s.focus.col, maxC) },
        ranges: s.ranges.map((r) => ({ r1: clamp(r.r1, maxR), r2: clamp(r.r2, maxR), c1: clamp(r.c1, maxC), c2: clamp(r.c2, maxC) })),
      };
    }
  }
}

/** A navigation key: the key name and its modifiers. */
export interface MoveKey {
  key: string;
  shift: boolean;
  mod: boolean;
}

/**
 * Selection after a navigation key (arrows, Page Up / Down, Home / End; Mod
 * goes to the edge, Shift extends the last range) and the cell to scroll to;
 * null for any other key (Tab included: the focus leaves the grid). `page` is
 * the number of rows a page moves.
 */
export function moveSelection(s: GridSelection, k: MoveKey, size: GridSize, page: number): { sel: GridSelection; to: CellPos } | null {
  const f = s.focus || { row: 0, col: 0 };
  const extend = k.shift && s.ranges.length > 0;
  const end = s.ranges[s.ranges.length - 1];
  let row = extend ? end.r2 : f.row;
  let col = extend ? end.c2 : f.col;
  const { mod } = k;
  switch (k.key) {
    case 'ArrowDown':
      row = mod ? size.rows - 1 : row + 1;
      break;
    case 'ArrowUp':
      row = mod ? 0 : row - 1;
      break;
    case 'ArrowRight':
      col = mod ? size.cols - 1 : col + 1;
      break;
    case 'ArrowLeft':
      col = mod ? 0 : col - 1;
      break;
    case 'PageDown':
      row += page;
      break;
    case 'PageUp':
      row -= page;
      break;
    case 'Home':
      col = 0;
      if (mod) row = 0;
      break;
    case 'End':
      col = size.cols - 1;
      if (mod) row = size.rows - 1;
      break;
    default:
      return null;
  }
  row = Math.max(0, Math.min(size.rows - 1, row));
  col = Math.max(0, Math.min(size.cols - 1, col));
  if (extend) {
    const ranges = s.ranges.slice();
    ranges[ranges.length - 1] = { ...end, r2: row, c2: col };
    return { sel: { ranges, focus: s.focus || f }, to: { row, col } };
  }
  return { sel: cell(row, col), to: { row, col } };
}
