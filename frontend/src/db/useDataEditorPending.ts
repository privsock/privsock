// Pending changes of the data editor over the page read (grid-changes.ts):
// the rows shown, their classes, and the operations on them.
import { useCallback, useMemo, useState } from 'react';
import type { Cell, TableData } from './dbapi';
import {
  addRows,
  cellState,
  changeCount,
  displayRows,
  NewRow,
  noChanges,
  Pending,
  revertRows,
  rowState,
  setCell,
  setNulls,
  toggleDeleted,
  view,
} from './grid-changes';
import type { CellRange } from './grid-selection';

export function useDataEditorPending(data: TableData | null) {
  const [pending, setPending] = useState<Pending>(noChanges);
  const { skip, columns } = useMemo(() => view(data), [data]);
  const origRows = data?.result.rows || [];
  const rows: Cell[][] = useMemo(() => displayRows(pending, origRows, skip), [origRows, skip, pending]);
  const rowClass = useCallback((r: number) => rowState(pending, r), [pending]);
  const cellClass = useCallback((r: number, c: number) => cellState(pending, r, c), [pending]);
  const nChanges = changeCount(pending);
  return {
    pending,
    /** Displayed rows: the new rows first, then the page. */
    rows,
    /** Visible columns (the hidden ctid left out). */
    columns,
    /** Number of new rows (shown first). */
    nIns: pending.inserts.length,
    nChanges,
    dirty: nChanges > 0,
    rowClass,
    cellClass,
    setCell: (r: number, c: number, v: Cell) => setPending((p) => setCell(p, r, c, v, origRows, skip)),
    setNulls: (ranges: CellRange[]) => setPending((p) => setNulls(p, ranges, origRows, skip)),
    addRows: (rs: NewRow[]) => setPending((p) => addRows(p, rs)),
    toggleDeleted: (sel: number[]) => setPending((p) => toggleDeleted(p, sel)),
    revertRows: (sel: number[]) => setPending((p) => revertRows(p, sel)),
    reset: () => setPending(noChanges()),
  };
}
