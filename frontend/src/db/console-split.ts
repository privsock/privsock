// SQL script helpers of the console: statement splitting (on ';' outside
// quotes, dollar-quotes and comments) and error position mapping.

export interface Statement {
  /** Offsets in the script: from the first significant character to the end
   *  of the statement (the ';' excluded). */
  from: number;
  to: number;
  text: string;
}

const isSpace = (c: string) => c === ' ' || c === '\t' || c === '\n' || c === '\r' || c === '\f';
const identStart = /[A-Za-z_\u0080-￿]/;
const identChar = /[A-Za-z0-9_\u0080-￿]/;

/** Splits a script into statements. Statements made only of comments or
 *  blanks are dropped. BEGIN ... END blocks of SQL-standard function bodies
 *  are not detected (use dollar quotes). */
export function splitStatements(src: string): Statement[] {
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
