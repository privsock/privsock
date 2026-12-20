// Shared pieces of the administration forms: the modal with its "SQL
// preview" button, and the owner select.
import { ReactNode } from 'react';
import { Modal } from '../../components/Modal';
import { t } from '../../i18n';
import type { Operation } from '../dbapi';
import { useRoleNames } from '../useRoles';

/** Hands the operation built by a form to the SQL preview, with its title. */
export type Submit = (op: Operation, title: string) => void;

export function FormModal({ title, onClose, valid, onPreview, children, wide }: { title: string; onClose: () => void; valid: boolean; onPreview: () => void; children: ReactNode; wide?: boolean }) {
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

export function OwnerSelect({ tabId, value, onChange, label }: { tabId: string; value: string; onChange: (v: string) => void; label?: string }) {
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
