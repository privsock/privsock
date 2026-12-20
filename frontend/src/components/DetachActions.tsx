import { ExternalLink, MonitorUp, Power } from 'lucide-react';
import { t } from '../i18n';
import { IconButton } from './IconButton';

/**
 * Detach / Reattach and Disconnect buttons of a session bar (remote desktop,
 * terminal, database tabs). A missing handler leaves its button out.
 */
export function DetachActions({
  detached,
  onDetach,
  onAttach,
  detachDisabled,
  onClose,
  closeDisabled,
}: {
  detached: boolean;
  onDetach?: () => void;
  onAttach?: () => void;
  detachDisabled?: boolean;
  /** Disconnect. */
  onClose?: () => void;
  closeDisabled?: boolean;
}) {
  return (
    <>
      {detached
        ? onAttach && <IconButton icon={<MonitorUp size={16} />} label={t('rdp.reattach')} onClick={onAttach} />
        : onDetach && <IconButton icon={<ExternalLink size={16} />} label={t('common.detach')} onClick={onDetach} disabled={detachDisabled} />}
      {onClose && <IconButton icon={<Power size={16} />} label={t('rdp.disconnect')} danger disabled={closeDisabled} onClick={onClose} />}
    </>
  );
}

/** Notice of a tab whose session is shown in a separate window, with Reattach. */
export function DetachedNotice({ onAttach, className, detail }: { onAttach?: () => void; className?: string; /** Second line (default: the connection stays open). */ detail?: string }) {
  return (
    <div className={`rdp-detached ${className || ''}`}>
      <ExternalLink size={20} />
      <strong>{t('rdp.session_displayed_in_separate')}</strong>
      <span className="muted">{detail ?? t('rdp.connection_stays_open_in')}</span>
      {onAttach && (
        <button className="btn primary" onClick={onAttach}>
          <MonitorUp size={16} /> {t('rdp.reattach_to_tab')}
        </button>
      )}
    </div>
  );
}
