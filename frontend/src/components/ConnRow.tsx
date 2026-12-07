import { Loader2, Star } from 'lucide-react';
import type { Connection } from '../api';
import { t } from '../i18n';
import { ProtocolIcon } from './icons';

/**
 * Content of a connection row of the sidebar (navigation tree, custom views):
 * protocol, name, target account, then a spinner while it opens or the dot
 * of an open session, and the favourite star.
 */
export function ConnRowBody({ conn: c, busy, live }: { conn: Connection; busy: boolean; live: boolean }) {
  return (
    <>
      <ProtocolIcon protocol={c.protocol} size={14} />
      <span className="tree-label">{c.name}</span>
      {c.targetUser && <span className="tree-sub">{c.targetUser}</span>}
      {busy ? (
        <Loader2 size={14} className="spin tree-busy" aria-label={t('dashboard.connecting')} />
      ) : (
        live && <span className="live-dot" title={t('tree.session_opened')} />
      )}
      {c.favorite && <Star size={14} className="fav-star" aria-label={t('common.favourite')} />}
    </>
  );
}

/** Tooltip of a connection row. */
export const connRowTitle = (c: Connection) => `${c.address}${c.targetUser ? ' — ' + c.targetUser : ''}`;
