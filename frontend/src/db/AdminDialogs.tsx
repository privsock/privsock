// Administration dialogs of the database explorer: a form builds an
// Operation, the engine turns it into SQL, the user reviews the SQL and runs
// it (or opens it in a console), like IntelliJ's "Preview SQL".
import { ReactNode, useMemo, useState } from 'react';
import { t } from '../i18n';
import type { Column, Operation } from './dbapi';
import { CreateDatabaseForm, CreateSchemaForm } from './admin-forms/databases';
import { CreateIndexForm } from './admin-forms/indexes';
import { CommentForm, OwnerForm } from './admin-forms/meta';
import { ColumnForm, CreateTableForm } from './admin-forms/tables';
import { SqlPreview, SqlPreviewProps } from './SqlPreview';
import './explorer.css';

export { SqlPreview } from './SqlPreview';
export type { SqlPreviewProps } from './SqlPreview';
export { useRoleNames } from './useRoles';

const noop = () => {};

// ---------------------------------------------------------------- requests

/** An administration action asked from the explorer. */
export type AdminRequest = {
  /** Database the SQL runs in. */
  db: string;
} & (
  | { kind: 'create_database' }
  | { kind: 'create_schema' }
  | { kind: 'create_table'; schema: string }
  | { kind: 'add_column'; schema: string; table: string }
  | { kind: 'alter_column'; schema: string; table: string; column: Column }
  | { kind: 'create_index'; schema: string; table: string; columns: string[] }
  | { kind: 'comment'; op: Operation; current: string; objectLabel: string }
  | { kind: 'owner'; op: Operation; current: string; objectLabel: string }
  | { kind: 'drop'; op: Operation; title: string; message: string; cascade?: boolean; force?: boolean; confirmLabel?: string }
  | { kind: 'preview'; op: Operation; title: string; message?: string; danger?: boolean; confirmLabel?: string }
);

interface AdminDialogProps {
  tabId: string;
  req: AdminRequest;
  onClose: () => void;
  onDone: () => void;
  onOpenConsole: (db: string, sql: string) => void;
}

/** Form of an administration request, then the SQL preview. */
export function AdminDialog({ tabId, req, onClose, onDone, onOpenConsole }: AdminDialogProps) {
  const [op, setOp] = useState<Operation | null>(null);
  const [title, setTitle] = useState('');
  const submit = (o: Operation, previewTitle: string) => {
    setOp(o);
    setTitle(previewTitle);
  };
  const preview = (o: Operation, previewTitle: string, extra?: Partial<SqlPreviewProps>) => (
    <SqlPreview
      tabId={tabId}
      db={req.db}
      op={o}
      title={previewTitle}
      onClose={onClose}
      onDone={onDone}
      onOpenConsole={onOpenConsole}
      {...extra}
    />
  );

  if (req.kind === 'drop') return <DropPreview tabId={tabId} req={req} onClose={onClose} onDone={onDone} onOpenConsole={onOpenConsole} />;
  if (req.kind === 'preview') return preview(req.op, req.title, { danger: req.danger, message: req.message, confirmLabel: req.confirmLabel });

  // Forms stay mounted under the preview: "Annuler" in the preview goes back to them.
  const formClose = op ? noop : onClose;
  let form: ReactNode = null;
  switch (req.kind) {
    case 'create_database':
      form = <CreateDatabaseForm tabId={tabId} onClose={formClose} onSubmit={submit} />;
      break;
    case 'create_schema':
      form = <CreateSchemaForm tabId={tabId} db={req.db} onClose={formClose} onSubmit={submit} />;
      break;
    case 'create_table':
      form = <CreateTableForm db={req.db} schema={req.schema} onClose={formClose} onSubmit={submit} />;
      break;
    case 'add_column':
      form = <ColumnForm db={req.db} schema={req.schema} table={req.table} onClose={formClose} onSubmit={submit} />;
      break;
    case 'alter_column':
      form = <ColumnForm db={req.db} schema={req.schema} table={req.table} column={req.column} onClose={formClose} onSubmit={submit} />;
      break;
    case 'create_index':
      form = <CreateIndexForm db={req.db} schema={req.schema} table={req.table} columns={req.columns} onClose={formClose} onSubmit={submit} />;
      break;
    case 'comment':
      form = <CommentForm req={req} onClose={formClose} onSubmit={submit} />;
      break;
    case 'owner':
      form = <OwnerForm tabId={tabId} req={req} onClose={formClose} onSubmit={submit} />;
      break;
  }
  return (
    <>
      {form}
      {op && (
        <SqlPreview tabId={tabId} db={req.db} op={op} title={title} onClose={() => setOp(null)} onDone={() => { onDone(); onClose(); }} onOpenConsole={(db, sql) => { onOpenConsole(db, sql); onClose(); }} />
      )}
    </>
  );
}

function DropPreview({ tabId, req, onClose, onDone, onOpenConsole }: AdminDialogProps & { req: Extract<AdminRequest, { kind: 'drop' }> }) {
  const [cascade, setCascade] = useState(false);
  const [force, setForce] = useState(false);
  const op = useMemo<Operation>(() => ({ ...req.op, cascade: req.cascade ? cascade : req.op.cascade, force: req.force ? force : req.op.force }), [req, cascade, force]);
  const options =
    req.cascade || req.force ? (
      <>
        {req.cascade && (
          <label className="check">
            <input type="checkbox" checked={cascade} onChange={(e) => setCascade(e.target.checked)} />
            {t('db.also_drop_dependent_objects')}
          </label>
        )}
        {req.force && (
          <label className="check">
            <input type="checkbox" checked={force} onChange={(e) => setForce(e.target.checked)} />
            {t('db.disconnect_open_sessions_force')}
          </label>
        )}
      </>
    ) : undefined;
  return (
    <SqlPreview
      tabId={tabId}
      db={req.db}
      op={op}
      title={req.title}
      danger
      message={req.message}
      options={options}
      confirmLabel={req.confirmLabel || t('common.delete')}
      onClose={onClose}
      onDone={onDone}
      onOpenConsole={onOpenConsole}
    />
  );
}
