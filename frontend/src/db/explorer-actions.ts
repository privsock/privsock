// What the explorer's menus and keyboard act with: the dialect's quoting, where
// server-level statements run, the administration dialogs, the console SQL.
import type { Ask } from '../components/Ask';
import { t } from '../i18n';
import type { AdminRequest } from './AdminDialogs';
import { dbapi, Operation, ServerInfo, TableDetails } from './dbapi';
import { capsOf, Dialect, DialectCaps, qualifiedFor, quoteIdentFor } from './dialect';
import type { ExplorerProps } from './Explorer';
import { DATABASES_ID, databaseId, ddlTarget, list, schemaId, Tree, TreeNode } from './explorer-model';

export type RelationNode = Extract<TreeNode, { kind: 'relation' }>;

/** What the menus need from the explorer. */
export interface ExplorerActions {
  dialect: Dialect;
  caps: DialectCaps;
  quoteIdent: (name: string) => string;
  qualified: (schema: string, name: string) => string;
  /** Node holding the objects of a schema (MySQL: the database itself). */
  objectsNodeId: (db: string, schema: string) => string;
  /** Database where server-level statements run (not the one being dropped). */
  serverDb: (exclude?: string) => string;
  /** Opens an administration dialog; the given nodes are refreshed after it. */
  admin: (req: AdminRequest, ...refresh: string[]) => void;
  renameFlow: (title: string, current: string, req: (newName: string) => { db: string; op: Operation }, refresh: string) => Promise<void>;
  refreshNode: (id: string) => void;
  openDdl: (n: TreeNode) => void;
  relationNodeOf: (n: TreeNode) => RelationNode | null;
  columnsOf: (n: RelationNode) => Promise<string[]>;
  selectSql: (schema: string, table: string) => string;
  sequenceSql: (schema: string, name: string, qn: string) => string;
  props: Pick<ExplorerProps, 'onOpenConsole' | 'onOpenPsql' | 'onOpenRole' | 'onOpenData' | 'onOpenProperties'>;
}

export interface ActionsContext {
  tabId: string;
  dialect: Dialect;
  server: ServerInfo | null;
  /** The tree as loaded when an action runs. */
  tree: () => Tree;
  /** Relation details already read (by node). */
  details: { current: Record<string, TableDetails> };
  ask: Pick<Ask, 'prompt'>;
  admin: ExplorerActions['admin'];
  refreshNode: (id: string) => void;
  props: ExplorerActions['props'] & Pick<ExplorerProps, 'onOpenDdl'>;
}

export function makeExplorerActions(c: ActionsContext): ExplorerActions {
  const { tabId, dialect, server, ask, admin, props: p } = c;
  const caps = capsOf(dialect);
  const quoteIdent = (name: string) => quoteIdentFor(dialect, name);
  const qualified = (schema: string, name: string) => qualifiedFor(dialect, schema, name);
  /** Node holding the objects of a schema (MySQL: the database itself). */
  const objectsNodeId = (db: string, schema: string) => (caps.schemas ? schemaId(db, schema) : databaseId(db));

  /** Database where server-level statements run (not the one being dropped). */
  const serverDb = (exclude?: string) => {
    // MySQL: server-level statements need no database.
    if (dialect === 'mysql') return server?.defaultDatabase && server.defaultDatabase !== exclude ? server.defaultDatabase : '';
    // Oracle: the only database, the service.
    if (dialect === 'oracle') return server?.defaultDatabase || '';
    const def = server?.defaultDatabase || 'postgres';
    if (def !== exclude) return def;
    const tree = c.tree();
    const other = (tree.children[DATABASES_ID] || []).map((id) => tree.nodes[id]).find((n) => n?.kind === 'database' && n.db !== exclude);
    return other && other.kind === 'database' ? other.db : 'postgres';
  };

  const renameFlow = async (title: string, current: string, req: (newName: string) => { db: string; op: Operation }, refresh: string) => {
    const name = await ask.prompt({ title, label: t('common.new_name'), initial: current, confirmLabel: t('db.sql_preview') });
    if (!name || name === current) return;
    const r = req(name);
    admin({ kind: 'preview', db: r.db, op: r.op, title }, refresh);
  };

  const columnsOf = async (n: RelationNode): Promise<string[]> => {
    const d = c.details.current[n.id] || (await dbapi.tableDetails(tabId, n.db, n.schema, n.data.name));
    c.details.current[n.id] = d;
    return list(d.columns).map((col) => col.name);
  };

  const relationNodeOf = (n: TreeNode): RelationNode | null => {
    const nodes = c.tree().nodes;
    let cur: TreeNode | undefined = n;
    while (cur && cur.kind !== 'relation') cur = cur.parent ? nodes[cur.parent] : undefined;
    return cur && cur.kind === 'relation' ? cur : null;
  };

  const openDdl = (n: TreeNode) => {
    const d = ddlTarget(n, dialect);
    if (d) p.onOpenDdl({ ...d, db: d.db || serverDb() });
  };

  const selectSql = (schema: string, table: string) => `SELECT *\nFROM ${qualified(schema, table)};`;
  const sequenceSql = (schema: string, name: string, qn: string) =>
    dialect === 'oracle'
      ? `SELECT last_number, increment_by, cache_size\nFROM all_sequences\nWHERE sequence_owner = '${schema.replace(/'/g, "''")}' AND sequence_name = '${name.replace(/'/g, "''")}';`
      : `SELECT last_value, is_called\nFROM ${qn};`;

  return {
    dialect,
    caps,
    quoteIdent,
    qualified,
    objectsNodeId,
    serverDb,
    admin,
    renameFlow,
    refreshNode: c.refreshNode,
    openDdl,
    relationNodeOf,
    columnsOf,
    selectSql,
    sequenceSql,
    props: p,
  };
}
