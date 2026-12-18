// SQL script helpers of the console: statement splitting (on ';' outside
// quotes, dollar-quotes, comments and parentheses, BEGIN ATOMIC bodies;
// MySQL: backticks, # comments, backslash escapes and the DELIMITER
// directive; Oracle: PL/SQL blocks ended by a "/" line, q'[...]' quotes) and
// error position mapping. The rules are the server's (internal/pg, mysql and
// oracle split.go): the cases of internal/*/testdata/split.json are checked
// on both sides.

export interface Statement {
  /** Offsets in the script: from the first significant character to the end
   *  of the statement (the ';' excluded). */
  from: number;
  to: number;
  text: string;
  /** MySQL: the statement ended with a DELIMITER other than ';' (a routine
   *  body with ';' inside); sent alone it must be wrapped (withDelimiter). */
  delimiter?: string;
}

/** MySQL statement of a DELIMITER block, ready to be sent alone: the server
 *  side splits on ';' otherwise. Returns the text and the length of the
 *  prefix added before the statement. */
export function withDelimiter(st: Statement): { text: string; prefix: number } {
  if (!st.delimiter) return { text: st.text, prefix: 0 };
  const head = `DELIMITER ${st.delimiter}\n`;
  return { text: `${head}${st.text}${st.delimiter}\nDELIMITER ;`, prefix: head.length };
}

const isSpace = (c: string) => c === ' ' || c === '\t' || c === '\n' || c === '\r' || c === '\f';
const identStart = /[A-Za-z_\u0080-￿]/;
const identChar = /[A-Za-z0-9_\u0080-￿]/;

/** CREATE [OR REPLACE] FUNCTION / PROCEDURE, from the first words of a
 *  statement (upper case): its BEGIN ATOMIC ... END body holds ';'. */
const isRoutineDef = (w: string[]) =>
  w.length >= 2 &&
  w[0] === 'CREATE' &&
  (w[1] === 'FUNCTION' || w[1] === 'PROCEDURE' || (w.length >= 4 && w[1] === 'OR' && w[2] === 'REPLACE' && (w[3] === 'FUNCTION' || w[3] === 'PROCEDURE')));

/** Splits a script into statements. Statements made only of comments or
 *  blanks are dropped. */
export function splitStatements(src: string, dialect: 'postgres' | 'mysql' | 'oracle' = 'postgres'): Statement[] {
  if (dialect === 'mysql') return splitMySQL(src);
  if (dialect === 'oracle') return splitOracle(src);
  const out: Statement[] = [];
  const n = src.length;
  let first = -1; // first significant (non blank, non comment) character
  let lastSig = -1; // end of the last significant character
  let parens = 0;
  let words: string[] = []; // first words of the statement, upper case
  let depth = 0; // BEGIN/CASE ... END nesting in CREATE FUNCTION/PROCEDURE
  let i = 0;

  const mark = (from: number, to: number) => {
    if (first < 0) first = from;
    lastSig = to;
  };
  const flush = () => {
    if (first >= 0) out.push({ from: first, to: lastSig, text: src.slice(first, lastSig) });
    first = -1;
    lastSig = -1;
    parens = 0;
    words = [];
    depth = 0;
  };

  while (i < n) {
    const c = src[i];
    const next = src[i + 1];
    if (isSpace(c)) {
      i++;
    } else if (c === '-' && next === '-') {
      const e = src.indexOf('\n', i);
      i = e < 0 ? n : e + 1;
    } else if (c === '/' && next === '*') {
      // Nested block comments, as in PostgreSQL.
      let depth = 1;
      let j = i + 2;
      while (j < n && depth > 0) {
        if (src[j] === '/' && src[j + 1] === '*') {
          depth++;
          j += 2;
        } else if (src[j] === '*' && src[j + 1] === '/') {
          depth--;
          j += 2;
        } else j++;
      }
      i = j;
    } else if (c === "'") {
      // E'...' strings accept backslash escapes.
      const escapes = i > 0 && (src[i - 1] === 'E' || src[i - 1] === 'e') && (i < 2 || !identChar.test(src[i - 2]));
      let j = i + 1;
      while (j < n) {
        if (escapes && src[j] === '\\') j += 2;
        else if (src[j] === "'") {
          if (src[j + 1] === "'") j += 2;
          else break;
        } else j++;
      }
      mark(i, Math.min(j + 1, n));
      i = j + 1;
    } else if (c === '"') {
      let j = i + 1;
      while (j < n) {
        if (src[j] === '"') {
          if (src[j + 1] === '"') j += 2;
          else break;
        } else j++;
      }
      mark(i, Math.min(j + 1, n));
      i = j + 1;
    } else if (c === '$') {
      const m = /^\$([A-Za-z_\u0080-￿][A-Za-z0-9_\u0080-￿]*)?\$/.exec(src.slice(i, i + 64));
      const prevIdent = i > 0 && identChar.test(src[i - 1]);
      if (m && !prevIdent) {
        const tag = m[0];
        const e = src.indexOf(tag, i + tag.length);
        const end = e < 0 ? n : e + tag.length;
        mark(i, end);
        i = end;
      } else {
        mark(i, i + 1);
        i++;
      }
    } else if (c === '(') {
      parens++;
      mark(i, i + 1);
      i++;
    } else if (c === ')') {
      if (parens > 0) parens--;
      mark(i, i + 1);
      i++;
    } else if (c === ';' && parens === 0 && depth === 0) {
      flush();
      i++;
    } else if (identStart.test(c)) {
      let j = i + 1;
      while (j < n && (identChar.test(src[j]) || src[j] === '$')) j++;
      const w = src.slice(i, j).toUpperCase();
      if (words.length < 4) words.push(w);
      if (isRoutineDef(words)) {
        if (w === 'BEGIN') depth++;
        else if (w === 'CASE' && depth > 0) depth++;
        else if (w === 'END' && depth > 0) depth--;
      }
      mark(i, j);
      i = j;
    } else {
      mark(i, i + 1);
      i++;
    }
  }
  flush();
  return out;
}

/** Statement under the cursor: the one containing pos, else the closest one
 *  before it (cursor after a ';'), else the next one. */
export function statementAt(stmts: Statement[], pos: number): Statement | null {
  if (!stmts.length) return null;
  let before: Statement | null = null;
  for (const s of stmts) {
    if (pos >= s.from && pos <= s.to + 1) return s;
    if (s.to < pos) before = s;
  }
  return before || stmts[0];
}

/** Converts a 1-based character (code point) position of PostgreSQL into a
 *  UTF-16 offset in text. */
export function charPosToOffset(text: string, pos: number): number {
  let count = 1;
  let off = 0;
  for (const ch of text) {
    if (count >= pos) return off;
    off += ch.length;
    count++;
  }
  return text.length;
}

/** Splits a MySQL script as the mysql client does: ';' (or the DELIMITER in
 *  force) outside '…', "…", `…` and comments (-- , #, /* *\/). */
function splitMySQL(src: string): Statement[] {
  const out: Statement[] = [];
  const n = src.length;
  let delim = ';';
  let first = -1;
  let lastSig = -1;
  let lineStart = true;
  let i = 0;
  const mark = (from: number, to: number) => {
    if (first < 0) first = from;
    lastSig = to;
  };
  const flush = () => {
    if (first >= 0) out.push({ from: first, to: lastSig, text: src.slice(first, lastSig), ...(delim !== ';' ? { delimiter: delim } : {}) });
    first = -1;
    lastSig = -1;
  };
  while (i < n) {
    const c = src[i];
    if (lineStart && first < 0) {
      const m = /^[ \t]*DELIMITER[ \t]+(\S+)[^\n]*/i.exec(src.slice(i, i + 200));
      if (m) {
        delim = m[1];
        i += m[0].length;
        continue;
      }
    }
    lineStart = c === '\n';
    if (isSpace(c)) {
      i++;
    } else if (c === '#' || (c === '-' && src[i + 1] === '-' && (i + 2 >= n || src.charCodeAt(i + 2) <= 32))) {
      // "--" then a blank or a control character (a newline too): a comment.
      const e = src.indexOf('\n', i);
      i = e < 0 ? n : e;
    } else if (c === '/' && src[i + 1] === '*') {
      const e = src.indexOf('*/', i + 2);
      const end = e < 0 ? n : e + 2;
      if (src[i + 2] === '!') mark(i, end); // executable comment: part of the statement
      i = end;
    } else if (c === "'" || c === '"' || c === '`') {
      let j = i + 1;
      while (j < n) {
        if (src[j] === '\\' && c !== '`') j += 2;
        else if (src[j] === c) {
          if (src[j + 1] === c) j += 2;
          else break;
        } else j++;
      }
      mark(i, Math.min(j + 1, n));
      i = j + 1;
    } else if (src.startsWith(delim, i)) {
      flush();
      i += delim.length;
    } else {
      mark(i, i + 1);
      i++;
    }
  }
  flush();
  return out;
}

// ------------------------------------------------------------------ Oracle

/** Statements that are PL/SQL (blocks, stored units): their inner ';' belong
 *  to them, they end with a line holding only "/" (or the end of the script). */
const PLSQL_START = /^(DECLARE|BEGIN|CREATE\s+(OR\s+REPLACE\s+)?((NON)?EDITIONABLE\s+)?(FUNCTION|PROCEDURE|PACKAGE|TRIGGER|TYPE|LIBRARY|JAVA))\b/i;
/** Queries declaring PL/SQL functions (WITH FUNCTION / PROCEDURE): their
 *  inner ';' belong to them, they end with a "/" line, a final ';' is left out
 *  (it is a SQL statement). */
const WITH_PLSQL = /^WITH\s+(FUNCTION|PROCEDURE)\b/i;
const oraIdent = /[A-Za-z0-9_$#]/;

/** Oracle script, split the way SQL*Plus does (same rules as the server side,
 *  internal/oracle/split.go): SQL statements end with ';' (left out) or a "/"
 *  line, PL/SQL blocks keep their final ';' and end with a "/" line. */
function splitOracle(src: string): Statement[] {
  const out: Statement[] = [];
  const n = src.length;
  let first = -1;
  let lastSig = -1;
  let plsql: boolean | null = null; // decided at the first significant character
  let withPlsql = false;
  let lastSemi = -1; // start of a final ';' of a WITH FUNCTION query

  const mark = (from: number, to: number) => {
    if (first < 0) {
      first = from;
      const head = src.slice(from, from + 80);
      plsql = PLSQL_START.test(head);
      withPlsql = WITH_PLSQL.test(head);
    }
    lastSig = to;
    lastSemi = -1;
  };
  const flush = () => {
    if (first >= 0) {
      let to = lastSig;
      if (withPlsql && lastSemi >= 0) {
        to = lastSemi;
        while (to > first && isSpace(src[to - 1])) to--;
      }
      out.push({ from: first, to, text: src.slice(first, to) });
    }
    first = -1;
    lastSig = -1;
    plsql = null;
    withPlsql = false;
    lastSemi = -1;
  };
  const slashLine = (i: number) => {
    if (i > 0 && src[i - 1] !== '\n') return -1;
    let j = i;
    while (j < n && (src[j] === ' ' || src[j] === '\t')) j++;
    if (src[j] !== '/') return -1;
    j++;
    while (j < n && (src[j] === ' ' || src[j] === '\t' || src[j] === '\r')) j++;
    return j >= n || src[j] === '\n' ? j : -1;
  };
  /** Index of the q of a q-quote starting at i (q'…' or nq'…'), else -1. */
  const qQuoteAt = (i: number) => {
    if (i > 0 && oraIdent.test(src[i - 1])) return -1;
    const q = src[i] === 'n' || src[i] === 'N' ? i + 1 : i;
    return (src[q] === 'q' || src[q] === 'Q') && src[q + 1] === "'" && q + 2 < n ? q : -1;
  };

  let i = 0;
  while (i < n) {
    const end = slashLine(i);
    if (end >= 0) {
      flush();
      i = end + 1;
      continue;
    }
    const c = src[i];
    const next = src[i + 1];
    if (isSpace(c)) {
      i++;
    } else if (c === '-' && next === '-') {
      const e = src.indexOf('\n', i);
      i = e < 0 ? n : e;
    } else if (c === '/' && next === '*') {
      const e = src.indexOf('*/', i + 2);
      i = e < 0 ? n : e + 2;
    } else if (qQuoteAt(i) >= 0) {
      // q'[...]', nq'[...]' (national): any delimiter, no doubled quotes.
      const q = qQuoteAt(i);
      const open = src[q + 2];
      const close = ({ '[': ']', '{': '}', '(': ')', '<': '>' } as Record<string, string>)[open] || open;
      const e = src.indexOf(close + "'", q + 3);
      const j = e < 0 ? n : e + 2;
      mark(i, j);
      i = j;
    } else if (c === "'" || c === '"') {
      let j = i + 1;
      while (j < n) {
        if (src[j] === c) {
          if (src[j + 1] === c) j += 2;
          else {
            j++;
            break;
          }
        } else j++;
      }
      mark(i, j);
      i = j;
    } else if (c === ';') {
      if (plsql) mark(i, i + 1);
      else if (withPlsql) {
        mark(i, i + 1);
        lastSemi = i;
      } else flush();
      i++;
    } else {
      let j = i + 1;
      if (oraIdent.test(c)) while (j < n && oraIdent.test(src[j])) j++;
      mark(i, j);
      i = j;
    }
  }
  flush();
  return out;
}
