import { describe, expect, it } from 'vitest';
import { splitStatements, withDelimiter } from './console-split';
import { cliName, qualifiedFor, quoteIdentFor, serverLabel, shortVersion } from './dialect';
import { ddlTarget } from './explorer-model';
import type { Index, Role, Routine } from './dbapi';

describe('MySQL statement splitting', () => {
  it('splits on ; outside quotes, backticks and comments', () => {
    const src = "SELECT 'a;b', \"c;d\", `e;f`; # x;\nSELECT 2 -- y;\n; SELECT 'it\\'s;' ";
    expect(splitStatements(src, 'mysql').map((s) => s.text)).toEqual(["SELECT 'a;b', \"c;d\", `e;f`", 'SELECT 2', "SELECT 'it\\'s;'"]);
  });

  it('keeps "--" without space and executable comments', () => {
    expect(splitStatements('SELECT 1--2; /*!40101 SET x=1 */;', 'mysql').map((s) => s.text)).toEqual(['SELECT 1--2', '/*!40101 SET x=1 */']);
  });

  it('follows DELIMITER, and wraps such a statement to run it alone', () => {
    const src = 'DELIMITER $$\nCREATE PROCEDURE p() BEGIN SELECT 1; SELECT 2; END$$\nDELIMITER ;\nSELECT 3;';
    const st = splitStatements(src, 'mysql');
    expect(st.map((s) => s.text)).toEqual(['CREATE PROCEDURE p() BEGIN SELECT 1; SELECT 2; END', 'SELECT 3']);
    expect(st[0].delimiter).toBe('$$');
    expect(src.slice(st[0].from, st[0].to)).toBe(st[0].text);
    const w = withDelimiter(st[0]);
    expect(w.text).toBe('DELIMITER $$\nCREATE PROCEDURE p() BEGIN SELECT 1; SELECT 2; END$$\nDELIMITER ;');
    expect(w.text.slice(w.prefix)).toMatch(/^CREATE PROCEDURE/);
    expect(withDelimiter(st[1])).toEqual({ text: 'SELECT 3', prefix: 0 });
  });

  it('keeps the PostgreSQL rules by default (dollar quotes, nested comments)', () => {
    expect(splitStatements('SELECT $$a;b$$; SELECT `x;y`').map((s) => s.text)).toEqual(['SELECT $$a;b$$', 'SELECT `x', 'y`']);
  });
});

describe('dialect helpers', () => {
  it('quotes identifiers', () => {
    expect(quoteIdentFor('mysql', 'order')).toBe('`order`');
    expect(quoteIdentFor('mysql', 'a`b')).toBe('`a``b`');
    expect(quoteIdentFor('postgres', 'order')).toBe('"order"');
    expect(quoteIdentFor('postgres', 'orders')).toBe('orders');
    expect(qualifiedFor('mysql', 'shop', 'orders')).toBe('`shop`.`orders`');
  });

  it('names the server and its client', () => {
    expect(serverLabel('mysql', '8.0.36')).toBe('MySQL');
    expect(serverLabel('mysql', '10.11.6-MariaDB-0+deb12u1')).toBe('MariaDB');
    expect(serverLabel('postgres', '17.2')).toBe('PostgreSQL');
    expect(shortVersion('10.11.6-MariaDB-0+deb12u1')).toBe('10.11.6');
    expect(cliName('mysql')).toBe('mysql');
  });

  it('targets the MySQL DDL of routines, indexes and accounts', () => {
    const routine = { name: 'p', kind: 'procedure', arguments: 'IN x int' } as Routine;
    const r = ddlTarget({ id: 'r', parent: null, label: 'p', kind: 'routine', db: 'shop', schema: 'shop', data: routine }, 'mysql');
    expect(r).toEqual({ db: 'shop', kind: 'procedure', schema: 'shop', name: 'p(IN x int)' });
    const index = { name: 'idx' } as Index;
    const i = ddlTarget({ id: 'i', parent: null, label: 'idx', kind: 'index', db: 'shop', schema: 'shop', table: 'orders', data: index }, 'mysql');
    expect(i?.name).toBe('orders.idx');
    const account = { name: 'app', host: '%' } as Role;
    expect(ddlTarget({ id: 'a', parent: null, label: 'app@%', kind: 'role', data: account }, 'mysql')?.name).toBe('app@%');
    // PostgreSQL unchanged.
    expect(ddlTarget({ id: 'i', parent: null, label: 'idx', kind: 'index', db: 'd', schema: 's', table: 't', data: index })?.name).toBe('idx');
  });
});
