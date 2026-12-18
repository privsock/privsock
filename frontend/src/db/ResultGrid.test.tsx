import { cleanup, fireEvent, render } from '@testing-library/react';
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
