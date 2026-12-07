import { MouseEvent as ReactMouseEvent } from 'react';
import { Bell, KeyRound, LogOut, Plus, RefreshCw, Settings as SettingsIcon, ShieldCheck, UserPlus } from 'lucide-react';
import { Window } from '@wailsio/runtime';
import type { AppState } from '../api';
import { MenuButton, MenuItem } from '../components/ContextMenu';
import { tenantLabel } from '../components/Dialogs';
import { IconButton } from '../components/IconButton';
import { t } from '../i18n';
import logo from '../assets/logo.png';
import { tokenState, tokenText, useNow } from './tokens';

export interface HeaderProps {
  state: AppState;
  isMac: boolean;
  loading: boolean;
  /** Modifier key as shown in shortcuts (⌘ or Ctrl+). */
  mod: string;
  onNew: () => void;
  onRefresh: () => void;
  onSettings: () => void;
  onMfa: () => void;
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
 * MFA caching tokens, sign-out). Actions on the selection live in the context
 * menu and the detail panel.
 */
export default function Header(p: HeaderProps) {
  const { state } = p;
  const now = useNow();
  const initial = (state.username[0] || '?').toUpperCase();
  const warn = state.tenants.some((x) => tokenState(x.expiresAt, now) === 'soon' || tokenState(x.expiresAt, now) === 'expired');
  const several = state.tenants.length > 1;

  const items = (): MenuItem[] => [
    ...(several
      ? state.tenants.map((x) => {
          const st = tokenState(x.expiresAt, now);
          return {
            label: t('app.sign_out_of_tenant', { tenant: tenantLabel(x) }),
            icon: <LogOut size={14} />,
            hint: tokenText(x, now),
            hintWarn: st === 'soon' || st === 'expired',
            onClick: () => p.onSignOutTenant(x.key),
          };
        })
      : []),
    ...(several ? [{ label: '', separator: true }] : []),
    { label: t('app.add_tenant'), icon: <UserPlus size={14} />, onClick: p.onAddTenant },
    { label: t('dialogs.pam_mfa_caching_tokens'), icon: <KeyRound size={14} />, onClick: p.onMfa },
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
              <span className={`account-token ${tokenState(single.expiresAt, now) === 'ok' ? 'muted' : 'warn'}`}>{tokenText(single, now)}</span>
            </>
          )
        )}
      </span>
    </div>
  );

  // Double-click on the empty part of the bar maximises the window, as a native title bar.
  const onDoubleClick = (e: ReactMouseEvent) => {
    if (!(e.target as HTMLElement).closest('button')) Window.ToggleMaximise();
  };

  return (
    <header className={`app-header ${p.isMac ? 'mac' : ''}`} onDoubleClick={onDoubleClick}>
      <div className="app-brand">
        <img className="brand-mark small" src={logo} alt="" />
        <span>Privilege Socket</span>
      </div>
      <span className="spacer" />
      <button type="button" className="btn small ghost" onClick={p.onNew} title={`${t('app.new_entry')} (${p.mod}N)`}>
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
