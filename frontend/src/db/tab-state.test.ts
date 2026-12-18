import { describe, expect, it } from 'vitest';
import { dataTabHint } from './tab-state';

describe('dataTabHint', () => {
  it('names the database, and the schema unless it is the default one', () => {
    expect(dataTabHint('postgres', 'shop', 'public')).toBe('shop');
    expect(dataTabHint('postgres', 'shop', 'sales')).toBe('shop.sales');
    expect(dataTabHint('oracle', 'FREEPDB1', 'SHOP')).toBe('FREEPDB1.SHOP');
  });

  it('MySQL has no schema level: the database alone, not "db.db"', () => {
    expect(dataTabHint('mysql', 'shop', 'shop')).toBe('shop');
  });
});
