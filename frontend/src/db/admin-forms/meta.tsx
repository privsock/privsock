// Forms changing the comment or the owner of an object.
import { useState } from 'react';
import { t } from '../../i18n';
import type { AdminRequest } from '../AdminDialogs';
import { FormModal, OwnerSelect, Submit } from './shell';

export function CommentForm({ req, onClose, onSubmit }: { req: Extract<AdminRequest, { kind: 'comment' }>; onClose: () => void; onSubmit: Submit }) {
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

export function OwnerForm({ tabId, req, onClose, onSubmit }: { tabId: string; req: Extract<AdminRequest, { kind: 'owner' }>; onClose: () => void; onSubmit: Submit }) {
  const [owner, setOwner] = useState(req.current);
  const go = () => onSubmit({ ...req.op, owner }, t('db.change_owner'));
  return (
    <FormModal title={t('db.owner_3', { object: req.objectLabel })} onClose={onClose} valid={!!owner && owner !== req.current} onPreview={go}>
      <OwnerSelect tabId={tabId} value={owner} onChange={setOwner} label={t('db.new_owner')} />
    </FormModal>
  );
}
