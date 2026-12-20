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
import { Operation, RelationKind, roleKey } from './dbapi';
import type { ExplorerActions } from './explorer-actions';
import { DATABASES_ID, hasData, hasDetails, isTableKind, ROLES_ID, ROOT_ID, routineSignature, schemasId, TreeNode } from './explorer-model';

export function dropRequest(a: ExplorerActions, n: TreeNode): (() => void) | null {
  const { caps, qualified, objectsNodeId, serverDb, admin } = a;
  switch (n.kind) {
    case 'database':
      if (!caps.databaseDdl) return null; // Oracle: the service itself
      return () =>
        admin(
          { kind: 'drop', db: serverDb(n.db), op: { kind: 'drop_database', name: n.db }, title: t('db.drop_database'), message: t('db.database_and_all_data', { name: n.db }), force: caps.cascade },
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
            cascade: caps.cascade,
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
            cascade: caps.cascade,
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
            cascade: caps.cascade,
          },
          n.id,
        );
    case 'index':
      return () =>
        admin(
          { kind: 'drop', db: n.db, op: { kind: 'drop_index', database: n.db, schema: n.schema, table: n.table, name: n.data.name }, title: t('db.drop_index'), message: t('db.index_will_dropped', { name: n.data.name }), cascade: caps.cascade },
          n.id,
        );
    case 'role':
      return () =>
        admin(
          { kind: 'drop', db: serverDb(), op: { kind: 'drop_role', name: roleKey(n.data), target: a.dialect === 'oracle' && n.data.isRole ? 'role' : undefined }, title: t('db.drop_role'), message: t('db.role_will_dropped_must', { name: roleKey(n.data) }) },
          ROLES_ID,
        );
    default:
      return null;
  }
}

export function renameRequest(a: ExplorerActions, n: TreeNode): (() => void) | null {
  const { caps, serverDb, renameFlow } = a;
  switch (n.kind) {
    case 'database':
      if (!caps.databaseAdmin) return null; // no RENAME DATABASE in MySQL, Oracle: the service
      return () => renameFlow(t('db.rename_database'), n.db, (newName) => ({ db: serverDb(n.db), op: { kind: 'rename_database', name: n.db, newName } }), DATABASES_ID);
    case 'schema':
      if (!caps.schemaAdmin) return null; // Oracle: a user cannot be renamed
      return () => renameFlow(t('db.rename_schema'), n.schema, (newName) => ({ db: n.db, op: { kind: 'rename_schema', database: n.db, name: n.schema, newName } }), schemasId(n.db));
    case 'relation':
      return isTableKind(n.data.kind)
        ? () => renameFlow(t('db.rename_table'), n.data.name, (newName) => ({ db: n.db, op: { kind: 'rename_table', database: n.db, schema: n.schema, name: n.data.name, newName } }), n.parent || ROOT_ID)
        : null;
    case 'column':
      return () =>
        renameFlow(t('db.rename_column'), n.data.name, (newName) => ({ db: n.db, op: { kind: 'rename_column', database: n.db, schema: n.schema, name: n.table, column: n.data.name, newName } }), n.id);
    case 'role':
      if (!caps.renameRole) return null;
      return () => renameFlow(t('db.rename_role'), roleKey(n.data), (newName) => ({ db: serverDb(), op: { kind: 'rename_role', name: roleKey(n.data), newName } }), ROLES_ID);
    default:
      return null;
  }
}

/** Console opened by Mod+Enter and by the "New console" item of the node's menu. */
export function consoleFor(a: Pick<ExplorerActions, 'dialect' | 'quoteIdent' | 'qualified' | 'serverDb' | 'selectSql' | 'sequenceSql'>, n: TreeNode): { db: string; sql?: string } {
  switch (n.kind) {
    case 'schema':
      return { db: n.db, sql: a.dialect === 'oracle' ? `ALTER SESSION SET CURRENT_SCHEMA = ${a.quoteIdent(n.schema)};\n\n` : `SET search_path TO ${a.quoteIdent(n.schema)};\n\n` };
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

/** The items given, without the conditions that were false. */
const menuItems = (...items: (MenuItem | false | null)[]): MenuItem[] => items.filter((x): x is MenuItem => !!x);

/** Context menu of a node (IntelliJ-like). */
export function menuFor(a: ExplorerActions, n: TreeNode): MenuItem[] {
  const { caps, quoteIdent, qualified, serverDb, admin, refreshNode, openDdl, relationNodeOf, columnsOf, props: p } = a;
  const newConsole = () => {
    const c = consoleFor(a, n);
    p.onOpenConsole(c.db, c.sql);
  };
  const copy = () => api.copy(copyTextFor(a, n));
  const refresh: MenuItem = { label: t('common.refresh'), icon: <RefreshCw size={I} />, shortcut: shortcutLabel('F5'), onClick: () => refreshNode(n.id) };
  const ddl: MenuItem = { label: t('db.ddl'), icon: <FileCode size={I} />, onClick: () => openDdl(n) };
  const drop = dropRequest(a, n);
  const dropItem = drop && { label: t('common.delete_2'), icon: <Trash2 size={I} />, danger: true, shortcut: deleteShortcut(), onClick: drop };
  const rename = renameRequest(a, n);
  const renameItem = rename && { label: t('common.rename'), icon: <Pencil size={I} />, shortcut: shortcutLabel('F2'), onClick: rename };
  const consoleItem = (label = t('db.new_console'), shortcut: string | undefined = shortcutLabel('Mod+Enter')): MenuItem => ({ label, icon: <SquareTerminal size={I} />, shortcut, onClick: newConsole });
  const cliItem = (db: string): MenuItem => ({ label: t('db.open_cli_here', { cli: caps.cli }), icon: <Terminal size={I} />, onClick: () => p.onOpenPsql(db) });
  const newRole: MenuItem = { label: caps.accounts ? t('db.new_account') : t('db.new_role_2'), icon: <Plus size={I} />, onClick: () => p.onOpenRole(null) };
  const newDatabase: MenuItem = { label: t('db.new_database_2'), icon: <Plus size={I} />, onClick: () => admin({ kind: 'create_database', db: serverDb() }, DATABASES_ID) };
  const newTable = (db: string, schema: string): MenuItem => ({ label: t('db.new_table_2'), icon: <Plus size={I} />, onClick: () => admin({ kind: 'create_table', db, schema }, n.id) });
  const newSchema = (db: string, refresh: string): MenuItem => ({ label: t('db.new_schema_2'), icon: <Plus size={I} />, onClick: () => admin({ kind: 'create_schema', db }, refresh) });
  const addColumn = (db: string, schema: string, table: string): MenuItem => ({ label: t('db.add_column_2'), icon: <Plus size={I} />, onClick: () => admin({ kind: 'add_column', db, schema, table }, n.id) });
  const commentItem = (db: string, op: Operation, current: string, objectLabel: string, refresh: string): MenuItem => ({
    label: t('db.comment_2'),
    icon: <MessageSquare size={I} />,
    onClick: () => admin({ kind: 'comment', db, op, current, objectLabel }, refresh),
  });
  const propertiesItem = (db: string, schema: string, table: string, label: string): MenuItem => ({ label, icon: <TableProperties size={I} />, onClick: () => p.onOpenProperties(db, schema, table) });
  switch (n.kind) {
    case 'server':
      return menuItems(consoleItem(t('db.new_console'), undefined), caps.databaseDdl && newDatabase, newRole, sep, refresh);
    case 'databases':
      if (!caps.databaseDdl) return [refresh];
      return [newDatabase, sep, refresh];
    case 'database':
      // MySQL: the objects sit directly under the database.
      if (!caps.schemas) return menuItems(consoleItem(), cliItem(n.db), sep, newTable(n.db, n.db), ddl, sep, dropItem, sep, refresh);
      // Oracle: the database is the service; its schemas are users, created as accounts.
      if (!caps.databaseDdl) return [consoleItem(), cliItem(n.db), sep, newRole, sep, refresh];
      return menuItems(
        consoleItem(),
        cliItem(n.db),
        sep,
        newSchema(n.db, schemasId(n.db)),
        renameItem,
        {
          label: t('db.change_owner_2'),
          icon: <UserCog size={I} />,
          onClick: () =>
            admin({ kind: 'owner', db: serverDb(), op: { kind: 'alter_database_owner', name: n.db }, current: n.data.owner, objectLabel: t('db.database', { name: n.db }) }, DATABASES_ID),
        },
        commentItem(n.db, { kind: 'comment', target: 'database', database: n.db, name: n.db }, n.data.comment, t('db.database', { name: n.db }), DATABASES_ID),
        ddl,
        sep,
        dropItem,
        sep,
        refresh,
      );
    case 'schemas':
      // Oracle: a schema is a user, created as an account.
      if (!caps.schemaAdmin) return [newRole, sep, refresh];
      return [newSchema(n.db, n.id), sep, refresh];
    case 'schema':
      return menuItems(
        newTable(n.db, n.schema),
        consoleItem(),
        sep,
        renameItem,
        caps.schemaAdmin &&
          commentItem(n.db, { kind: 'comment', target: 'schema', database: n.db, schema: n.schema, name: n.schema }, n.data.comment, t('db.schema', { name: n.schema }), schemasId(n.db)),
        ddl,
        sep,
        dropItem,
        sep,
        refresh,
      );
    case 'group': {
      const rel = n.table && n.group === 'indexes' ? relationNodeOf(n) : null;
      const items = menuItems(
        n.group === 'tables' && newTable(n.db, n.schema),
        !!n.table && n.group === 'columns' && !!n.relKind && isTableKind(n.relKind) && addColumn(n.db, n.schema, n.table),
        !!rel && { label: t('db.create_index'), icon: <Plus size={I} />, onClick: async () => admin({ kind: 'create_index', db: n.db, schema: n.schema, table: n.table!, columns: await columnsOf(rel) }, n.id) },
      );
      return [...items, ...menuItems(items.length > 0 && sep, refresh)];
    }
    case 'relation': {
      const k = n.data.kind;
      const qn = qualified(n.schema, n.data.name);
      const table = isTableKind(k);
      return menuItems(
        hasData(k) && { label: t('db.open_data'), icon: <Table2 size={I} />, shortcut: shortcutLabel('F4'), onClick: () => p.onOpenData(n.db, n.schema, n.data.name, k) },
        hasDetails(k) && propertiesItem(n.db, n.schema, n.data.name, t('db.properties')),
        consoleItem(hasData(k) ? t('db.new_console_with_select') : t('db.new_console')),
        { label: t('db.copy_qualified_name'), icon: <Copy size={I} />, shortcut: shortcutLabel('Mod+C'), onClick: copy },
        ddl,
        sep,
        table && renameItem,
        table && addColumn(n.db, n.schema, n.data.name),
        table && { label: t('db.create_index'), icon: <Hash size={I} />, onClick: async () => admin({ kind: 'create_index', db: n.db, schema: n.schema, table: n.data.name, columns: await columnsOf(n) }, n.id) },
        table &&
          commentItem(n.db, { kind: 'comment', target: 'table', database: n.db, schema: n.schema, name: n.data.name }, n.data.comment, t('db.table_2', { name: qn }), n.parent || ROOT_ID),
        table && sep,
        table && {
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
                cascade: caps.cascade,
                confirmLabel: t('db.truncate'),
              },
              n.parent || ROOT_ID,
            ),
        },
        k === 'matview' && {
          label: t('db.refresh_materialized_view_2'),
          icon: <RefreshCw size={I} />,
          onClick: () => admin({ kind: 'preview', db: n.db, op: { kind: 'refresh_matview', database: n.db, schema: n.schema, name: n.data.name }, title: t('db.refresh_materialized_view') }, n.parent || ROOT_ID),
        },
        dropItem,
        hasDetails(k) && sep,
        hasDetails(k) && refresh,
      );
    }
    case 'column': {
      const editable = isTableKind(n.relKind);
      return menuItems(
        { label: t('db.copy_name'), icon: <Copy size={I} />, shortcut: shortcutLabel('Mod+C'), onClick: copy },
        propertiesItem(n.db, n.schema, n.table, t('db.table_properties')),
        editable && sep,
        editable && renameItem,
        editable && { label: t('db.modify_type_null_default'), icon: <Pencil size={I} />, onClick: () => admin({ kind: 'alter_column', db: n.db, schema: n.schema, table: n.table, column: n.data }, n.id) },
        editable &&
          commentItem(
            n.db,
            { kind: 'comment', target: 'column', database: n.db, schema: n.schema, name: n.table, column: n.data.name },
            n.data.comment,
            t('db.column_2', { name: n.data.name }),
            n.id,
          ),
        editable && sep,
        editable && dropItem,
        sep,
        refresh,
      );
    }
    case 'index':
      return menuItems(ddl, { label: t('db.copy_name'), icon: <Copy size={I} />, onClick: () => api.copy(n.data.name) }, sep, dropItem, sep, refresh);
    case 'constraint':
    case 'trigger':
      return [
        { label: t('db.copy_definition'), icon: <Copy size={I} />, onClick: () => api.copy(n.data.definition) },
        propertiesItem(n.db, n.schema, n.table, t('db.table_properties')),
        sep,
        refresh,
      ];
    case 'routine':
      return menuItems(
        ddl,
        {
          label: t('db.copy_signature'),
          icon: <Copy size={I} />,
          onClick: () => api.copy(caps.routineSignatures ? `${quoteIdent(n.schema)}.${routineSignature(n.data)}` : qualified(n.schema, n.data.name)),
        },
        sep,
        dropItem,
        sep,
        refresh,
      );
    case 'type':
      return [{ label: t('db.copy_name'), icon: <Copy size={I} />, onClick: () => api.copy(qualified(n.schema, n.name)) }, sep, refresh];
    case 'roles':
      return [newRole, sep, refresh];
    case 'role':
      return menuItems(
        { label: t('common.edit_2'), icon: <UserCog size={I} />, shortcut: shortcutLabel('Enter'), onClick: () => p.onOpenRole(roleKey(n.data)) },
        renameItem,
        ddl,
        sep,
        dropItem,
        sep,
        refresh,
      );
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
