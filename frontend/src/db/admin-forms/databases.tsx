// Forms creating databases and schemas.
import { useState } from 'react';
import { t } from '../../i18n';
import { useDialect } from '../dialect';
import { FormModal, OwnerSelect, Submit } from './shell';

export function CreateDatabaseForm({ tabId, onClose, onSubmit }: { tabId: string; onClose: () => void; onSubmit: Submit }) {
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

export function CreateSchemaForm({ tabId, db, onClose, onSubmit }: { tabId: string; db: string; onClose: () => void; onSubmit: Submit }) {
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
