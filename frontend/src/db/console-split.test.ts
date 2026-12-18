import { describe, expect, it } from 'vitest';
import { charPosToOffset, splitStatements, statementAt } from './console-split';
import mysqlCases from '../../../internal/mysql/testdata/split.json';
import oracleCases from '../../../internal/oracle/testdata/split.json';
import pgCases from '../../../internal/pg/testdata/split.json';

const texts = (src: string) => splitStatements(src).map((s) => s.text);

describe('splitStatements', () => {
  it('splits on semicolons and trims blanks around statements', () => {
    expect(texts('select 1;\n  select 2 ;\n\nselect 3')).toEqual(['select 1', 'select 2', 'select 3']);
  });

  it('gives offsets of each statement in the script, the ; excluded', () => {
    const src = '  select 1;\nselect 2;';
    const s = splitStatements(src);
    expect(s.map((x) => [x.from, x.to])).toEqual([
      [2, 10],
      [12, 20],
    ]);
    for (const x of s) expect(src.slice(x.from, x.to)).toBe(x.text);
  });

  it('drops empty statements and statements made only of comments', () => {
    expect(texts(';;  ;\n-- just a comment\n;/* block */;select 1;;')).toEqual(['select 1']);
    expect(splitStatements('')).toEqual([]);
    expect(splitStatements('   \n\t')).toEqual([]);
  });

  it('keeps comments inside a statement but starts it at the first significant character', () => {
    expect(texts('-- header\nselect /* inline; */ 1 -- trailing;\n;')).toEqual(['select /* inline; */ 1']);
  });

  it('ignores semicolons in strings, quoted identifiers and escaped quotes', () => {
    expect(texts("insert into t values ('a;b', 'it''s; fine');select \"odd;name\"\"x\" from t")).toEqual([
      "insert into t values ('a;b', 'it''s; fine')",
      'select "odd;name""x" from t',
    ]);
  });

  it("handles E'' strings with backslash escapes, but not in plain strings", () => {
    expect(texts("select E'it\\'s;here';select 2")).toEqual(["select E'it\\'s;here'", 'select 2']);
    // In a standard string a backslash is a plain character: the string ends at the second quote.
    expect(texts("select 'a\\';select 2")).toEqual(["select 'a\\'", 'select 2']);
    // "e" ending an identifier does not start an E string.
    expect(texts("select type'x\\';select 2")).toEqual(["select type'x\\'", 'select 2']);
  });

  it('ignores semicolons in dollar-quoted bodies, tagged or not', () => {
    const fn = 'create function f() returns int as $$ begin return 1; end; $$ language plpgsql';
    const tagged = 'do $body$ begin perform 1; raise notice $$x;$$; end $body$';
    expect(texts(`${fn};\n${tagged};select 3`)).toEqual([fn, tagged, 'select 3']);
  });

  it('does not take positional parameters or identifiers with $ for dollar quotes', () => {
    expect(texts('select $1, $2; select a$b$ from t; select 3')).toEqual(['select $1, $2', 'select a$b$ from t', 'select 3']);
  });

  it('handles nested block comments as PostgreSQL does', () => {
    expect(texts('/* outer /* inner; */ still comment; */ select 1; select 2')).toEqual(['select 1', 'select 2']);
  });

  it('does not split inside parentheses (rule / function bodies)', () => {
    expect(texts('create rule r as on insert to t do also (insert into a values (1); insert into b values (2)); select 1')).toEqual([
      'create rule r as on insert to t do also (insert into a values (1); insert into b values (2))',
      'select 1',
    ]);
  });

  it('recovers after unbalanced parentheses at the next statement', () => {
    expect(texts('select (1;\nselect 2')).toEqual(['select (1;\nselect 2']);
    expect(texts('select 1);select 2')).toEqual(['select 1)', 'select 2']);
  });

  it('keeps unterminated strings, identifiers, dollar quotes and comments to the end of the script', () => {
    expect(texts("select 'abc; def")).toEqual(["select 'abc; def"]);
    expect(texts('select "abc; def')).toEqual(['select "abc; def']);
    expect(texts('select $$abc; def')).toEqual(['select $$abc; def']);
    expect(texts('select 1 /* never closed; select 2')).toEqual(['select 1']);
  });

  it('handles non-ASCII identifiers and text', () => {
    expect(texts('select prénom from élèves; select \'été;\'')).toEqual(['select prénom from élèves', "select 'été;'"]);
  });
});

// The cases shared with the server's splitters (internal/*/testdata/split.json,
// read by their Go tests too): the editor runs what the server splits. A
// case's "go" statements are the server's when they differ on purpose
// (comments around a statement kept there).
describe('splitting shared with the server', () => {
  const dialects = [
    ['postgres', pgCases],
    ['mysql', mysqlCases],
    ['oracle', oracleCases],
  ] as const;
  for (const [dialect, cases] of dialects) {
    for (const c of cases as { name: string; script: string; statements: string[] }[]) {
      it(`${dialect}: ${c.name}`, () => {
        const st = splitStatements(c.script, dialect);
        expect(st.map((s) => s.text)).toEqual(c.statements);
        for (const s of st) expect(c.script.slice(s.from, s.to)).toBe(s.text);
      });
    }
  }
});

describe('statementAt', () => {
  const src = 'select 1;\n\nselect 2;  -- c\nselect 3';
  const stmts = splitStatements(src);

  it('returns null without statements', () => {
    expect(statementAt([], 0)).toBeNull();
  });

  it('returns the statement containing the cursor', () => {
    expect(statementAt(stmts, 0)!.text).toBe('select 1');
    expect(statementAt(stmts, 4)!.text).toBe('select 1');
    expect(statementAt(stmts, src.indexOf('select 2') + 3)!.text).toBe('select 2');
    expect(statementAt(stmts, src.length)!.text).toBe('select 3');
  });

  it('returns the statement just before when the cursor is right after its ;', () => {
    expect(statementAt(stmts, src.indexOf(';') + 1)!.text).toBe('select 1');
  });

  it('returns the closest statement before the cursor in the blanks between statements', () => {
    expect(statementAt(stmts, src.indexOf('-- c') + 2)!.text).toBe('select 2');
    expect(statementAt(stmts, src.indexOf('\n\n') + 1)!.text).toBe('select 1');
  });

  it('returns the first statement when the cursor is before every statement', () => {
    const s = splitStatements('\n\n  select 1; select 2');
    expect(statementAt(s, 0)!.text).toBe('select 1');
  });
});

describe('charPosToOffset', () => {
  it('converts 1-based PostgreSQL positions to offsets', () => {
    expect(charPosToOffset('select x', 1)).toBe(0);
    expect(charPosToOffset('select x', 8)).toBe(7);
  });

  it('counts astral characters as one PostgreSQL character', () => {
    const text = "select '😀', bad";
    // PostgreSQL position of "bad": 15 characters before it.
    const pos = [...text.slice(0, text.indexOf('bad'))].length + 1;
    expect(charPosToOffset(text, pos)).toBe(text.indexOf('bad'));
  });

  it('clamps positions past the end and below 1', () => {
    expect(charPosToOffset('abc', 99)).toBe(3);
    expect(charPosToOffset('abc', 0)).toBe(0);
  });
});
