import { useMemo, useState } from 'react';
import { Check, Copy } from 'lucide-react';
import { api } from '../api';
import { Modal } from '../components/Dialogs';
import { t } from '../i18n';
import type { Cell } from './dbapi';
import { prettyJson } from './grid-format';

/** Shows a full cell value, JSON pretty-printed when it is valid JSON. */
export default function ValueViewer({ column, type, value, onClose }: { column: string; type: string; value: Cell; onClose: () => void }) {
  const pretty = useMemo(() => (value === null ? null : prettyJson(value)), [value]);
  const [formatted, setFormatted] = useState(pretty !== null);
  const [copied, setCopied] = useState(false);
  const text = value === null ? '' : formatted && pretty !== null ? pretty : value;
  const copy = async () => {
    await api.copy(text);
    setCopied(true);
    setTimeout(() => setCopied(false), 1200);
  };
  return (
    <Modal
      title={column}
      wide
      onClose={onClose}
      footer={
        <>
          <span className="muted mono">{type}</span>
          {value !== null && <span className="muted">{t('db.characters', { n: [...value].length })}</span>}
          <span className="spacer" />
          {pretty !== null && (
            <label className="check dbc-inline-check">
              <input type="checkbox" checked={formatted} onChange={(e) => setFormatted(e.target.checked)} />
              {t('db.formatted_json')}
            </label>
          )}
          <button className="btn small" onClick={copy} disabled={value === null}>
            {copied ? <Check size={14} className="ok" /> : <Copy size={14} />}
            {t('common.copy')}
          </button>
          <button className="btn small primary" onClick={onClose}>{t('common.close')}</button>
        </>
      }
    >
      {value === null ? (
        <div className="rg-viewer-null">NULL</div>
      ) : (
        <textarea className="rg-viewer mono" readOnly value={text} spellCheck={false} autoFocus />
      )}
    </Modal>
  );
}
