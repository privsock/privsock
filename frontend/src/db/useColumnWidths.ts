// Column widths of the result grid: measured from the data, resized by
// dragging a header's edge, kept while the column list stays the same.
import { MouseEvent as ReactMouseEvent, useLayoutEffect, useMemo, useState } from 'react';
import { useDragResize } from '../components/useDragResize';
import type { Cell, ResultColumn } from './dbapi';
import { columnWidth } from './grid-format';

/** Widths of the columns, their left offsets (plus the total width last) and the resize handler of a header edge. */
export function useColumnWidths(columns: ResultColumn[], rows: Cell[][]) {
  const drag = useDragResize();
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

  const startResize = (e: ReactMouseEvent, col: number) => {
    e.stopPropagation();
    const x0 = e.clientX;
    const w0 = colW[col];
    const base = colW.slice();
    drag(e, (ev) => {
      const nw = base.slice();
      nw[col] = Math.max(40, w0 + ev.clientX - x0);
      setWidths({ sig: signature, w: nw });
    });
  };

  return { colW, offsets, startResize };
}
