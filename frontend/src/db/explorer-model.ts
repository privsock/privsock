// Shared helpers of the database tab: formatting, errors, tree node model.
import { locale, t } from '../i18n';
import type { Column, Constraint, Database, Index, QueryError, QueryResult, Relation, RelationKind, Role, Routine, Schema, Trigger } from './dbapi';

/** Size in bytes with French units (o, Ko, Mo…); '' when unknown. */
export function formatSize(bytes: number): string {
  if (bytes == null || bytes < 0) return '';
  const units = [t('o'), t('Ko'), t('Mo'), t('Go'), t('To')];
  let v = bytes;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  const n = v.toLocaleString(locale(), { maximumFractionDigits: i === 0 || v >= 100 ? 0 : 1 });
  return `${n} ${units[i]}`;
}

/** Row estimate ("~1 200 lignes"); '' when unknown. */
export function formatRows(n: number): string {
  if (n == null || n < 0) return '';
  return t('~{count} lignes', { count: Math.round(n).toLocaleString(locale()) });
}

/** Text of a PostgreSQL error with its detail and hint. */
export function queryErrorText(e: QueryError): string {
  const parts = [e.message];
  if (e.detail) parts.push(t('Détail : {text}', { text: e.detail }));
  if (e.hint) parts.push(t('Conseil : {text}', { text: e.hint }));
  return parts.join('\n');
}

export const isQueryFailure = (r: QueryResult | null | undefined): r is QueryResult & { error: QueryError } => !!r?.error;

export const list = <T,>(v: T[] | null | undefined): T[] => v || [];

/** Relation kinds shown with a data editor. */
export const hasData = (k: RelationKind) => k !== 'sequence';

/** Relation kinds with columns, keys… (expandable in the tree). */
export const hasDetails = (k: RelationKind) => k === 'table' || k === 'partitioned' || k === 'foreign' || k === 'view' || k === 'matview';

export const isTableKind = (k: RelationKind) => k === 'table' || k === 'partitioned' || k === 'foreign';

// ---------------------------------------------------------------- tree nodes

export type GroupKind =
  | 'tables'
  | 'views'
  | 'matviews'
  | 'sequences'
  | 'functions'
  | 'types'
  | 'columns'
  | 'keys'
  | 'indexes'
  | 'fks'
  | 'triggers';

interface Base {
  id: string;
  parent: string | null;
  label: string;
  hint?: string;
  title?: string;
  /** Number shown after the label (groups). */
  count?: number;
  leaf?: boolean;
}

export type TreeNode =
  | (Base & { kind: 'server' })
  | (Base & { kind: 'databases' })
  | (Base & { kind: 'database'; db: string; data: Database })
  | (Base & { kind: 'schemas'; db: string })
  | (Base & { kind: 'schema'; db: string; schema: string; data: Schema })
  | (Base & { kind: 'group'; group: GroupKind; db: string; schema: string; table?: string; relKind?: RelationKind })
  | (Base & { kind: 'relation'; db: string; schema: string; data: Relation })
  | (Base & { kind: 'routine'; db: string; schema: string; data: Routine })
  | (Base & { kind: 'type'; db: string; schema: string; name: string })
  | (Base & { kind: 'column'; db: string; schema: string; table: string; relKind: RelationKind; data: Column; pk: boolean; fk: boolean })
  | (Base & { kind: 'constraint'; db: string; schema: string; table: string; data: Constraint })
  | (Base & { kind: 'index'; db: string; schema: string; table: string; data: Index })
  | (Base & { kind: 'trigger'; db: string; schema: string; table: string; data: Trigger })
  | (Base & { kind: 'roles' })
  | (Base & { kind: 'role'; data: Role });

export type NodeKind = TreeNode['kind'];

/** Node kinds whose children come from the server (refresh reloads them). */
export const loadable = (n: TreeNode) =>
  n.kind === 'server' ||
  n.kind === 'databases' ||
  n.kind === 'database' ||
  n.kind === 'schemas' ||
  n.kind === 'schema' ||
  n.kind === 'roles' ||
  (n.kind === 'relation' && hasDetails(n.data.kind));

const SEP = '\u0001';
export const childId = (parent: string, seg: string) => `${parent}${SEP}${seg}`;

export const ROOT_ID = 'server';
export const DATABASES_ID = childId(ROOT_ID, 'databases');
export const ROLES_ID = childId(ROOT_ID, 'roles');
export const databaseId = (db: string) => childId(DATABASES_ID, `db:${db}`);
export const schemasId = (db: string) => childId(databaseId(db), 'schemas');
export const schemaId = (db: string, schema: string) => childId(schemasId(db), `s:${schema}`);
export const groupId = (parent: string, g: GroupKind) => childId(parent, `g:${g}`);
export const relationId = (db: string, schema: string, rel: Relation) => {
  const g: GroupKind = groupOf(rel.kind);
  return childId(groupId(schemaId(db, schema), g), `r:${rel.name}`);
};

export function groupOf(k: RelationKind): GroupKind {
  switch (k) {
    case 'view':
      return 'views';
    case 'matview':
      return 'matviews';
    case 'sequence':
      return 'sequences';
    default:
      return 'tables';
  }
}

export function groupLabel(g: GroupKind): string {
  switch (g) {
    case 'tables':
      return t('Tables');
    case 'views':
      return t('Vues');
    case 'matviews':
      return t('Vues matérialisées');
    case 'sequences':
      return t('Séquences');
    case 'functions':
      return t('Fonctions');
    case 'types':
      return t('Types');
    case 'columns':
      return t('Colonnes');
    case 'keys':
      return t('Clés');
    case 'indexes':
      return t('Index');
    case 'fks':
      return t('Clés étrangères');
    case 'triggers':
      return t('Déclencheurs');
  }
}

export function relationKindLabel(k: RelationKind): string {
  switch (k) {
    case 'table':
      return t('Table');
    case 'partitioned':
      return t('Table partitionnée');
    case 'foreign':
      return t('Table étrangère');
    case 'view':
      return t('Vue');
    case 'matview':
      return t('Vue matérialisée');
    case 'sequence':
      return t('Séquence');
  }
}

export function constraintKindLabel(k: Constraint['kind']): string {
  switch (k) {
    case 'primary':
      return t('Clé primaire');
    case 'foreign':
      return t('Clé étrangère');
    case 'unique':
      return t('Unicité');
    case 'check':
      return t('Vérification');
    case 'exclusion':
      return t('Exclusion');
  }
}

/** Arguments of the DDL call for a node: [kind, schema, name], or null. */
export function ddlTarget(n: TreeNode): { db: string; kind: string; schema: string; name: string } | null {
  switch (n.kind) {
    case 'database':
      return { db: n.db, kind: 'database', schema: '', name: n.db };
    case 'schema':
      return { db: n.db, kind: 'schema', schema: n.schema, name: n.schema };
    case 'relation':
      return { db: n.db, kind: n.data.kind, schema: n.schema, name: n.data.name };
    case 'routine':
      return { db: n.db, kind: 'function', schema: n.schema, name: routineSignature(n.data) };
    case 'index':
      return { db: n.db, kind: 'index', schema: n.schema, name: n.data.name };
    case 'role':
      return { db: '', kind: 'role', schema: '', name: n.data.name };
    default:
      return null;
  }
}

export const routineSignature = (r: Routine) => `${r.name}(${r.arguments})`;

/** Common PostgreSQL types offered in the column forms. */
export const COMMON_TYPES = [
  'bigint',
  'bigserial',
  'boolean',
  'bytea',
  'char(1)',
  'cidr',
  'date',
  'double precision',
  'inet',
  'integer',
  'interval',
  'json',
  'jsonb',
  'macaddr',
  'money',
  'numeric',
  'numeric(10,2)',
  'real',
  'serial',
  'smallint',
  'smallserial',
  'text',
  'text[]',
  'integer[]',
  'time',
  'timestamp',
  'timestamp with time zone',
  'tsvector',
  'uuid',
  'varchar(255)',
  'xml',
];
