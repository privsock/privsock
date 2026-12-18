// Context menus and administration actions of the database explorer.
import {
  Copy,
  Eraser,
  FileCode,
  Hash,
  MessageSquare,
  Pencil,
  Plus,
  RefreshCw,
  SquareTerminal,
  Table2,
  TableProperties,
  Terminal,
  Trash2,
  UserCog,
} from 'lucide-react';
import { api } from '../api';
import type { MenuItem } from '../components/ContextMenu';
import { t } from '../i18n';
import { deleteShortcut, shortcutLabel } from '../shortcuts';
import type { AdminRequest } from './AdminDialogs';
import { Operation, RelationKind, roleKey } from './dbapi';
import { cliName, Dialect } from './dialect';
import type { ExplorerProps } from './Explorer';
import { DATABASES_ID, hasData, hasDetails, isTableKind, ROLES_ID, ROOT_ID, routineSignature, schemasId, TreeNode } from './explorer-model';

export type RelationNode = Extract<TreeNode, { kind: 'relation' }>;

/** What the menus need from the explorer. */
export interface ExplorerActions {
  dialect: Dialect;
  my: boolean;
  ora: boolean;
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

export function dropRequest(a: ExplorerActions, n: TreeNode): (() => void) | null {
  const { my, ora, qualified, objectsNodeId, serverDb, admin } = a;
  switch (n.kind) {
    case 'database':
      if (ora) return null; // the service itself
      return () =>
        admin(
          { kind: 'drop', db: serverDb(n.db), op: { kind: 'drop_database', name: n.db }, title: t('db.drop_database'), message: t('db.database_and_all_data', { name: n.db }), force: !my },
          DATABASES_ID,
        );
    case 'schema':
      return () =>
        admin(
          { kind: 'drop', db: n.db, op: { kind: 'drop_schema', database: n.db, name: n.schema }, title: t('db.drop_schema'), message: t('db.schema_will_dropped', { name: n.schema }), cascade: true },
          schemasId(n.db),
        );
    case 'relation': {
      const kinds: Record<RelationKind, Operation['kind']> = {
        table: 'drop_table',
        partitioned: 'drop_table',
        foreign: 'drop_table',
        view: 'drop_view',
        matview: 'drop_matview',
        sequence: 'drop_sequence',
      };
      return () =>
        admin(
          {
            kind: 'drop',
            db: n.db,
            op: { kind: kinds[n.data.kind], database: n.db, schema: n.schema, name: n.data.name },
            title: dropTitle(n.data.kind),
            message: t('db.will_permanently_deleted', { name: qualified(n.schema, n.data.name) }),
            cascade: !my,
          },
          n.parent || ROOT_ID,
        );
    }
    case 'routine':
      return () =>
        admin(
          {
            kind: 'drop',
            db: n.db,
            op: { kind: 'drop_function', database: n.db, schema: n.schema, name: routineSignature(n.data), target: n.data.kind },
            title: t('db.drop_function'),
            message: t('db.function_will_dropped', { name: routineSignature(n.data) }),
            cascade: !my,
          },
          objectsNodeId(n.db, n.schema),
        );
    case 'column':
      return () =>
        admin(
          {
            kind: 'drop',
            db: n.db,
            op: { kind: 'drop_column', database: n.db, schema: n.schema, name: n.table, column: n.data.name },
            title: t('db.drop_column'),
            message: t('db.column_and_data_will', { column: n.data.name, table: n.table }),
            cascade: !my,
          },
          n.id,
        );
    case 'index':
      return () =>
        admin(
          { kind: 'drop', db: n.db, op: { kind: 'drop_index', database: n.db, schema: n.schema, table: n.table, name: n.data.name }, title: t('db.drop_index'), message: t('db.index_will_dropped', { name: n.data.name }), cascade: !my },
          n.id,
        );
    case 'role':
      return () =>
        admin(
          { kind: 'drop', db: serverDb(), op: { kind: 'drop_role', name: roleKey(n.data), target: ora && n.data.isRole ? 'role' : undefined }, title: t('db.drop_role'), message: t('db.role_will_dropped_must', { name: roleKey(n.data) }) },
          ROLES_ID,
        );
    default:
      return null;
  }
}

export function renameRequest(a: ExplorerActions, n: TreeNode): (() => void) | null {
  const { my, ora, serverDb, renameFlow } = a;
  switch (n.kind) {
    case 'database':
      if (my || ora) return null; // no RENAME DATABASE in MySQL, Oracle: the service
      return () => renameFlow(t('db.rename_database'), n.db, (newName) => ({ db: serverDb(n.db), op: { kind: 'rename_database', name: n.db, newName } }), DATABASES_ID);
    case 'schema':
      if (ora) return null; // a user cannot be renamed
      return () => renameFlow(t('db.rename_schema'), n.schema, (newName) => ({ db: n.db, op: { kind: 'rename_schema', database: n.db, name: n.schema, newName } }), schemasId(n.db));
    case 'relation':
      return isTableKind(n.data.kind)
        ? () => renameFlow(t('db.rename_table'), n.data.name, (newName) => ({ db: n.db, op: { kind: 'rename_table', database: n.db, schema: n.schema, name: n.data.name, newName } }), n.parent || ROOT_ID)
        : null;
    case 'column':
      return () =>
        renameFlow(t('db.rename_column'), n.data.name, (newName) => ({ db: n.db, op: { kind: 'rename_column', database: n.db, schema: n.schema, name: n.table, column: n.data.name, newName } }), n.id);
    case 'role':
      if (ora) return null;
      return () => renameFlow(t('db.rename_role'), roleKey(n.data), (newName) => ({ db: serverDb(), op: { kind: 'rename_role', name: roleKey(n.data), newName } }), ROLES_ID);
    default:
      return null;
  }
}

/** Console opened by Mod+Enter and by the "New console" item of the node's menu. */
export function consoleFor(a: Pick<ExplorerActions, 'ora' | 'quoteIdent' | 'qualified' | 'serverDb' | 'selectSql' | 'sequenceSql'>, n: TreeNode): { db: string; sql?: string } {
  switch (n.kind) {
    case 'schema':
      return { db: n.db, sql: a.ora ? `ALTER SESSION SET CURRENT_SCHEMA = ${a.quoteIdent(n.schema)};\n\n` : `SET search_path TO ${a.quoteIdent(n.schema)};\n\n` };
    case 'relation':
      return { db: n.db, sql: n.data.kind === 'sequence' ? a.sequenceSql(n.schema, n.data.name, a.qualified(n.schema, n.data.name)) : a.selectSql(n.schema, n.data.name) };
    default:
      return { db: 'db' in n ? n.db : a.serverDb() };
  }
}

/** Text copied by Mod+C and by the "Copy … name" item of the node's menu. */
export function copyTextFor(a: Pick<ExplorerActions, 'quoteIdent' | 'qualified'>, n: TreeNode): string {
  switch (n.kind) {
    case 'relation':
      return a.qualified(n.schema, n.data.name);
    case 'type':
      return a.qualified(n.schema, n.name);
    case 'column':
      return a.quoteIdent(n.data.name);
    default:
      return n.label;
  }
}

const sep: MenuItem = { separator: true, label: '' };
const I = 15;

/** Context menu of a node (IntelliJ-like). */
export function menuFor(a: ExplorerActions, n: TreeNode): MenuItem[] {
  const { my, ora, dialect, quoteIdent, qualified, serverDb, admin, refreshNode, openDdl, relationNodeOf, columnsOf, props: p } = a;
  const newConsole = () => {
    const c = consoleFor(a, n);
    p.onOpenConsole(c.db, c.sql);
  };
  const copy = () => api.copy(copyTextFor(a, n));
  const refresh: MenuItem = { label: t('common.refresh'), icon: <RefreshCw size={I} />, shortcut: shortcutLabel('F5'), onClick: () => refreshNode(n.id) };
  const ddl: MenuItem = { label: t('db.ddl'), icon: <FileCode size={I} />, onClick: () => openDdl(n) };
  const drop = dropRequest(a, n);
  const dropItem: MenuItem[] = drop ? [{ label: t('common.delete_2'), icon: <Trash2 size={I} />, danger: true, shortcut: deleteShortcut(), onClick: drop }] : [];
  const rename = renameRequest(a, n);
  const renameItem: MenuItem[] = rename ? [{ label: t('common.rename'), icon: <Pencil size={I} />, shortcut: shortcutLabel('F2'), onClick: rename }] : [];
  switch (n.kind) {
    case 'server':
      return [
        { label: t('db.new_console'), icon: <SquareTerminal size={I} />, onClick: newConsole },
        ...(ora ? [] : [{ label: t('db.new_database_2'), icon: <Plus size={I} />, onClick: () => admin({ kind: 'create_database', db: serverDb() }, DATABASES_ID) }]),
        { label: my || ora ? t('db.new_account') : t('db.new_role_2'), icon: <Plus size={I} />, onClick: () => p.onOpenRole(null) },
        sep,
        refresh,
      ];
    case 'databases':
      if (ora) return [refresh];
      return [{ label: t('db.new_database_2'), icon: <Plus size={I} />, onClick: () => admin({ kind: 'create_database', db: serverDb() }, DATABASES_ID) }, sep, refresh];
    case 'database':
      if (my)
        return [
          { label: t('db.new_console'), icon: <SquareTerminal size={I} />, shortcut: shortcutLabel('Mod+Enter'), onClick: newConsole },
          { label: t('db.open_cli_here', { cli: cliName(dialect) }), icon: <Terminal size={I} />, onClick: () => p.onOpenPsql(n.db) },
          sep,
          { label: t('db.new_table_2'), icon: <Plus size={I} />, onClick: () => admin({ kind: 'create_table', db: n.db, schema: n.db }, n.id) },
          ddl,
          sep,
          ...dropItem,
          sep,
          refresh,
        ];
      if (ora)
        return [
          { label: t('db.new_console'), icon: <SquareTerminal size={I} />, shortcut: shortcutLabel('Mod+Enter'), onClick: newConsole },
          { label: t('db.open_cli_here', { cli: cliName(dialect) }), icon: <Terminal size={I} />, onClick: () => p.onOpenPsql(n.db) },
          sep,
          { label: t('db.new_account'), icon: <Plus size={I} />, onClick: () => p.onOpenRole(null) },
          sep,
          refresh,
        ];
      return [
        { label: t('db.new_console'), icon: <SquareTerminal size={I} />, shortcut: shortcutLabel('Mod+Enter'), onClick: newConsole },
        { label: t('db.open_cli_here', { cli: cliName(dialect) }), icon: <Terminal size={I} />, onClick: () => p.onOpenPsql(n.db) },
        sep,
        { label: t('db.new_schema_2'), icon: <Plus size={I} />, onClick: () => admin({ kind: 'create_schema', db: n.db }, schemasId(n.db)) },
        ...renameItem,
        {
          label: t('db.change_owner_2'),
          icon: <UserCog size={I} />,
          onClick: () =>
            admin({ kind: 'owner', db: serverDb(), op: { kind: 'alter_database_owner', name: n.db }, current: n.data.owner, objectLabel: t('db.database', { name: n.db }) }, DATABASES_ID),
        },
        {
          label: t('db.comment_2'),
          icon: <MessageSquare size={I} />,
          onClick: () =>
            admin({ kind: 'comment', db: n.db, op: { kind: 'comment', target: 'database', database: n.db, name: n.db }, current: n.data.comment, objectLabel: t('db.database', { name: n.db }) }, DATABASES_ID),
        },
        ddl,
        sep,
        ...dropItem,
        sep,
        refresh,
      ];
    case 'schemas':
      // Oracle: a schema is a user, created as an account.
      if (ora) return [{ label: t('db.new_account'), icon: <Plus size={I} />, onClick: () => p.onOpenRole(null) }, sep, refresh];
      return [{ label: t('db.new_schema_2'), icon: <Plus size={I} />, onClick: () => admin({ kind: 'create_schema', db: n.db }, n.id) }, sep, refresh];
    case 'schema':
      return [
        { label: t('db.new_table_2'), icon: <Plus size={I} />, onClick: () => admin({ kind: 'create_table', db: n.db, schema: n.schema }, n.id) },
        {
          label: t('db.new_console'),
          icon: <SquareTerminal size={I} />,
          shortcut: shortcutLabel('Mod+Enter'),
          onClick: newConsole,
        },
        sep,
        ...renameItem,
        ...(ora ? [] : [{
          label: t('db.comment_2'),
          icon: <MessageSquare size={I} />,
          onClick: () =>
            admin({ kind: 'comment', db: n.db, op: { kind: 'comment', target: 'schema', database: n.db, schema: n.schema, name: n.schema }, current: n.data.comment, objectLabel: t('db.schema', { name: n.schema }) }, schemasId(n.db)),
        }]),
        ddl,
        sep,
        ...dropItem,
        sep,
        refresh,
      ];
    case 'group': {
      const items: MenuItem[] = [];
      if (n.group === 'tables') items.push({ label: t('db.new_table_2'), icon: <Plus size={I} />, onClick: () => admin({ kind: 'create_table', db: n.db, schema: n.schema }, n.id) });
      if (n.table && n.group === 'columns' && n.relKind && isTableKind(n.relKind))
        items.push({ label: t('db.add_column_2'), icon: <Plus size={I} />, onClick: () => admin({ kind: 'add_column', db: n.db, schema: n.schema, table: n.table! }, n.id) });
      if (n.table && n.group === 'indexes') {
        const rel = relationNodeOf(n);
        if (rel) items.push({ label: t('db.create_index'), icon: <Plus size={I} />, onClick: async () => admin({ kind: 'create_index', db: n.db, schema: n.schema, table: n.table!, columns: await columnsOf(rel) }, n.id) });
      }
      if (items.length) items.push(sep);
      items.push(refresh);
      return items;
    }
    case 'relation': {
      const k = n.data.kind;
      const qn = qualified(n.schema, n.data.name);
      const items: MenuItem[] = [];
      if (hasData(k)) items.push({ label: t('db.open_data'), icon: <Table2 size={I} />, shortcut: shortcutLabel('F4'), onClick: () => p.onOpenData(n.db, n.schema, n.data.name, k) });
      if (hasDetails(k)) items.push({ label: t('db.properties'), icon: <TableProperties size={I} />, onClick: () => p.onOpenProperties(n.db, n.schema, n.data.name) });
      items.push(
        {
          label: hasData(k) ? t('db.new_console_with_select') : t('db.new_console'),
          icon: <SquareTerminal size={I} />,
          shortcut: shortcutLabel('Mod+Enter'),
          onClick: newConsole,
        },
        { label: t('db.copy_qualified_name'), icon: <Copy size={I} />, shortcut: shortcutLabel('Mod+C'), onClick: copy },
        ddl,
        sep,
      );
      if (isTableKind(k)) {
        items.push(...renameItem);
        items.push(
          { label: t('db.add_column_2'), icon: <Plus size={I} />, onClick: () => admin({ kind: 'add_column', db: n.db, schema: n.schema, table: n.data.name }, n.id) },
          { label: t('db.create_index'), icon: <Hash size={I} />, onClick: async () => admin({ kind: 'create_index', db: n.db, schema: n.schema, table: n.data.name, columns: await columnsOf(n) }, n.id) },
          {
            label: t('db.comment_2'),
            icon: <MessageSquare size={I} />,
            onClick: () =>
              admin(
                { kind: 'comment', db: n.db, op: { kind: 'comment', target: 'table', database: n.db, schema: n.schema, name: n.data.name }, current: n.data.comment, objectLabel: t('db.table_2', { name: qn }) },
                n.parent || ROOT_ID,
              ),
          },
          sep,
          {
            label: t('db.truncate_truncate'),
            icon: <Eraser size={I} />,
            danger: true,
            onClick: () =>
              admin(
                {
                  kind: 'drop',
                  db: n.db,
                  op: { kind: 'truncate_table', database: n.db, schema: n.schema, name: n.data.name },
                  title: t('db.truncate_table'),
                  message: t('db.all_rows_will_permanently', { name: qn }),
                  cascade: !my,
                  confirmLabel: t('db.truncate'),
                },
                n.parent || ROOT_ID,
              ),
          },
        );
      }
      if (k === 'matview')
        items.push({
          label: t('db.refresh_materialized_view_2'),
          icon: <RefreshCw size={I} />,
          onClick: () => admin({ kind: 'preview', db: n.db, op: { kind: 'refresh_matview', database: n.db, schema: n.schema, name: n.data.name }, title: t('db.refresh_materialized_view') }, n.parent || ROOT_ID),
        });
      items.push(...dropItem);
      if (hasDetails(k)) items.push(sep, refresh);
      return items;
    }
    case 'column': {
      const editable = isTableKind(n.relKind);
      const items: MenuItem[] = [
        { label: t('db.copy_name'), icon: <Copy size={I} />, shortcut: shortcutLabel('Mod+C'), onClick: copy },
        { label: t('db.table_properties'), icon: <TableProperties size={I} />, onClick: () => p.onOpenProperties(n.db, n.schema, n.table) },
      ];
      if (editable)
        items.push(
          sep,
          ...renameItem,
          { label: t('db.modify_type_null_default'), icon: <Pencil size={I} />, onClick: () => admin({ kind: 'alter_column', db: n.db, schema: n.schema, table: n.table, column: n.data }, n.id) },
          {
            label: t('db.comment_2'),
            icon: <MessageSquare size={I} />,
            onClick: () =>
              admin(
                { kind: 'comment', db: n.db, op: { kind: 'comment', target: 'column', database: n.db, schema: n.schema, name: n.table, column: n.data.name }, current: n.data.comment, objectLabel: t('db.column_2', { name: n.data.name }) },
                n.id,
              ),
          },
          sep,
          ...dropItem,
        );
      items.push(sep, refresh);
      return items;
    }
    case 'index':
      return [ddl, { label: t('db.copy_name'), icon: <Copy size={I} />, onClick: () => api.copy(n.data.name) }, sep, ...dropItem, sep, refresh];
    case 'constraint':
    case 'trigger':
      return [
        { label: t('db.copy_definition'), icon: <Copy size={I} />, onClick: () => api.copy(n.data.definition) },
        { label: t('db.table_properties'), icon: <TableProperties size={I} />, onClick: () => p.onOpenProperties(n.db, n.schema, n.table) },
        sep,
        refresh,
      ];
    case 'routine':
      return [
        ddl,
        { label: t('db.copy_signature'), icon: <Copy size={I} />, onClick: () => api.copy(my || ora ? qualified(n.schema, n.data.name) : `${quoteIdent(n.schema)}.${routineSignature(n.data)}`) },
        sep,
        ...dropItem,
        sep,
        refresh,
      ];
    case 'type':
      return [{ label: t('db.copy_name'), icon: <Copy size={I} />, onClick: () => api.copy(qualified(n.schema, n.name)) }, sep, refresh];
    case 'roles':
      return [{ label: my || ora ? t('db.new_account') : t('db.new_role_2'), icon: <Plus size={I} />, onClick: () => p.onOpenRole(null) }, sep, refresh];
    case 'role':
      return [
        { label: t('common.edit_2'), icon: <UserCog size={I} />, shortcut: shortcutLabel('Enter'), onClick: () => p.onOpenRole(roleKey(n.data)) },
        ...renameItem,
        ddl,
        sep,
        ...dropItem,
        sep,
        refresh,
      ];
  }
}

function dropTitle(k: RelationKind): string {
  switch (k) {
    case 'view':
      return t('db.drop_view');
    case 'matview':
      return t('db.drop_materialized_view');
    case 'sequence':
      return t('db.drop_sequence');
    case 'foreign':
      return t('db.drop_foreign_table');
    default:
      return t('db.drop_table');
  }
}
