import { MouseEvent as ReactMouseEvent } from 'react';
import { Bell, LogOut, Plus, RefreshCw, Settings as SettingsIcon, ShieldCheck, UserPlus } from 'lucide-react';
import { Window } from '@wailsio/runtime';
import type { AppState } from '../api';
import { MenuButton, MenuItem } from '../components/ContextMenu';
import { tenantLabel } from '../components/Dialogs';
import { IconButton } from '../components/IconButton';
import { t } from '../i18n';
import logo from '../assets/logo.png';
import { tokenState, tokenText } from './tokens';
import { shortcutLabel } from '../shortcuts';

export interface HeaderProps {
  state: AppState;
  isMac: boolean;
  loading: boolean;
  onNew: () => void;
  onRefresh: () => void;
  onSettings: () => void;
  onAddTenant: () => void;
  onSignOut: () => void;
  onSignOutTenant: (key: string) => void;
  /** "My access requests" (dual control). */
  onAccessRequests?: () => void;
  /** Notifications history: panel shown, unread entries, toggle. */
  notifications?: { open: boolean; unread: number; onToggle: () => void };
}

/**
 * Title bar of the main window: the brand, then the global actions (new
 * entry, refresh, settings) and the account menu (tenants and their tokens,
 * access requests, sign-out; the MFA caching secrets are in each connection's
 * "PAM connection string" dialog). Actions on the selection live in the context
 * menu and the detail panel.
 */
export default function Header(p: HeaderProps) {
  const { state } = p;
  const initial = (state.username[0] || '?').toUpperCase();
  // Only an expired PAM session (token renewal failed) is worth a warning.
  const warn = state.tenants.some((x) => x.sessionExpired);
  const several = state.tenants.length > 1;

  const items = (): MenuItem[] => [
    ...(several
      ? state.tenants.map((x) => {
          return {
            label: t('app.sign_out_of_tenant', { tenant: tenantLabel(x) }),
            icon: <LogOut size={14} />,
            hint: tokenText(x),
            hintWarn: tokenState(x) === 'expired',
            onClick: () => p.onSignOutTenant(x.key),
          };
        })
      : []),
    ...(several ? [{ label: '', separator: true }] : []),
    { label: t('app.add_tenant'), icon: <UserPlus size={14} />, onClick: p.onAddTenant },
    ...(p.onAccessRequests ? [{ label: t('access.my_requests'), icon: <ShieldCheck size={14} />, onClick: p.onAccessRequests }] : []),
    { label: '', separator: true },
    { label: several ? t('app.sign_out_all') : t('app.sign_out'), icon: <LogOut size={14} />, danger: true, onClick: p.onSignOut },
  ];

  const single = state.tenants[0];
  const header = (
    <div className="account-head">
      <span className="avatar" aria-hidden="true">{initial}</span>
      <span className="account-text">
        <span className="account-name">{state.username}</span>
        {several ? (
          <span className="muted">{t('app.n_tenants', { n: state.tenants.length })}</span>
        ) : (
          single && (
            <>
              <span className="muted">{tenantLabel(single)}</span>
              <span className={`account-token ${tokenState(single) === 'expired' ? 'warn' : 'muted'}`}>{tokenText(single)}</span>
            </>
          )
        )}
      </span>
    </div>
  );

  // macOS: the header is the title bar (hidden-inset): a double-click on its
  // empty part maximises the window, as a native one. Elsewhere the system
  // draws its own title bar.
  const onDoubleClick = (e: ReactMouseEvent) => {
    if (p.isMac && !(e.target as HTMLElement).closest('button')) Window.ToggleMaximise();
  };

  return (
    <header className={`app-header ${p.isMac ? 'mac' : ''}`} onDoubleClick={onDoubleClick}>
      <div className="app-brand">
        <img className="brand-mark small" src={logo} alt="" />
        <span>Privilege Socket</span>
      </div>
      <span className="spacer" />
      <button type="button" className="btn small ghost" onClick={p.onNew} title={`${t('app.new_entry')} (${shortcutLabel('Mod+N')})`}>
        <Plus size={14} /> {t('app.new_entry')}
      </button>
      <IconButton icon={<RefreshCw size={16} className={p.loading ? 'spin' : ''} />} label={t('common.refresh')} shortcut="F5" onClick={p.onRefresh} />
      {p.notifications && <NotificationsButton {...p.notifications} />}
      <IconButton icon={<SettingsIcon size={16} />} label={t('common.settings')} onClick={p.onSettings} />
      <MenuButton className="avatar-btn" label={t('app.account')} items={items} header={header}>
        <span className="avatar" aria-hidden="true">{initial}</span>
        {warn && <span className="avatar-warn" aria-hidden="true" />}
      </MenuButton>
    </header>
  );
}

/** Bell of the notifications history, with the number of unread entries. */
function NotificationsButton({ open, unread, onToggle }: { open: boolean; unread: number; onToggle: () => void }) {
  const label = unread ? t('notifications.button_unread', { n: unread }) : t('notifications.title');
  return (
    <button type="button" className={`icon-btn notices-btn ${open ? 'on' : ''}`} aria-label={label} title={label} aria-expanded={open} onClick={onToggle}>
      <Bell size={16} />
      {unread > 0 && (
        <span className="notices-badge" aria-hidden="true">
          {unread > 99 ? '99+' : unread}
        </span>
      )}
    </button>
  );
}
