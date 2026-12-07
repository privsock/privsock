import { describe, expect, it } from 'vitest';
import { splitStatements, statementAt } from './console-split';
import { cliName, dialectOf, qualifiedFor, quoteIdentFor, rowIdName, serverLabel } from './dialect';
import { ddlTarget } from './explorer-model';
import type { Routine } from './dbapi';

const texts = (src: string) => splitStatements(src, 'oracle').map((s) => s.text);

describe('Oracle statement splitting', () => {
  it('splits SQL on ; outside quotes, q-quotes and comments', () => {
    const src = "SELECT 'a;b', \"c;d\" FROM dual; -- x;\nSELECT q'[e;f]', Q'{g;h}' FROM dual /* ; */;\nSELECT 3 FROM dual";
    expect(texts(src)).toEqual(["SELECT 'a;b', \"c;d\" FROM dual", "SELECT q'[e;f]', Q'{g;h}' FROM dual", 'SELECT 3 FROM dual']);
  });

  it('keeps PL/SQL blocks whole, with their final ;, up to the "/" line', () => {
    const src = 'BEGIN\n  NULL;\n  DBMS_OUTPUT.PUT_LINE(\'x;y\');\nEND;\n/\nSELECT 1 FROM dual;\nCREATE OR REPLACE PROCEDURE p AS\nBEGIN\n  NULL;\nEND;\n /  \nDECLARE n NUMBER; BEGIN n := 1; END;';
    const st = splitStatements(src, 'oracle');
    expect(st.map((s) => s.text)).toEqual([
      "BEGIN\n  NULL;\n  DBMS_OUTPUT.PUT_LINE('x;y');\nEND;",
      'SELECT 1 FROM dual',
      'CREATE OR REPLACE PROCEDURE p AS\nBEGIN\n  NULL;\nEND;',
      'DECLARE n NUMBER; BEGIN n := 1; END;',
    ]);
    for (const s of st) expect(src.slice(s.from, s.to)).toBe(s.text);
    expect(statementAt(st, src.indexOf('NULL'))?.text).toMatch(/^BEGIN/);
  });

  it('ends a SQL statement with a "/" line too, and skips a leading comment', () => {
    expect(texts('-- note\nUPDATE t SET a = 1\n/\nCOMMIT')).toEqual(['UPDATE t SET a = 1', 'COMMIT']);
    expect(texts('SELECT 4 / 2 FROM dual;')).toEqual(['SELECT 4 / 2 FROM dual']);
  });

  it('does not treat a plain CREATE TABLE as PL/SQL', () => {
    expect(texts('CREATE TABLE t (a NUMBER); INSERT INTO t VALUES (1);')).toEqual(['CREATE TABLE t (a NUMBER)', 'INSERT INTO t VALUES (1)']);
  });
});

describe('Oracle dialect helpers', () => {
  it('quotes only names that need it', () => {
    expect(quoteIdentFor('oracle', 'EMP')).toBe('EMP');
    expect(quoteIdentFor('oracle', 'EMP_2$')).toBe('EMP_2$');
    expect(quoteIdentFor('oracle', 'emp')).toBe('"emp"');
    expect(quoteIdentFor('oracle', 'TABLE')).toBe('"TABLE"');
    expect(quoteIdentFor('oracle', 'A"B')).toBe('"A""B"');
    expect(quoteIdentFor('oracle', '1A')).toBe('"1A"');
    expect(qualifiedFor('oracle', 'HR', 'My Table')).toBe('HR."My Table"');
  });

  it('labels the server and its client', () => {
    expect(serverLabel('oracle', '23.5.0.24.07')).toBe('Oracle');
    expect(cliName('oracle')).toBe('sqlplus');
    expect(rowIdName('oracle')).toBe('ROWID');
    expect(rowIdName('postgres')).toBe('ctid');
    expect(dialectOf('oracle')).toBe('oracle');
    expect(dialectOf(undefined)).toBe('postgres');
  });

  it('opens the DDL of a package as a package', () => {
    const r: Routine = { name: 'PKG', kind: 'package', arguments: '', returns: '', language: 'PL/SQL', owner: 'HR', comment: '' };
    expect(ddlTarget({ id: 'x', parent: null, kind: 'routine', db: 'FREEPDB1', schema: 'HR', data: r, label: 'PKG' } as never, 'oracle')).toEqual({
      db: 'FREEPDB1',
      kind: 'package',
      schema: 'HR',
      name: 'PKG()',
    });
  });
});
