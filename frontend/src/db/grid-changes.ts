// Pending changes of the data editor: cell edits of existing rows, rows to
// delete and rows to insert, turned into RowChange values for the engine.
import type { Cell, ResultColumn, RowChange, TableData } from './dbapi';
import type { CellRange } from './grid-selection';

/** A cell of a new row: undefined = column default. */
export type NewCell = Cell | undefined;

export interface NewRow {
  id: number;
  values: NewCell[];
}

export interface Pending {
  /** Original row index → visible column index → new value. */
  edits: Map<number, Map<number, Cell>>;
  deleted: Set<number>;
  inserts: NewRow[];
}

export const noChanges = (): Pending => ({ edits: new Map(), deleted: new Set(), inserts: [] });

export const changeCount = (p: Pending) => {
  let n = p.deleted.size + p.inserts.length;
  for (const [row, m] of p.edits) if (!p.deleted.has(row) && m.size) n++;
  return n;
};

/** Visible part of a page: the hidden ctid column is left out. */
export function view(data: TableData | null) {
  const cols: ResultColumn[] = data?.result.columns || [];
  const skip = data?.hiddenCtid ? 1 : 0;
  return { skip, columns: cols.slice(skip) };
}

let nextId = 1;
export const newRow = (values: NewCell[]): NewRow => ({ id: nextId++, values });

/** Builds the changes to send. */
export function buildChanges(data: TableData, p: Pending): RowChange[] {
  const all = data.result.columns || [];
  const rows = data.result.rows || [];
  const { columns } = view(data);
  const keyIdx = (data.keyColumns || []).map((k) => [k, all.findIndex((c) => c.name === k)] as const);
  const key = (row: number) => {
    const k: Record<string, Cell> = {};
    for (const [name, i] of keyIdx) k[name] = i >= 0 ? rows[row][i] : null;
    return k;
  };
  const out: RowChange[] = [];
  for (const row of [...p.deleted].sort((a, b) => a - b)) out.push({ kind: 'delete', key: key(row), values: {} });
  for (const [row, m] of [...p.edits].sort((a, b) => a[0] - b[0])) {
    if (p.deleted.has(row) || !m.size) continue;
    const values: Record<string, Cell> = {};
    for (const [col, v] of m) values[columns[col].name] = v;
    out.push({ kind: 'update', key: key(row), values });
  }
  for (const r of [...p.inserts].reverse()) {
    const values: Record<string, Cell> = {};
    r.values.forEach((v, i) => {
      if (v !== undefined) values[columns[i].name] = v;
    });
    out.push({ kind: 'insert', key: {}, values });
  }
  return out;
}

// ---------------------------------------------------------------- operations
// Displayed row r: the new rows first (r < inserts.length), then the page's
// rows (original index r - inserts.length).

/** Rows shown: the new rows, then the page with its edited values (hidden ctid left out). */
export function displayRows(p: Pending, origRows: Cell[][], skip: number): Cell[][] {
  const out: Cell[][] = p.inserts.map((r) => r.values.map((v) => (v === undefined ? '' : v)));
  origRows.forEach((r, i) => {
    const vis = skip ? r.slice(skip) : r;
    const m = p.edits.get(i);
    if (!m || !m.size) out.push(vis);
    else out.push(vis.map((v, c) => (m.has(c) ? (m.get(c) as Cell) : v)));
  });
  return out;
}

/** Class of a displayed row: new, deleted or modified. */
export function rowState(p: Pending, r: number): 'row-new' | 'row-deleted' | 'row-modified' | undefined {
  const nIns = p.inserts.length;
  if (r < nIns) return 'row-new';
  const o = r - nIns;
  if (p.deleted.has(o)) return 'row-deleted';
  return p.edits.get(o)?.size ? 'row-modified' : undefined;
}

/** Class of a displayed cell: column default of a new row, or modified. */
export function cellState(p: Pending, r: number, c: number): 'is-default' | 'cell-modified' | undefined {
  const nIns = p.inserts.length;
  if (r < nIns) return p.inserts[r].values[c] === undefined ? 'is-default' : 'cell-modified';
  return p.edits.get(r - nIns)?.has(c) ? 'cell-modified' : undefined;
}

/** A deleted row of the page (new rows are removed instead). */
export const isDeleted = (p: Pending, r: number) => r >= p.inserts.length && p.deleted.has(r - p.inserts.length);

/**
 * Sets a displayed cell; a page cell set back to its original value (in
 * `page`, the rows as read, `skip` hidden columns first) is no change any more.
 */
export function setCell(p: Pending, r: number, c: number, v: Cell, page: Cell[][], skip: number): Pending {
  if (r < p.inserts.length) {
    const inserts = p.inserts.slice();
    const values = inserts[r].values.slice();
    values[c] = v;
    inserts[r] = { ...inserts[r], values };
    return { ...p, inserts };
  }
  const o = r - p.inserts.length;
  const orig = page[o]?.[c + skip];
  const edits = new Map(p.edits);
  const m = new Map(edits.get(o) || []);
  if (v === orig) m.delete(c);
  else m.set(c, v);
  if (m.size) edits.set(o, m);
  else edits.delete(o);
  return { ...p, edits };
}

/** Sets the selected cells to NULL, except in deleted rows. */
export function setNulls(p: Pending, ranges: CellRange[], page: Cell[][], skip: number): Pending {
  let out = p;
  for (const rg of ranges) {
    for (let r = Math.min(rg.r1, rg.r2); r <= Math.max(rg.r1, rg.r2); r++) {
      if (isDeleted(p, r)) continue;
      for (let c = Math.min(rg.c1, rg.c2); c <= Math.max(rg.c1, rg.c2); c++) out = setCell(out, r, c, null, page, skip);
    }
  }
  return out;
}

/** New rows added on top. */
export const addRows = (p: Pending, rows: NewRow[]): Pending => ({ ...p, inserts: [...rows, ...p.inserts] });

/**
 * Copies of the selected displayed rows as new rows, key columns left to
 * their default (a new row's own defaults are kept).
 */
export function duplicates(p: Pending, sel: number[], rows: Cell[][], columns: ResultColumn[], keyColumns: string[]): NewRow[] {
  const keys = new Set(keyColumns);
  const nIns = p.inserts.length;
  return sel.map((r) => {
    const src = rows[r];
    return newRow(columns.map((c, i): NewCell => (keys.has(c.name) ? undefined : r < nIns ? p.inserts[r].values[i] : src[i])));
  });
}

/** Deletes the selected rows (new ones are removed), or restores them when all the selected page rows are deleted already. */
export function toggleDeleted(p: Pending, sel: number[]): Pending {
  const insIdx = new Set(sel.filter((r) => r < p.inserts.length));
  const orig = sel.filter((r) => r >= p.inserts.length).map((r) => r - p.inserts.length);
  const deleted = new Set(p.deleted);
  const allDeleted = orig.length > 0 && orig.every((o) => deleted.has(o));
  for (const o of orig) allDeleted ? deleted.delete(o) : deleted.add(o);
  return { ...p, deleted, inserts: p.inserts.filter((_, i) => !insIdx.has(i)) };
}

/** Drops the changes of the selected rows (new ones are removed). */
export function revertRows(p: Pending, sel: number[]): Pending {
  const insIdx = new Set(sel.filter((r) => r < p.inserts.length));
  const edits = new Map(p.edits);
  const deleted = new Set(p.deleted);
  for (const r of sel) {
    if (r < p.inserts.length) continue;
    edits.delete(r - p.inserts.length);
    deleted.delete(r - p.inserts.length);
  }
  return { edits, deleted, inserts: p.inserts.filter((_, i) => !insIdx.has(i)) };
}

/** Focus row once the given new rows went from the top: the selection stays on the same row. */
export const rowAfterRemoval = (focusRow: number, removed: number[]) => Math.max(0, focusRow - removed.filter((r) => r < focusRow).length);
