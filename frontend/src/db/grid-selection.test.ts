import { describe, expect, it } from 'vitest';
import { emptySel, GridSelection, moveSelection, selectedCols, selectedRows, selectionReducer } from './grid-selection';

const size = { rows: 10, cols: 4 };
const click = { button: 0, shift: false, mod: false };
const one = (row: number, col: number): GridSelection => ({ ranges: [{ r1: row, c1: col, r2: row, c2: col }], focus: { row, col } });

describe('grid selection', () => {
  it('lists the rows and columns touched by the ranges', () => {
    const s: GridSelection = { ranges: [{ r1: 3, c1: 2, r2: 1, c2: 2 }, { r1: 7, c1: 0, r2: 7, c2: 0 }], focus: null };
    expect(selectedRows(s)).toEqual([1, 2, 3, 7]);
    expect(selectedCols(s)).toEqual([0, 2]);
  });

  it('selects a cell, extends with Shift, adds with Mod', () => {
    let s = selectionReducer(emptySel, { type: 'cell', row: 1, col: 1, ...click }, size);
    expect(s).toEqual(one(1, 1));
    s = selectionReducer(s, { type: 'cell', row: 3, col: 2, ...click, shift: true }, size);
    expect(s).toEqual({ ranges: [{ r1: 1, c1: 1, r2: 3, c2: 2 }], focus: { row: 1, col: 1 } });
    s = selectionReducer(s, { type: 'cell', row: 8, col: 0, ...click, mod: true }, size);
    expect(s.ranges).toHaveLength(2);
    expect(s.focus).toEqual({ row: 8, col: 0 });
  });

  it('keeps the selection on a right click inside it, else selects the cell', () => {
    const s: GridSelection = { ranges: [{ r1: 0, c1: 0, r2: 2, c2: 2 }], focus: { row: 0, col: 0 } };
    expect(selectionReducer(s, { type: 'cell', row: 1, col: 1, ...click, button: 2 }, size)).toBe(s);
    expect(selectionReducer(s, { type: 'cell', row: 5, col: 1, ...click, button: 2 }, size)).toEqual(one(5, 1));
  });

  it('selects whole rows from the gutter and whole columns from the headers', () => {
    expect(selectionReducer(emptySel, { type: 'row', row: 2, ...click }, size)).toEqual({ ranges: [{ r1: 2, c1: 0, r2: 2, c2: 3 }], focus: { row: 2, col: 0 } });
    expect(selectionReducer(one(1, 1), { type: 'row', row: 4, ...click, shift: true }, size).ranges).toEqual([{ r1: 1, c1: 0, r2: 4, c2: 3 }]);
    expect(selectionReducer(emptySel, { type: 'row', row: 2, ...click }, { rows: 3, cols: 0 })).toBe(emptySel);
    expect(selectionReducer(emptySel, { type: 'column', col: 1, shift: false, mod: false }, size)).toEqual({ ranges: [{ r1: 0, c1: 1, r2: 9, c2: 1 }], focus: { row: 0, col: 1 } });
    expect(selectionReducer(emptySel, { type: 'column', col: 1, shift: false, mod: false }, { rows: 0, cols: 4 })).toBe(emptySel);
  });

  it('drags the last range over cells, or over whole rows from the gutter', () => {
    const s = one(1, 1);
    expect(selectionReducer(s, { type: 'drag', row: 4, col: 3, rows: false }, size).ranges).toEqual([{ r1: 1, c1: 1, r2: 4, c2: 3 }]);
    const rows = selectionReducer(emptySel, { type: 'row', row: 1, ...click }, size);
    expect(selectionReducer(rows, { type: 'drag', row: 4, col: 2, rows: true }, size).ranges).toEqual([{ r1: 1, c1: 0, r2: 4, c2: 3 }]);
    expect(selectionReducer(emptySel, { type: 'drag', row: 4, col: 2, rows: false }, size)).toBe(emptySel);
  });

  it('selects all, keeping the focus unless asked (corner)', () => {
    const all = { r1: 0, c1: 0, r2: 9, c2: 3 };
    expect(selectionReducer(one(5, 2), { type: 'all' }, size)).toEqual({ ranges: [all], focus: { row: 5, col: 2 } });
    expect(selectionReducer(one(5, 2), { type: 'all', resetFocus: true }, size)).toEqual({ ranges: [all], focus: { row: 0, col: 0 } });
    expect(selectionReducer(emptySel, { type: 'all' }, { rows: 0, cols: 4 })).toBe(emptySel);
  });

  it('clamps the selection when rows or columns go away', () => {
    const s: GridSelection = { ranges: [{ r1: 2, c1: 1, r2: 8, c2: 3 }], focus: { row: 8, col: 3 } };
    expect(selectionReducer(s, { type: 'clamp' }, size)).toBe(s);
    expect(selectionReducer(s, { type: 'clamp' }, { rows: 5, cols: 2 })).toEqual({ ranges: [{ r1: 2, c1: 1, r2: 4, c2: 1 }], focus: { row: 4, col: 1 } });
    expect(selectionReducer(s, { type: 'clamp' }, { rows: 0, cols: 2 })).toBe(emptySel);
  });

  describe('keyboard', () => {
    const key = (k: string, mods: { shift?: boolean; mod?: boolean } = {}) => ({ key: k, shift: !!mods.shift, mod: !!mods.mod });

    it('moves the focus cell, within the data, Mod to the edge', () => {
      expect(moveSelection(emptySel, key('ArrowDown'), size, 5)).toEqual({ sel: one(1, 0), to: { row: 1, col: 0 } });
      expect(moveSelection(one(0, 0), key('ArrowUp'), size, 5)?.sel).toEqual(one(0, 0));
      expect(moveSelection(one(3, 1), key('ArrowRight', { mod: true }), size, 5)?.sel).toEqual(one(3, 3));
      expect(moveSelection(one(3, 1), key('ArrowDown', { mod: true }), size, 5)?.sel).toEqual(one(9, 1));
      expect(moveSelection(one(3, 1), key('PageDown'), size, 5)?.sel).toEqual(one(8, 1));
      expect(moveSelection(one(3, 1), key('PageUp'), size, 5)?.sel).toEqual(one(0, 1));
      expect(moveSelection(one(3, 2), key('Home'), size, 5)?.sel).toEqual(one(3, 0));
      expect(moveSelection(one(3, 2), key('End', { mod: true }), size, 5)?.sel).toEqual(one(9, 3));
    });

    it('extends the last range with Shift, the focus staying', () => {
      const r = moveSelection(one(2, 1), key('ArrowRight', { shift: true }), size, 5);
      expect(r).toEqual({ sel: { ranges: [{ r1: 2, c1: 1, r2: 2, c2: 2 }], focus: { row: 2, col: 1 } }, to: { row: 2, col: 2 } });
      expect(moveSelection(r!.sel, key('ArrowDown', { shift: true }), size, 5)?.sel.ranges).toEqual([{ r1: 2, c1: 1, r2: 3, c2: 2 }]);
    });

    it('leaves other keys (Tab) to the page', () => {
      expect(moveSelection(one(2, 1), key('Tab'), size, 5)).toBeNull();
      expect(moveSelection(one(2, 1), key('a'), size, 5)).toBeNull();
    });
  });
});
