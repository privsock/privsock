// SQL script helpers of the console: statement splitting (on ';' outside
// quotes, dollar-quotes and comments; MySQL: backticks, # comments, backslash
// escapes and the DELIMITER directive) and error position mapping.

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

/** Splits a script into statements. Statements made only of comments or
 *  blanks are dropped. BEGIN ... END blocks of SQL-standard function bodies
 *  are not detected (use dollar quotes). */
export function splitStatements(src: string, dialect: 'postgres' | 'mysql' = 'postgres'): Statement[] {
  if (dialect === 'mysql') return splitMySQL(src);
  const out: Statement[] = [];
  const n = src.length;
  let first = -1; // first significant (non blank, non comment) character
  let lastSig = -1; // end of the last significant character
  let parens = 0;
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
    } else if (c === ';' && parens === 0) {
      flush();
      i++;
    } else if (identStart.test(c)) {
      let j = i + 1;
      while (j < n && identChar.test(src[j])) j++;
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
    } else if (c === '#' || (c === '-' && src[i + 1] === '-' && (i + 2 >= n || isSpace(src[i + 2])))) {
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
