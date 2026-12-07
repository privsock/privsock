// Text formats of grid selections and result sets: TSV (clipboard), CSV,
// JSON, INSERT statements; file download; JSON pretty-printing.
import { SaveTextFile } from '../../bindings/privsock/internal/app/app';
import { Cell, quoteIdent, ResultColumn } from './dbapi';

const isBool = (c: ResultColumn) => c.type === 'bool' || c.type === 'boolean';

function tsvField(v: Cell): string {
  if (v === null) return '';
  return /[\t\n\r"]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v;
}

function csvField(v: Cell): string {
  if (v === null) return '';
  return /[",;\n\r]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v;
}

export function toTSV(cols: ResultColumn[], rows: Cell[][], header = false): string {
  const lines = rows.map((r) => r.map(tsvField).join('\t'));
  if (header) lines.unshift(cols.map((c) => tsvField(c.name)).join('\t'));
  return lines.join('\n');
}

export function toCSV(cols: ResultColumn[], rows: Cell[][]): string {
  const lines = [cols.map((c) => csvField(c.name)).join(',')];
  for (const r of rows) lines.push(r.map(csvField).join(','));
  return lines.join('\r\n') + '\r\n';
}

function jsonValue(c: ResultColumn, v: Cell): unknown {
  if (v === null) return null;
  if (isBool(c)) return v === 't' || v === 'true';
  if (c.numeric) {
    const n = Number(v);
    if (Number.isFinite(n) && String(n) === v) return n;
    return v;
  }
  if (c.type === 'json' || c.type === 'jsonb') {
    try {
      return JSON.parse(v);
    } catch {
      return v;
    }
  }
  return v;
}

export function toJSON(cols: ResultColumn[], rows: Cell[][]): string {
  const objs = rows.map((r) => {
    const o: Record<string, unknown> = {};
    cols.forEach((c, i) => (o[c.name] = jsonValue(c, r[i])));
    return o;
  });
  return JSON.stringify(objs, null, 2);
}

/** SQL literal of a cell. */
export function sqlLiteral(c: ResultColumn | undefined, v: Cell): string {
  if (v === null) return 'NULL';
  if (c && isBool(c)) return v === 't' || v === 'true' ? 'true' : 'false';
  if (c?.numeric && /^-?\d+(\.\d+)?([eE][-+]?\d+)?$/.test(v)) return v;
  return `'${v.replace(/'/g, "''")}'`;
}

export function toInsert(table: string, cols: ResultColumn[], rows: Cell[][], quote: (name: string) => string = quoteIdent): string {
  const names = cols.map((c) => quote(c.name)).join(', ');
  return rows.map((r) => `INSERT INTO ${table} (${names}) VALUES (${r.map((v, i) => sqlLiteral(cols[i], v)).join(', ')});`).join('\n');
}

/**
 * Saves a text file where the user chooses (native dialog: the web view does
 * not handle browser downloads). Resolves with the path, "" when canceled.
 */
export function download(filename: string, content: string, _mime: string): Promise<string> {
  return SaveTextFile(filename, content);
}

/** Pretty-printed JSON when the value is a JSON object or array, else null. */
export function prettyJson(v: string): string | null {
  const s = v.trim();
  if (!(s.startsWith('{') || s.startsWith('['))) return null;
  try {
    return JSON.stringify(JSON.parse(s), null, 2);
  } catch {
    return null;
  }
}

/** Initial width of a column from its name, type and first values. */
export function columnWidth(c: ResultColumn, rows: Cell[][], index: number): number {
  let len = Math.max(c.name.length + 2, c.type.length * 0.85);
  const n = Math.min(rows.length, 80);
  for (let i = 0; i < n; i++) {
    const v = rows[i][index];
    const l = v === null ? 4 : Math.min(v.length, 60);
    if (l > len) len = l;
  }
  return Math.round(Math.min(380, Math.max(c.numeric ? 60 : 72, len * 7.4 + 22)));
}
