// Form creating an index.
import { useState } from 'react';
import { t } from '../../i18n';
import { capsOf, useDialect } from '../dialect';
import { FormModal, Submit } from './shell';

export function CreateIndexForm({ db, schema, table, columns, onClose, onSubmit }: { db: string; schema: string; table: string; columns: string[]; onClose: () => void; onSubmit: Submit }) {
  const [name, setName] = useState('');
  const [chosen, setChosen] = useState<string[]>([]);
  const [unique, setUnique] = useState(false);
  const [method, setMethod] = useState('btree');
  const dialect = useDialect();
  const toggle = (c: string) => setChosen((l) => (l.includes(c) ? l.filter((x) => x !== c) : [...l, c]));
  const generated = chosen.length ? `${table}_${chosen.join('_')}_${unique ? 'key' : 'idx'}` : '';
  // Oracle: upper case, so that the name needs no quotes.
  const suggested = dialect === 'oracle' ? generated.toUpperCase() : generated;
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
            {capsOf(dialect).indexMethods.map((m) => (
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
