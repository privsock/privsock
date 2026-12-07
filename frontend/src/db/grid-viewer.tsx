import { useMemo, useState } from 'react';
import { CopyButton } from '../components/CopyButton';
import { Modal } from '../components/Modal';
import { t } from '../i18n';
import type { Cell } from './dbapi';
import { prettyJson } from './grid-format';

/** Shows a full cell value, JSON pretty-printed when it is valid JSON. */
export default function ValueViewer({ column, type, value, onClose }: { column: string; type: string; value: Cell; onClose: () => void }) {
  const pretty = useMemo(() => (value === null ? null : prettyJson(value)), [value]);
  const [formatted, setFormatted] = useState(pretty !== null);
  const text = value === null ? '' : formatted && pretty !== null ? pretty : value;
  return (
    <Modal
      title={column}
      size="lg"
      onClose={onClose}
      closeOnBackdrop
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
          <CopyButton className="btn small" text={text} label={t('common.copy')} size={14} disabled={value === null} />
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
