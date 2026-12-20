// Forms creating a table and adding / modifying a column.
import { useState } from 'react';
import { Plus, X } from 'lucide-react';
import { t } from '../../i18n';
import type { Column, ColumnDef } from '../dbapi';
import { capsOf, useDialect } from '../dialect';
import { FormModal, Submit } from './shell';

const emptyColumn = (): ColumnDef => ({ name: '', type: '', nullable: true, default: '', primaryKey: false, unique: false, comment: '' });

function TypeList() {
  const dialect = useDialect();
  return (
    <datalist id="db-pg-types">
      {capsOf(dialect).columnTypes.map((x) => (
        <option key={x} value={x} />
      ))}
    </datalist>
  );
}

export function CreateTableForm({ db, schema, onClose, onSubmit }: { db: string; schema: string; onClose: () => void; onSubmit: Submit }) {
  const dialect = useDialect();
  const [name, setName] = useState('');
  const [comment, setComment] = useState('');
  const [cols, setCols] = useState<ColumnDef[]>([
    { ...emptyColumn(), ...capsOf(dialect).idColumn, nullable: false, primaryKey: true },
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

export function ColumnForm({ db, schema, table, column, onClose, onSubmit }: { db: string; schema: string; table: string; column?: Column; onClose: () => void; onSubmit: Submit }) {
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
