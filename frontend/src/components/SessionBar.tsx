import { ReactNode } from 'react';
import { t } from '../i18n';
import type { Protocol } from '../api';
import type { TabKind } from '../sessions';
import { MenuButton, MenuItem } from './ContextMenu';
import { SessionIcon, statusLabel } from './icons';

export interface SessionBarProps {
  kind: TabKind;
  status: string;
  /** Protocol of the connection (icon colour of database tabs). */
  protocol?: Protocol;
  /** Title of the session (text, or an element such as an information button). */
  title: ReactNode;
  /** Plain text of the title, for the tooltip. */
  titleText?: string;
  /** Takes the free room between the title and the actions (e.g. inner tabs). */
  center?: ReactNode;
  /** Actions on the right (icon buttons). */
  children?: ReactNode;
  /** Items of the "⋯" menu, at the end of the bar. */
  menu?: MenuItem[] | (() => MenuItem[]);
  menuLabel?: string;
  className?: string;
}

/**
 * Bar at the top of a session tab (remote desktop, file transfer, database,
 * detached window): status and title on the left, icon actions and a "⋯"
 * menu on the right.
 */
export default function SessionBar({ kind, status, protocol, title, titleText, center, children, menu, menuLabel, className }: SessionBarProps) {
  const text = titleText ?? (typeof title === 'string' ? title : '');
  return (
    <div className={`session-bar ${className || ''}`}>
      <span className="session-bar-head" title={text ? `${text} — ${statusLabel(status)}` : statusLabel(status)}>
        <SessionIcon kind={kind} status={status} protocol={protocol} />
        <span className="session-title">{title}</span>
      </span>
      {center ?? <span className="spacer" />}
      {children && <div className="session-actions">{children}</div>}
      {menu && <MenuButton items={menu} label={menuLabel ?? t('rdp.session_options')} />}
    </div>
  );
}
