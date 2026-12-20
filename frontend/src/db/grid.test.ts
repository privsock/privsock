import { afterEach, describe, expect, it, vi } from 'vitest';
import type { KeyboardEvent as ReactKeyboardEvent } from 'react';
import type { ResultColumn, TableData } from './dbapi';
import { qualified, quoteIdent } from './dbapi';
import {
  addRows,
  buildChanges,
  cellState,
  changeCount,
  displayRows,
  duplicates,
  isDeleted,
  newRow,
  noChanges,
  Pending,
  revertRows,
  rowAfterRemoval,
  rowState,
  setCell,
  setNulls,
  toggleDeleted,
  view,
} from './grid-changes';
import { columnWidth, download, prettyJson, sqlLiteral, toCSV, toInsert, toJSON, toTSV } from './grid-format';
import { isolateKeys } from './grid-keys';

const saveTextFile = vi.hoisted(() => vi.fn());
vi.mock('../../bindings/privsock/internal/app/app', () => ({ SaveTextFile: saveTextFile }));

const col = (name: string, type = 'text', numeric = false): ResultColumn => ({ name, type, numeric });

describe('quoteIdent / qualified', () => {
  it('leaves simple lower-case names bare', () => {
    expect(quoteIdent('users')).toBe('users');
    expect(quoteIdent('_tmp$1')).toBe('_tmp$1');
  });

  it('quotes names with upper case, spaces, leading digits or quotes', () => {
    expect(quoteIdent('Users')).toBe('"Users"');
    expect(quoteIdent('order lines')).toBe('"order lines"');
    expect(quoteIdent('1st')).toBe('"1st"');
    expect(quoteIdent('a"b')).toBe('"a""b"');
    expect(quoteIdent('été')).toBe('"été"');
    expect(quoteIdent('')).toBe('""');
  });

  it('quotes reserved keywords, like the server side', () => {
    expect(quoteIdent('user')).toBe('"user"');
    expect(quoteIdent('order')).toBe('"order"');
    expect(quoteIdent('select')).toBe('"select"');
    expect(quoteIdent('users')).toBe('users');
    expect(qualified('public', 'user')).toBe('public."user"');
  });

  it('qualifies schema.name, each part quoted as needed', () => {
    expect(qualified('public', 'users')).toBe('public.users');
    expect(qualified('Sales', 'Order Lines')).toBe('"Sales"."Order Lines"');
  });
});

describe('grid-format', () => {
  const cols = [col('id', 'int4', true), col('name'), col('active', 'bool'), col('meta', 'jsonb')];
  const rows = [
    ['1', 'Alice', 't', '{"a":1}'],
    ['2', 'Bob "the" builder', 'f', null],
    ['3', 'tab\there', null, 'not json'],
  ];

  it('builds TSV for the clipboard, quoting cells with tabs, newlines or quotes', () => {
    expect(toTSV(cols, rows)).toBe(['1\tAlice\tt\t"{""a"":1}"', '2\t"Bob ""the"" builder"\tf\t', '3\t"tab\there"\t\tnot json'].join('\n'));
    expect(toTSV(cols, rows.slice(0, 1), true).split('\n')[0]).toBe('id\tname\tactive\tmeta');
    expect(toTSV(cols, [['1', 'a\nb', null, null]])).toBe('1\t"a\nb"\t\t');
  });

  it('builds CSV with a header and CRLF line ends, quoting separators', () => {
    expect(toCSV([col('a'), col('b')], [['x,y', 'semi;colon'], [null, 'say "hi"']])).toBe('a,b\r\n"x,y","semi;colon"\r\n,"say ""hi"""\r\n');
  });

  it('builds JSON with typed values: numbers, booleans, nested JSON, null', () => {
    expect(JSON.parse(toJSON(cols, rows))).toEqual([
      { id: 1, name: 'Alice', active: true, meta: { a: 1 } },
      { id: 2, name: 'Bob "the" builder', active: false, meta: null },
      { id: 3, name: 'tab\there', active: null, meta: 'not json' },
    ]);
  });

  it('keeps numeric strings that would lose precision or format', () => {
    const c = [col('n', 'numeric', true)];
    const out = JSON.parse(toJSON(c, [['12345678901234567890'], ['1.50'], ['NaN'], ['42']]));
    expect(out.map((o: { n: unknown }) => o.n)).toEqual(['12345678901234567890', '1.50', 'NaN', 42]);
  });

  it('builds SQL literals by column type', () => {
    expect(sqlLiteral(col('n', 'int4', true), '42')).toBe('42');
    expect(sqlLiteral(col('n', 'float8', true), '-1.5e10')).toBe('-1.5e10');
    expect(sqlLiteral(col('n', 'numeric', true), 'NaN')).toBe("'NaN'");
    expect(sqlLiteral(col('b', 'boolean'), 'true')).toBe('true');
    expect(sqlLiteral(col('b', 'bool'), 'f')).toBe('false');
    expect(sqlLiteral(col('s'), "O'Brien")).toBe("'O''Brien'");
    expect(sqlLiteral(undefined, '1')).toBe("'1'");
    expect(sqlLiteral(col('s'), null)).toBe('NULL');
  });

  it('builds INSERT statements with quoted column names', () => {
    const c = [col('id', 'int4', true), col('Full Name')];
    expect(toInsert('public.people', c, [['1', "d'Arc"], ['2', null]])).toBe(
      ['INSERT INTO public.people (id, "Full Name") VALUES (1, \'d\'\'Arc\');', 'INSERT INTO public.people (id, "Full Name") VALUES (2, NULL);'].join('\n'),
    );
    expect(toInsert('t', c, [])).toBe('');
  });

  it('pretty-prints JSON objects and arrays only', () => {
    expect(prettyJson(' {"a":[1,2]} ')).toBe('{\n  "a": [\n    1,\n    2\n  ]\n}');
    expect(prettyJson('[]')).toBe('[]');
    expect(prettyJson('"str"')).toBeNull();
    expect(prettyJson('42')).toBeNull();
    expect(prettyJson('{broken')).toBeNull();
  });

  it('sizes columns from their name, type and first values, within bounds', () => {
    const short = columnWidth(col('id', 'int4', true), [['1']], 0);
    const long = columnWidth(col('description'), [['x'.repeat(200)]], 0);
    const nulls = columnWidth(col('c'), [[null]], 0);
    expect(short).toBe(60);
    expect(long).toBe(380);
    expect(nulls).toBeGreaterThanOrEqual(72);
    expect(columnWidth(col('c'), [['a'], ['abcdefghijklmnopqrst']], 0)).toBeGreaterThan(columnWidth(col('c'), [['a']], 0));
    // Only the first 80 rows are measured.
    const rows = [...Array.from({ length: 80 }, () => ['a']), ['x'.repeat(50)]];
    expect(columnWidth(col('c'), rows, 0)).toBe(columnWidth(col('c'), [['a']], 0));
  });

  it('saves files through the native dialog binding', async () => {
    saveTextFile.mockResolvedValue('/tmp/out.csv');
    await expect(download('out.csv', 'a,b\r\n', 'text/csv')).resolves.toBe('/tmp/out.csv');
    expect(saveTextFile).toHaveBeenCalledWith('out.csv', 'a,b\r\n');
  });
});

describe('grid-changes', () => {
  function page(over: Partial<TableData> = {}): TableData {
    return {
      result: {
        command: 'SELECT',
        columns: [col('ctid', 'tid'), col('id', 'int4', true), col('name'), col('email')],
        rows: [
          ['(0,1)', '1', 'Alice', 'a@x'],
          ['(0,2)', '2', 'Bob', 'b@x'],
          ['(0,3)', '3', 'Carol', null],
        ],
        rowsAffected: 0,
        truncated: false,
        durationMs: 1,
      },
      keyColumns: ['id'],
      hiddenCtid: true,
      editable: true,
      total: 3,
      sql: '',
      ...over,
    };
  }

  const pending = (p: Partial<Pending>): Pending => ({ ...noChanges(), ...p });

  it('hides the ctid column from the visible columns', () => {
    expect(view(page()).skip).toBe(1);
    expect(view(page()).columns.map((c) => c.name)).toEqual(['id', 'name', 'email']);
    expect(view(page({ hiddenCtid: false })).columns).toHaveLength(4);
    expect(view(null)).toEqual({ skip: 0, columns: [] });
  });

  it('counts changed rows, not cells, and ignores edits of deleted rows', () => {
    expect(changeCount(noChanges())).toBe(0);
    const p = pending({
      edits: new Map([
        [0, new Map([[1, 'A'], [2, 'a@y']])],
        [1, new Map([[1, 'B']])],
        [2, new Map()],
      ]),
      deleted: new Set([1]),
      inserts: [newRow(['9', 'New', undefined])],
    });
    expect(changeCount(p)).toBe(3); // row 0 edited, row 1 deleted, one insert
  });

  it('builds deletes, then updates, then inserts, keyed by primary key with visible column indexes', () => {
    const data = page();
    const p = pending({
      edits: new Map([
        [2, new Map([[2, 'c@x']])],
        [0, new Map([[1, 'Alicia'], [2, null]])],
        [1, new Map([[1, 'ignored']])],
      ]),
      deleted: new Set([1]),
      inserts: [newRow(['10', 'first', undefined]), newRow([undefined, 'second', 's@x'])],
    });
    expect(buildChanges(data, p)).toEqual([
      { kind: 'delete', key: { id: '2' }, values: {} },
      { kind: 'update', key: { id: '1' }, values: { name: 'Alicia', email: null } },
      { kind: 'update', key: { id: '3' }, values: { email: 'c@x' } },
      // Newest insert first (shown on top of the grid); undefined = column default.
      { kind: 'insert', key: {}, values: { name: 'second', email: 's@x' } },
      { kind: 'insert', key: {}, values: { id: '10', name: 'first' } },
    ]);
  });

  it('identifies rows by ctid when the table has no primary key', () => {
    const data = page({ keyColumns: ['ctid'] });
    const p = pending({ edits: new Map([[1, new Map([[0, '20']])]]), deleted: new Set([2]) });
    expect(buildChanges(data, p)).toEqual([
      { kind: 'delete', key: { ctid: '(0,3)' }, values: {} },
      { kind: 'update', key: { ctid: '(0,2)' }, values: { id: '20' } },
    ]);
  });

  it('uses composite keys and null for key columns missing from the page', () => {
    const data = page({ keyColumns: ['id', 'name', 'tenant'] });
    const p = pending({ deleted: new Set([0]) });
    expect(buildChanges(data, p)).toEqual([{ kind: 'delete', key: { id: '1', name: 'Alice', tenant: null }, values: {} }]);
  });

  it('sorts deleted rows by index, numerically', () => {
    const data = page();
    data.result.rows = Array.from({ length: 12 }, (_, i) => ['', String(i), '', '']);
    const p = pending({ deleted: new Set([10, 2, 1]) });
    expect(buildChanges(data, p).map((c) => c.key.id)).toEqual(['1', '2', '10']);
  });

  it('gives new rows unique ids', () => {
    const a = newRow([]);
    const b = newRow([]);
    expect(a.id).not.toBe(b.id);
  });
  describe('operations', () => {
    // Displayed rows: the new rows first, then the page (ctid hidden: skip 1).
    const data = page();
    const orig = data.result.rows!;
    const withInsert = () => pending({ inserts: [newRow(['9', undefined, 'n@x'])] });

    it('shows the new rows on top, then the page with its edits, ctid left out', () => {
      const p = { ...withInsert(), edits: new Map([[1, new Map([[1, 'Bobby']])]]) };
      expect(displayRows(p, orig, 1)).toEqual([
        ['9', '', 'n@x'],
        ['1', 'Alice', 'a@x'],
        ['2', 'Bobby', 'b@x'],
        ['3', 'Carol', null],
      ]);
    });

    it('classes rows and cells: new, deleted, modified, column default', () => {
      const p = { ...withInsert(), edits: new Map([[0, new Map([[2, 'z']])]]), deleted: new Set([1]) };
      expect([0, 1, 2, 3].map((r) => rowState(p, r))).toEqual(['row-new', 'row-modified', 'row-deleted', undefined]);
      expect(cellState(p, 0, 0)).toBe('cell-modified');
      expect(cellState(p, 0, 1)).toBe('is-default');
      expect(cellState(p, 1, 2)).toBe('cell-modified');
      expect(cellState(p, 1, 1)).toBeUndefined();
      expect([0, 1, 2].map((r) => isDeleted(p, r))).toEqual([false, false, true]);
    });

    it('sets cells of new rows and of the page; back to the original is no change', () => {
      let p = setCell(withInsert(), 0, 1, 'new', orig, 1);
      expect(p.inserts[0].values).toEqual(['9', 'new', 'n@x']);
      p = setCell(p, 1, 1, 'Alicia', orig, 1);
      expect(p.edits.get(0)).toEqual(new Map([[1, 'Alicia']]));
      p = setCell(p, 1, 1, 'Alice', orig, 1);
      expect(p.edits.has(0)).toBe(false);
      expect(changeCount(p)).toBe(1);
    });

    it('sets the selected cells to NULL, skipping deleted rows', () => {
      const p = setNulls(pending({ deleted: new Set([1]) }), [{ r1: 2, c1: 2, r2: 0, c2: 1 }], orig, 1);
      expect(p.edits.get(0)).toEqual(new Map([[1, null], [2, null]]));
      expect(p.edits.has(1)).toBe(false);
      // Carol's email is NULL already: no change.
      expect(p.edits.get(2)).toEqual(new Map([[1, null]]));
    });

    it('duplicates rows without their key, keeping the defaults of a new row', () => {
      const p = withInsert();
      const rows = displayRows(p, orig, 1);
      const copies = duplicates(p, [0, 2], rows, view(data).columns, ['id']);
      expect(copies.map((r) => r.values)).toEqual([
        [undefined, undefined, 'n@x'],
        [undefined, 'Bob', 'b@x'],
      ]);
      expect(addRows(p, copies).inserts.map((r) => r.values[2])).toEqual(['n@x', 'b@x', 'n@x']);
    });

    it('deletes page rows and removes new ones; restores when all are deleted already', () => {
      let p = toggleDeleted(withInsert(), [0, 1, 2]);
      expect(p.inserts).toHaveLength(0);
      expect([...p.deleted]).toEqual([0, 1]);
      p = toggleDeleted(p, [0, 1]);
      expect(p.deleted.size).toBe(0);
      // Mixed: some deleted, some not → all deleted.
      p = toggleDeleted(pending({ deleted: new Set([0]) }), [0, 1]);
      expect([...p.deleted].sort()).toEqual([0, 1]);
    });

    it('reverts the selected rows only', () => {
      const p = revertRows(
        { ...withInsert(), edits: new Map([[0, new Map([[1, 'x']])], [2, new Map([[1, 'y']])]]), deleted: new Set([1]) },
        [0, 1, 2],
      );
      expect(p.inserts).toHaveLength(0);
      expect([...p.edits.keys()]).toEqual([2]);
      expect(p.deleted.size).toBe(0);
    });

    it('keeps the focus on the same row when new rows above it go', () => {
      expect(rowAfterRemoval(5, [0, 1, 7])).toBe(3);
      expect(rowAfterRemoval(0, [0])).toBe(0);
    });
  });
});

describe('isolateKeys', () => {
  afterEach(() => vi.restoreAllMocks());

  function keyEvent(key: string, o: { meta?: boolean; ctrl?: boolean; shift?: boolean } = {}) {
    const stopPropagation = vi.fn();
    const e = { key, metaKey: !!o.meta, ctrlKey: !!o.ctrl, shiftKey: !!o.shift, stopPropagation } as unknown as ReactKeyboardEvent;
    isolateKeys(e);
    return stopPropagation.mock.calls.length > 0;
  }

  it('keeps Cmd/Ctrl shortcuts and function keys away from the application', () => {
    expect(keyEvent('f', { meta: true })).toBe(true);
    expect(keyEvent('n', { ctrl: true })).toBe(true);
    expect(keyEvent('F5')).toBe(true);
    expect(keyEvent('F12')).toBe(true);
    expect(keyEvent('w', { meta: true })).toBe(true);
  });

  it('lets plain typing, Escape and Shift+Cmd/Ctrl+W through', () => {
    expect(keyEvent('a')).toBe(false);
    expect(keyEvent('F')).toBe(false);
    expect(keyEvent('Escape', { meta: true })).toBe(false);
    expect(keyEvent('W', { meta: true, shift: true })).toBe(false);
    expect(keyEvent('w', { ctrl: true, shift: true })).toBe(false);
  });
});
