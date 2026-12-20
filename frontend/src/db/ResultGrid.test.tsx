import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { tr } from '../test/render';
import { afterEach, describe, expect, it } from 'vitest';
import ResultGrid from './ResultGrid';

// jsdom has no ResizeObserver (the grid follows its height).
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver;

afterEach(cleanup);

const cols = [
  { name: 'id', type: 'int4', numeric: true },
  { name: 'name', type: 'text', numeric: false },
];
const rows = [
  ['1', 'a'],
  ['2', 'b'],
];

describe('ResultGrid keyboard', () => {
  const grid = () => {
    render(<ResultGrid columns={cols} rows={rows} />);
    const el = document.querySelector<HTMLElement>('.rg-scroll')!;
    el.focus();
    return el;
  };

  it('lets Tab and Shift+Tab move the focus out of the grid', () => {
    const el = grid();
    fireEvent.keyDown(el, { key: 'ArrowDown' }); // a cell is selected
    expect(fireEvent.keyDown(el, { key: 'Tab' })).toBe(true); // not prevented
    expect(fireEvent.keyDown(el, { key: 'Tab', shiftKey: true })).toBe(true);
  });

  it('moves between cells with the arrows', () => {
    const el = grid();
    expect(fireEvent.keyDown(el, { key: 'ArrowRight' })).toBe(false); // prevented: handled
    expect(document.querySelector('.rg-cell.focus')?.textContent).toBe('a');
  });
});

describe('ResultGrid accessibility', () => {
  it('exposes a grid of rows, headers and cells, the selection as aria-selected', () => {
    render(<ResultGrid columns={cols} rows={rows} />);
    const grid = screen.getByRole('grid');
    expect(grid.getAttribute('aria-rowcount')).toBe('3');
    expect(grid.getAttribute('aria-colcount')).toBe('3');
    expect(screen.getAllByRole('row')).toHaveLength(3); // header + 2 rows
    expect(screen.getAllByRole('columnheader').map((h) => h.textContent)).toEqual(['', 'idint4', 'nametext']);
    expect(screen.getAllByRole('rowheader').map((h) => h.textContent)).toEqual(['1', '2']);
    grid.focus();
    fireEvent.keyDown(grid, { key: 'ArrowDown' });
    const selected = screen.getAllByRole('gridcell').filter((c) => c.getAttribute('aria-selected') === 'true');
    expect(selected.map((c) => c.textContent)).toEqual(['2']);
    expect(grid.getAttribute('aria-activedescendant')).toBe(selected[0].id);
  });

  it('selects every cell with the corner button, the keyboard staying on the grid', () => {
    render(<ResultGrid columns={cols} rows={rows} />);
    const corner = screen.getByRole('button', { name: tr('db.select_all') });
    fireEvent.mouseDown(corner);
    expect(document.activeElement).toBe(screen.getByRole('grid'));
    expect(screen.getAllByRole('gridcell').every((c) => c.getAttribute('aria-selected') === 'true')).toBe(true);
  });

  it('selects every cell when the corner button is activated without a pointer', () => {
    render(<ResultGrid columns={cols} rows={rows} />);
    fireEvent.click(screen.getByRole('button', { name: tr('db.select_all') }), { detail: 0 });
    expect(screen.getAllByRole('gridcell').filter((c) => c.getAttribute('aria-selected') === 'true')).toHaveLength(4);
  });
});
