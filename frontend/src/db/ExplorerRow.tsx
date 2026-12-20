// Rows of the database explorer's tree: a node (chevron, icon, label with the
// filter highlighted, count, hint, spinner), a load error with Retry, "no items".
import { MouseEvent as ReactMouseEvent, ReactNode } from 'react';
import {
  AlertCircle,
  ChevronDown,
  ChevronRight,
  CircleCheck,
  Columns3,
  Database as DatabaseIcon,
  Eye,
  Folder,
  Hash,
  Key,
  KeyRound,
  Layers,
  Link2,
  ListOrdered,
  Loader2,
  Rows3,
  Server,
  Shapes,
  SquareFunction,
  Table2,
  TableProperties,
  User,
  Users,
  Zap,
} from 'lucide-react';
import { t } from '../i18n';
import { TreeNode } from './explorer-model';

/** The label with the filter text marked. */
function highlight(label: string, needle: string): ReactNode {
  if (!needle) return label;
  const i = label.toLowerCase().indexOf(needle);
  if (i < 0) return label;
  return (
    <>
      {label.slice(0, i)}
      <mark>{label.slice(i, i + needle.length)}</mark>
      {label.slice(i + needle.length)}
    </>
  );
}

export interface ExplorerRowProps {
  n: TreeNode;
  depth: number;
  open: boolean;
  selected: boolean;
  /** Number shown after the label. */
  count?: number;
  loading: boolean;
  /** Filter text, lower case ('' = none). */
  needle: string;
  onSelect: () => void;
  onToggle: () => void;
  onDefault: () => void;
  onMenu: (e: ReactMouseEvent) => void;
}

export function ExplorerRow({ n, depth, open, selected, count, loading, needle, onSelect, onToggle, onDefault, onMenu }: ExplorerRowProps) {
  return (
    <div
      data-row={n.id}
      role="treeitem"
      aria-level={depth + 1}
      aria-selected={selected}
      aria-expanded={n.leaf ? undefined : open}
      className={`db-row ${selected ? 'selected' : ''}`}
      style={{ paddingLeft: 4 + depth * 14 }}
      title={n.title || undefined}
      onMouseDown={onSelect}
      onDoubleClick={onDefault}
      onContextMenu={onMenu}
    >
      <span
        className="db-chevron"
        onMouseDown={(e) => {
          e.stopPropagation();
          onSelect();
          if (!n.leaf) onToggle();
        }}
        onDoubleClick={(e) => e.stopPropagation()}
      >
        {!n.leaf && (open ? <ChevronDown size={13} /> : <ChevronRight size={13} />)}
      </span>
      <NodeIcon n={n} />
      <span className="db-row-label">{highlight(n.label, needle)}</span>
      {count !== undefined && <span className="db-count">{count}</span>}
      {n.hint && <span className="db-row-hint">{n.hint}</span>}
      {loading && <Loader2 size={12} className="spin db-row-spin" />}
    </div>
  );
}

/** Load error of a node's children, with Retry. */
export function ErrorRow({ depth, message, onRetry }: { depth: number; message: string; onRetry: () => void }) {
  return (
    <div className="db-row db-row-error" style={{ paddingLeft: 8 + depth * 14 }} title={message}>
      <AlertCircle size={13} />
      <span className="db-row-label">{message}</span>
      <button className="btn small ghost" onClick={onRetry}>{t('common.retry')}</button>
    </div>
  );
}

/** A loaded node without children. */
export function EmptyRow({ depth }: { depth: number }) {
  return (
    <div className="db-row db-row-empty" style={{ paddingLeft: 8 + depth * 14 + 18 }}>
      {t('db.no_items')}
    </div>
  );
}

function NodeIcon({ n }: { n: TreeNode }) {
  const s = 14;
  switch (n.kind) {
    case 'server':
      return <Server size={s} className="db-ico db-ico-server" />;
    case 'databases':
    case 'schemas':
      return <Folder size={s} className="db-ico db-ico-folder" />;
    case 'database':
      return <DatabaseIcon size={s} className={`db-ico db-ico-db ${n.data.allowConn ? '' : 'off'}`} />;
    case 'schema':
      return <Layers size={s} className={`db-ico db-ico-schema ${n.data.system ? 'off' : ''}`} />;
    case 'group':
      return <Folder size={s} className="db-ico db-ico-folder" />;
    case 'relation':
      switch (n.data.kind) {
        case 'view':
          return <Eye size={s} className="db-ico db-ico-view" />;
        case 'matview':
          return <Rows3 size={s} className="db-ico db-ico-matview" />;
        case 'sequence':
          return <ListOrdered size={s} className="db-ico db-ico-seq" />;
        case 'partitioned':
          return <TableProperties size={s} className="db-ico db-ico-table" />;
        case 'foreign':
          return <Table2 size={s} className="db-ico db-ico-table off" />;
        default:
          return <Table2 size={s} className="db-ico db-ico-table" />;
      }
    case 'routine':
      return <SquareFunction size={s} className="db-ico db-ico-func" />;
    case 'type':
      return <Shapes size={s} className="db-ico db-ico-type" />;
    case 'column':
      if (n.pk) return <KeyRound size={s} className="db-ico db-ico-pk" />;
      if (n.fk) return <Link2 size={s} className="db-ico db-ico-fk" />;
      return <Columns3 size={s} className={`db-ico db-ico-col ${n.data.nullable ? 'nullable' : ''}`} />;
    case 'constraint':
      switch (n.data.kind) {
        case 'primary':
          return <KeyRound size={s} className="db-ico db-ico-pk" />;
        case 'foreign':
          return <Link2 size={s} className="db-ico db-ico-fk" />;
        case 'check':
          return <CircleCheck size={s} className="db-ico db-ico-check" />;
        default:
          return <Key size={s} className="db-ico db-ico-uq" />;
      }
    case 'index':
      return <Hash size={s} className="db-ico db-ico-index" />;
    case 'trigger':
      return <Zap size={s} className={`db-ico db-ico-trigger ${n.data.enabled ? '' : 'off'}`} />;
    case 'roles':
      return <Users size={s} className="db-ico db-ico-folder" />;
    case 'role':
      return n.data.login ? <User size={s} className={`db-ico db-ico-role ${n.data.system ? 'off' : ''}`} /> : <Users size={s} className={`db-ico db-ico-group ${n.data.system ? 'off' : ''}`} />;
  }
}
