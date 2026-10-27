// Pending changes of the data editor: cell edits of existing rows, rows to
// delete and rows to insert, turned into RowChange values for the engine.
import type { Cell, ResultColumn, RowChange, TableData } from './dbapi';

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
