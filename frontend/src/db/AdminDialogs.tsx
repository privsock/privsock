// Administration dialogs of the database explorer: a form builds an
// Operation, the engine turns it into SQL, the user reviews the SQL and runs
// it (or opens it in a console), like IntelliJ's "Preview SQL".
import { ReactNode, useEffect, useMemo, useState } from 'react';
import { AlertTriangle, Loader2, Play, Plus, SquareTerminal, X } from 'lucide-react';
import { errorMessage } from '../api';
import { Modal } from '../components/Modal';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import { Column, ColumnDef, dbapi, Operation, QueryError } from './dbapi';
import { COMMON_TYPES, list, queryErrorText } from './explorer-model';
import { MYSQL_TYPES, ORACLE_TYPES, useDialect } from './dialect';
import './explorer.css';

const noop = () => {};

// ---------------------------------------------------------------- roles hook

/** Names of the roles of the server (owner selects, memberships). */
export function useRoleNames(tabId: string, includeSystem = false): string[] {
  const [names, setNames] = useState<string[]>([]);
  const toast = useToast();
  useEffect(() => {
    let cancelled = false;
    dbapi
      .roles(tabId)
      .then((r) => !cancelled && setNames(list(r).filter((x) => includeSystem || !x.system).map((x) => x.name).sort()))
      // The selects still work with the current values: said, not blocking.
      .catch((e) => !cancelled && toast('error', t('db.unable_to_load_roles'), errorMessage(e)));
    return () => {
      cancelled = true;
    };
  }, [tabId, includeSystem]);
  return names;
}

// ---------------------------------------------------------------- SQL preview

export interface SqlPreviewProps {
  tabId: string;
  /** Database the SQL runs in. */
  db: string;
  op: Operation;
  title: string;
  /** Destructive action: red confirm button and warning. */
  danger?: boolean;
  confirmLabel?: string;
  /** Text above the SQL (what the action does). */
  message?: ReactNode;
  /** Options shown under the message (cascade…); changing them rebuilds the SQL. */
  options?: ReactNode;
  onClose: () => void;
  /** Called after a successful execution. */
  onDone: () => void;
  onOpenConsole: (db: string, sql: string) => void;
}

/** Shows the SQL generated for an operation and runs it. */
export function SqlPreview(p: SqlPreviewProps) {
  const toast = useToast();
  const [sql, setSql] = useState('');
  const [building, setBuilding] = useState(true);
  const [buildError, setBuildError] = useState('');
  const [running, setRunning] = useState(false);
  const [execError, setExecError] = useState<QueryError | null>(null);
  const key = JSON.stringify(p.op);

  useEffect(() => {
    let cancelled = false;
    setBuilding(true);
    setBuildError('');
    setExecError(null);
    dbapi
      .buildSQL(p.tabId, p.op)
      .then((s) => {
        if (cancelled) return;
        setSql(s);
        setBuilding(false);
      })
      .catch((e) => {
        if (cancelled) return;
        setSql('');
        setBuildError(errorMessage(e));
        setBuilding(false);
      });
    return () => {
      cancelled = true;
    };
  }, [p.tabId, key]);

  const run = async () => {
    if (!sql || running) return;
    setRunning(true);
    setExecError(null);
    try {
      const r = await dbapi.exec(p.tabId, p.db, sql);
      if (r?.error) {
        setExecError(r.error);
        toast('error', p.title, queryErrorText(r.error));
        return;
      }
      const tags = list(r?.sets).map((s) => s.command).filter(Boolean);
      toast('success', p.title, tags.length ? tags.join(', ') : t('db.statement_executed'));
      p.onDone();
      p.onClose();
    } catch (e) {
      const message = errorMessage(e);
      setExecError({ message, detail: '', hint: '', code: '', position: 0 });
      toast('error', p.title, message);
    } finally {
      setRunning(false);
    }
  };

  return (
    <Modal
      title={p.title}
      onClose={running ? noop : p.onClose}
      footer={
        <>
          <button className="btn ghost" disabled={!sql} onClick={() => { p.onOpenConsole(p.db, sql); p.onClose(); }}>
            <SquareTerminal size={14} /> {t('db.open_in_console')}
          </button>
          <span className="spacer" />
          <button className="btn" onClick={p.onClose} disabled={running} autoFocus={p.danger}>{t('common.cancel')}</button>
          <button className={`btn ${p.danger ? 'danger' : 'primary'}`} disabled={!sql || building || running} onClick={run} autoFocus={!p.danger}>
            {running ? <Loader2 size={14} className="spin" /> : <Play size={14} />} {p.confirmLabel || t('db.execute')}
          </button>
        </>
      }
    >
      {p.danger && (
        <div className="db-danger-note">
          <AlertTriangle size={16} />
          <div>{p.message || t('db.action_cannot_undone')}</div>
        </div>
      )}
      {!p.danger && p.message && <p className="db-preview-message">{p.message}</p>}
      {p.options && <div className="db-preview-options">{p.options}</div>}
      <div className="db-preview-label">{t('db.generated_sql')}</div>
      {building ? (
        <div className="db-sql-preview muted"><Loader2 size={14} className="spin" /> {t('db.generating_sql')}</div>
      ) : buildError ? (
        <div className="db-error-box">{buildError}</div>
      ) : (
        <pre className="db-sql-preview">{sql}</pre>
      )}
      {execError && <div className="db-error-box">{queryErrorText(execError)}</div>}
      {p.db && <p className="hint db-preview-db">{t('db.executed_in_database', { db: p.db })}</p>}
    </Modal>
  );
}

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

// ---------------------------------------------------------------- form shell

type Submit = (op: Operation, title: string) => void;

function FormModal({ title, onClose, valid, onPreview, children, wide }: { title: string; onClose: () => void; valid: boolean; onPreview: () => void; children: ReactNode; wide?: boolean }) {
  return (
    <Modal
      title={title}
      onClose={onClose}
      size={wide ? 'lg' : 'md'}
      footer={
        <>
          <span className="spacer" />
          <button className="btn" onClick={onClose}>{t('common.cancel')}</button>
          <button className="btn primary" disabled={!valid} onClick={onPreview}>{t('db.sql_preview')}</button>
        </>
      }
    >
      <div
        className={`db-form ${wide ? 'wide' : ''}`}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && (e.target as HTMLElement).tagName === 'INPUT' && valid) {
            e.preventDefault();
            onPreview();
          }
        }}
      >
        {children}
      </div>
    </Modal>
  );
}

function TypeList() {
  const dialect = useDialect();
  return (
    <datalist id="db-pg-types">
      {(dialect === 'mysql' ? MYSQL_TYPES : dialect === 'oracle' ? ORACLE_TYPES : COMMON_TYPES).map((x) => (
        <option key={x} value={x} />
      ))}
    </datalist>
  );
}

function OwnerSelect({ tabId, value, onChange, label }: { tabId: string; value: string; onChange: (v: string) => void; label?: string }) {
  const roles = useRoleNames(tabId);
  return (
    <label className="field">
      <span>{label || t('db.owner')}</span>
      <select value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">{t('db.current_user_2')}</option>
        {value && !roles.includes(value) && <option value={value}>{value}</option>}
        {roles.map((r) => (
          <option key={r} value={r}>{r}</option>
        ))}
      </select>
    </label>
  );
}

// ---------------------------------------------------------------- databases, schemas

function CreateDatabaseForm({ tabId, onClose, onSubmit }: { tabId: string; onClose: () => void; onSubmit: Submit }) {
  if (useDialect() === 'mysql') return <CreateMySQLDatabaseForm onClose={onClose} onSubmit={onSubmit} />;
  return <CreatePgDatabaseForm tabId={tabId} onClose={onClose} onSubmit={onSubmit} />;
}

/** MySQL: character set and collation (no owner, template). */
function CreateMySQLDatabaseForm({ onClose, onSubmit }: { onClose: () => void; onSubmit: Submit }) {
  const [name, setName] = useState('');
  const [charset, setCharset] = useState('utf8mb4');
  const [collation, setCollation] = useState('');
  const go = () => onSubmit({ kind: 'create_database', name: name.trim(), encoding: charset.trim(), collation: collation.trim() }, t('db.new_database'));
  return (
    <FormModal title={t('db.new_database')} onClose={onClose} valid={!!name.trim()} onPreview={go}>
      <label className="field">
        <span>{t('common.name')}</span>
        <input autoFocus value={name} onChange={(e) => setName(e.target.value)} spellCheck={false} />
      </label>
      <div className="form-grid">
        <label className="field">
          <span>{t('db.character_set')}</span>
          <input list="db-charsets" value={charset} onChange={(e) => setCharset(e.target.value)} spellCheck={false} />
          <datalist id="db-charsets">
            {['utf8mb4', 'utf8mb3', 'latin1', 'ascii', 'binary'].map((x) => (
              <option key={x} value={x} />
            ))}
          </datalist>
        </label>
        <label className="field">
          <span>{t('db.collation')}</span>
          <input list="db-collations" value={collation} placeholder={t('db.server_default')} onChange={(e) => setCollation(e.target.value)} spellCheck={false} />
          <datalist id="db-collations">
            {['utf8mb4_0900_ai_ci', 'utf8mb4_unicode_ci', 'utf8mb4_general_ci', 'utf8mb4_bin', 'latin1_swedish_ci'].map((x) => (
              <option key={x} value={x} />
            ))}
          </datalist>
        </label>
      </div>
    </FormModal>
  );
}

function CreatePgDatabaseForm({ tabId, onClose, onSubmit }: { tabId: string; onClose: () => void; onSubmit: Submit }) {
  const [name, setName] = useState('');
  const [owner, setOwner] = useState('');
  const [template, setTemplate] = useState('');
  const [encoding, setEncoding] = useState('UTF8');
  const valid = !!name.trim();
  const go = () => onSubmit({ kind: 'create_database', name: name.trim(), owner, template, encoding: encoding.trim() }, t('db.new_database'));
  return (
    <FormModal title={t('db.new_database')} onClose={onClose} valid={valid} onPreview={go}>
      <label className="field">
        <span>{t('common.name')}</span>
        <input autoFocus value={name} onChange={(e) => setName(e.target.value)} spellCheck={false} />
      </label>
      <OwnerSelect tabId={tabId} value={owner} onChange={setOwner} />
      <div className="form-grid">
        <label className="field">
          <span>{t('db.template')}</span>
          <select value={template} onChange={(e) => setTemplate(e.target.value)}>
            <option value="">{t('db.default_template1')}</option>
            <option value="template0">template0</option>
            <option value="template1">template1</option>
          </select>
        </label>
        <label className="field">
          <span>{t('db.encoding')}</span>
          <input list="db-encodings" value={encoding} onChange={(e) => setEncoding(e.target.value)} spellCheck={false} />
          <datalist id="db-encodings">
            {['UTF8', 'LATIN1', 'LATIN9', 'WIN1252', 'SQL_ASCII'].map((x) => (
              <option key={x} value={x} />
            ))}
          </datalist>
        </label>
      </div>
      <p className="hint">{t('db.encoding_different_from_template')}</p>
    </FormModal>
  );
}

function CreateSchemaForm({ tabId, db, onClose, onSubmit }: { tabId: string; db: string; onClose: () => void; onSubmit: Submit }) {
  const [name, setName] = useState('');
  const [owner, setOwner] = useState('');
  const go = () => onSubmit({ kind: 'create_schema', database: db, name: name.trim(), owner }, t('db.new_schema'));
  return (
    <FormModal title={t('db.new_schema_in', { db })} onClose={onClose} valid={!!name.trim()} onPreview={go}>
      <label className="field">
        <span>{t('common.name')}</span>
        <input autoFocus value={name} onChange={(e) => setName(e.target.value)} spellCheck={false} />
      </label>
      <OwnerSelect tabId={tabId} value={owner} onChange={setOwner} />
    </FormModal>
  );
}

// ---------------------------------------------------------------- tables, columns

const emptyColumn = (): ColumnDef => ({ name: '', type: '', nullable: true, default: '', primaryKey: false, unique: false, comment: '' });

function CreateTableForm({ db, schema, onClose, onSubmit }: { db: string; schema: string; onClose: () => void; onSubmit: Submit }) {
  const dialect = useDialect();
  const [name, setName] = useState('');
  const [comment, setComment] = useState('');
  const [cols, setCols] = useState<ColumnDef[]>([
    { ...emptyColumn(), name: dialect === 'oracle' ? 'ID' : 'id', type: dialect === 'mysql' ? 'bigint auto_increment' : dialect === 'oracle' ? 'NUMBER GENERATED BY DEFAULT AS IDENTITY' : 'bigserial', nullable: false, primaryKey: true },
    emptyColumn(),
  ]);
  const setCol = (i: number, patch: Partial<ColumnDef>) =>
    setCols((l) =>
      l.map((c, j) => {
        if (j !== i) return c;
        const n = { ...c, ...patch };
        if (patch.primaryKey) n.nullable = false;
        return n;
      }),
    );
  const filled = cols.filter((c) => c.name.trim() || c.type.trim());
  const valid = !!name.trim() && filled.length > 0 && filled.every((c) => c.name.trim() && c.type.trim());
  const go = () =>
    onSubmit(
      {
        kind: 'create_table',
        database: db,
        schema,
        name: name.trim(),
        comment: comment.trim(),
        columns: filled.map((c) => ({ ...c, name: c.name.trim(), type: c.type.trim(), default: c.default.trim() })),
      },
      t('db.new_table'),
    );
  return (
    <FormModal title={t('db.new_table_in', { schema })} onClose={onClose} valid={valid} onPreview={go} wide>
      <TypeList />
      <label className="field">
        <span>{t('common.name')}</span>
        <input autoFocus value={name} onChange={(e) => setName(e.target.value)} spellCheck={false} />
      </label>
      <div className="field">
        <span>{t('db.columns')}</span>
        <div className="db-cols-editor">
          <div className="db-cols-row head">
            <span>{t('common.name')}</span>
            <span>{t('db.type')}</span>
            <span title={t('db.nullable')}>NULL</span>
            <span>{t('db.default')}</span>
            <span title={t('db.primary_key')}>PK</span>
            <span title={t('db.unique')}>UQ</span>
            <span />
          </div>
          {cols.map((c, i) => (
            <div className="db-cols-row" key={i}>
              <input value={c.name} placeholder={t('db.column')} onChange={(e) => setCol(i, { name: e.target.value })} spellCheck={false} />
              <input value={c.type} list="db-pg-types" placeholder="text" onChange={(e) => setCol(i, { type: e.target.value })} spellCheck={false} />
              <input type="checkbox" checked={c.nullable} disabled={c.primaryKey} onChange={(e) => setCol(i, { nullable: e.target.checked })} />
              <input value={c.default} placeholder={t('db.expression')} onChange={(e) => setCol(i, { default: e.target.value })} spellCheck={false} className="mono" />
              <input type="checkbox" checked={c.primaryKey} onChange={(e) => setCol(i, { primaryKey: e.target.checked })} />
              <input type="checkbox" checked={c.unique} onChange={(e) => setCol(i, { unique: e.target.checked })} />
              <button className="icon-btn small" title={t('db.remove_column')} onClick={() => setCols((l) => l.filter((_, j) => j !== i))} disabled={cols.length === 1}>
                <X size={13} />
              </button>
            </div>
          ))}
          <button className="btn small ghost db-cols-add" onClick={() => setCols((l) => [...l, emptyColumn()])}>
            <Plus size={13} /> {t('db.add_column')}
          </button>
        </div>
      </div>
      <label className="field">
        <span>{t('db.comment')}</span>
        <input value={comment} onChange={(e) => setComment(e.target.value)} />
      </label>
    </FormModal>
  );
}

function ColumnForm({ db, schema, table, column, onClose, onSubmit }: { db: string; schema: string; table: string; column?: Column; onClose: () => void; onSubmit: Submit }) {
  const editing = !!column;
  const [c, setC] = useState<ColumnDef>(
    column
      ? { name: column.name, type: column.type, nullable: column.nullable, default: column.default, primaryKey: false, unique: false, comment: column.comment }
      : emptyColumn(),
  );
  const set = (patch: Partial<ColumnDef>) => setC((x) => ({ ...x, ...patch }));
  const valid = !!c.name.trim() && !!c.type.trim();
  const go = () => {
    const def = { ...c, name: c.name.trim(), type: c.type.trim(), default: c.default.trim() };
    if (editing) onSubmit({ kind: 'alter_column', database: db, schema, name: table, column: column!.name, columns: [def] }, t('db.modify_column'));
    else onSubmit({ kind: 'add_column', database: db, schema, name: table, columns: [def] }, t('db.add_column'));
  };
  return (
    <FormModal
      title={editing ? t('db.modify_column_2', { name: column!.name }) : t('db.add_column_to', { table })}
      onClose={onClose}
      valid={valid}
      onPreview={go}
    >
      <TypeList />
      <div className="form-grid">
        <label className="field">
          <span>{t('common.name')}</span>
          <input autoFocus={!editing} value={c.name} disabled={editing} onChange={(e) => set({ name: e.target.value })} spellCheck={false} />
        </label>
        <label className="field">
          <span>{t('db.type')}</span>
          <input autoFocus={editing} value={c.type} list="db-pg-types" onChange={(e) => set({ type: e.target.value })} spellCheck={false} />
        </label>
      </div>
      <label className="field">
        <span>{t('db.default_value_sql_expression')}</span>
        <input className="mono" value={c.default} onChange={(e) => set({ default: e.target.value })} placeholder={t('db.none_2')} spellCheck={false} />
      </label>
      <label className="check">
        <input type="checkbox" checked={c.nullable} onChange={(e) => set({ nullable: e.target.checked })} />
        {t('db.nullable')}
      </label>
      {!editing && (
        <>
          <label className="check">
            <input type="checkbox" checked={c.unique} onChange={(e) => set({ unique: e.target.checked })} />
            {t('db.unique')}
          </label>
          <label className="field">
            <span>{t('db.comment')}</span>
            <input value={c.comment} onChange={(e) => set({ comment: e.target.value })} />
          </label>
        </>
      )}
      {editing && <p className="hint">{t('db.rename_and_comment_available')}</p>}
    </FormModal>
  );
}

const INDEX_METHODS = ['btree', 'hash', 'gin', 'gist', 'brin'];
const ORACLE_INDEX_METHODS = ['btree', 'bitmap'];

function CreateIndexForm({ db, schema, table, columns, onClose, onSubmit }: { db: string; schema: string; table: string; columns: string[]; onClose: () => void; onSubmit: Submit }) {
  const [name, setName] = useState('');
  const [chosen, setChosen] = useState<string[]>([]);
  const [unique, setUnique] = useState(false);
  const [method, setMethod] = useState('btree');
  const oracle = useDialect() === 'oracle';
  const toggle = (c: string) => setChosen((l) => (l.includes(c) ? l.filter((x) => x !== c) : [...l, c]));
  const generated = chosen.length ? `${table}_${chosen.join('_')}_${unique ? 'key' : 'idx'}` : '';
  // Oracle: upper case, so that the name needs no quotes.
  const suggested = oracle ? generated.toUpperCase() : generated;
  const go = () =>
    onSubmit(
      // Name: the table; NewName: the index name ("" lets PostgreSQL choose).
      { kind: 'create_index', database: db, schema, name: table, newName: name.trim() || suggested, unique, method, indexColumns: chosen },
      t('db.new_index'),
    );
  return (
    <FormModal title={t('db.new_index_on', { table })} onClose={onClose} valid={chosen.length > 0} onPreview={go}>
      <label className="field">
        <span>{t('common.name')}</span>
        <input autoFocus value={name} placeholder={suggested} onChange={(e) => setName(e.target.value)} spellCheck={false} />
      </label>
      <div className="field">
        <span>{t('db.columns_in_selection_order')}</span>
        <div className="db-multi">
          {columns.length === 0 && <div className="muted db-multi-empty">{t('db.no_columns')}</div>}
          {columns.map((c) => {
            const pos = chosen.indexOf(c);
            return (
              <label key={c} className={`db-multi-item ${pos >= 0 ? 'on' : ''}`}>
                <input type="checkbox" checked={pos >= 0} onChange={() => toggle(c)} />
                <span className="mono">{c}</span>
                {pos >= 0 && <span className="db-multi-pos">{pos + 1}</span>}
              </label>
            );
          })}
        </div>
      </div>
      <div className="form-grid">
        <label className="field">
          <span>{t('db.method')}</span>
          <select value={method} onChange={(e) => setMethod(e.target.value)}>
            {(oracle ? ORACLE_INDEX_METHODS : INDEX_METHODS).map((m) => (
              <option key={m} value={m}>{m}</option>
            ))}
          </select>
        </label>
        <div className="field">
          <span>&nbsp;</span>
          <label className="check">
            <input type="checkbox" checked={unique} onChange={(e) => setUnique(e.target.checked)} />
            {t('db.unique_index')}
          </label>
        </div>
      </div>
    </FormModal>
  );
}

// ---------------------------------------------------------------- comment, owner

function CommentForm({ req, onClose, onSubmit }: { req: Extract<AdminRequest, { kind: 'comment' }>; onClose: () => void; onSubmit: Submit }) {
  const [text, setText] = useState(req.current);
  const go = () => onSubmit({ ...req.op, kind: 'comment', comment: text }, t('db.comment'));
  return (
    <FormModal title={t('db.comment_on', { object: req.objectLabel })} onClose={onClose} valid={text !== req.current} onPreview={go}>
      <label className="field">
        <span>{t('db.comment_empty_to_remove')}</span>
        <textarea autoFocus rows={4} value={text} onChange={(e) => setText(e.target.value)} />
      </label>
    </FormModal>
  );
}

function OwnerForm({ tabId, req, onClose, onSubmit }: { tabId: string; req: Extract<AdminRequest, { kind: 'owner' }>; onClose: () => void; onSubmit: Submit }) {
  const [owner, setOwner] = useState(req.current);
  const go = () => onSubmit({ ...req.op, owner }, t('db.change_owner'));
  return (
    <FormModal title={t('db.owner_3', { object: req.objectLabel })} onClose={onClose} valid={!!owner && owner !== req.current} onPreview={go}>
      <OwnerSelect tabId={tabId} value={owner} onChange={setOwner} label={t('db.new_owner')} />
    </FormModal>
  );
}
