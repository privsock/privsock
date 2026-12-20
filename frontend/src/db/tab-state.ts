// Snapshot of a database tab's interface, to move it between windows
// (detached window, main window again) on the same engine tab: the backend
// keeps the connections (consoles by ID, with their transactions), the
// snapshot carries what lives in React. Plain JSON, kept in memory by the
// backend (DBTabStateSet / DBTabStateGet) while it moves.
import type { DdlTarget, ExplorerState } from './Explorer';
import type { QueryResult, RelationKind } from './dbapi';
import { capsOf, Dialect } from './dialect';

export type TxStatus = QueryResult['txStatus'];

export type InnerTab =
  | {
      id: string;
      kind: 'console';
      consoleId: string;
      n: number;
      db: string;
      /** Text of the editor when it opens (generated SQL, or the text it had in the other window). */
      initialSql?: string;
      /** Transaction mode and state of its connection (restored with the console). */
      autoCommit?: boolean;
      txStatus?: TxStatus;
    }
  | { id: string; kind: 'data'; db: string; schema: string; table: string; relKind: RelationKind }
  | { id: string; kind: 'ddl'; target: DdlTarget }
  | { id: string; kind: 'props'; db: string; schema: string; table: string }
  | { id: string; kind: 'role'; role: string | null };

/** Hint of a data tab: its database, and its schema unless the default one (MySQL has no schema level). */
export const dataTabHint = (d: Dialect, db: string, schema: string) => (!capsOf(d).schemas || schema === 'public' ? db : `${db}.${schema}`);

/** What a console reports for a snapshot. */
export interface ConsoleState {
  sql: string;
  autoCommit: boolean;
  txStatus: TxStatus;
  running: boolean;
}

export interface DbTabSnapshot {
  v: 1;
  connectionId: string;
  tabs: InnerTab[];
  current: string | null;
  selectedDb: string | null;
  consoleCount: number;
  width: number;
  explorer?: ExplorerState;
  /** The detached window asked to disconnect: the main window does it once the tab is back. */
  disconnect?: boolean;
}

const KINDS = ['console', 'data', 'ddl', 'props', 'role'];
const TX: TxStatus[] = ['idle', 'transaction', 'failed', ''];

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const str = (v: unknown) => (typeof v === 'string' ? v : '');

/** Reads a snapshot defensively (null when missing or not one). */
export function parseSnapshot(json: string): DbTabSnapshot | null {
  if (!json) return null;
  let raw: unknown;
  try {
    raw = JSON.parse(json);
  } catch {
    return null;
  }
  if (!isObj(raw) || raw.v !== 1 || !Array.isArray(raw.tabs)) return null;
  const tabs = raw.tabs.filter((x): x is InnerTab => isObj(x) && typeof x.id === 'string' && KINDS.includes(str(x.kind))).map((x) => {
    if (x.kind !== 'console') return x;
    return { ...x, consoleId: str(x.consoleId), db: str(x.db), autoCommit: x.autoCommit !== false, txStatus: TX.find((s) => s === x.txStatus) ?? '' };
  });
  const ex = raw.explorer;
  return {
    v: 1,
    connectionId: str(raw.connectionId),
    tabs: tabs.filter((x) => x.kind !== 'console' || x.consoleId),
    current: typeof raw.current === 'string' ? raw.current : null,
    selectedDb: typeof raw.selectedDb === 'string' ? raw.selectedDb : null,
    consoleCount: typeof raw.consoleCount === 'number' ? raw.consoleCount : 0,
    width: typeof raw.width === 'number' && raw.width > 0 ? raw.width : 300,
    explorer: isObj(ex) && Array.isArray(ex.expanded)
      ? {
          expanded: ex.expanded.filter((x): x is string => typeof x === 'string'),
          selected: typeof ex.selected === 'string' ? ex.selected : null,
          filter: str(ex.filter),
          showSystemSchemas: ex.showSystemSchemas === true,
          showSystemRoles: ex.showSystemRoles === true,
        }
      : undefined,
    disconnect: raw.disconnect === true,
  };
}

/** Consoles handed to another window: their connection must stay open when this window's console goes away. */
export const handedOff = new Set<string>();

/** Consoles of a snapshot with their transaction state cleared (their connections were closed). */
export const withoutTransactions = (tabs: InnerTab[]): InnerTab[] =>
  tabs.map((x) => (x.kind === 'console' ? { ...x, autoCommit: true, txStatus: '' } : x));
