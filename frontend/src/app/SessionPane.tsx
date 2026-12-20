// Content of a session tab in its tile's pane, by kind.
import { api, Connection, Settings } from '../api';
import { needsAccessRequest } from '../access/access';
import { ToastSource, useToast } from '../components/Toasts';
import DbTab from '../db/DbTab';
import { dbapi } from '../db/dbapi';
import { t } from '../i18n';
import PsmTab from '../psm/PsmTab';
import RdpTab from '../rdp/RdpTab';
import type { RdpState } from '../rdp/RdpView';
import { legacyGraphics, resolutionMode } from '../rdp/resolution';
import type { SessionTab } from '../sessions';
import SftpTab from '../sftp/SftpTab';
import TerminalTab from '../terminal/TerminalTab';
import type { SessionTabs } from './useSessionTabs';

export interface SessionPaneProps {
  tab: SessionTab;
  /** Active in its tile. */
  shown: boolean;
  /** Shown, and its tile is the focused one. */
  focused: boolean;
  settings: Settings;
  session: SessionTabs;
  /** The connection of the tab (undefined: no longer listed). */
  conn: Connection | undefined;
  /** A new session for the tab (Reconnect, Reload). */
  reconnect: (c: Connection, tabId: string, via?: 'pam' | 'psm') => void;
  requestAccess: (c: Connection) => void;
}

export default function SessionPane({ tab, shown, focused, settings, session, conn, reconnect, requestAccess }: SessionPaneProps) {
  const toast = useToast();
  const { setTabStatus, detachTab, attachTab, closeTab, openPsql, dirtyTabs, detachers } = session;
  let body;
  switch (tab.kind) {
    case 'rdp':
      body = (
        <RdpTab
          connectionId={tab.connectionId}
          keyboard={settings.rdpKeyboard === 'unicode' ? 'unicode' : 'scancode'}
          layoutSetting={settings.rdpKeyboardLayout || ''}
          resolution={resolutionMode(settings)}
          initialGraphics={legacyGraphics.has(tab.connectionId) ? 'legacy' : undefined}
          onGraphics={(g) => (g === 'legacy' ? legacyGraphics.add(tab.connectionId) : legacyGraphics.delete(tab.connectionId))}
          tabId={tab.tabId}
          title={tab.title}
          url={tab.url}
          status={tab.status}
          active={shown}
          focused={focused}
          detached={!!tab.detached}
          onStatus={(id: string, s: RdpState, msg: string) => {
            setTabStatus(id, s);
            // A normal end has no message; anything else is an error to report.
            if (s === 'closed' && msg) toast('error', t('app.rdp_session', { name: tab.title }), msg, { source: tab.title });
          }}
          onInfo={(msg) => toast('info', tab.title, msg, { source: tab.title })}
          onDetach={() => void detachTab(tab)}
          onAttach={() => attachTab(tab)}
          onClose={() => closeTab(tab.tabId)}
          onReconnect={() => {
            if (!conn) return;
            void api.rdpClose(tab.tabId).catch(() => {});
            reconnect(conn, tab.tabId);
          }}
        />
      );
      break;
    case 'db':
      body = (
        <DbTab
          tabId={tab.tabId}
          connectionId={tab.connectionId}
          title={tab.title}
          active={shown}
          onStatus={setTabStatus}
          onOpenPsql={(db) => openPsql(tab.connectionId, db, tab.title)}
          onDirty={(d) => (d ? dirtyTabs.current.add(tab.tabId) : dirtyTabs.current.delete(tab.tabId))}
          detached={!!tab.detached}
          onDetach={() => detachTab(tab)}
          onAttach={() => attachTab(tab)}
          registerDetach={(fn) => {
            if (fn) detachers.current.set(tab.tabId, fn);
            else detachers.current.delete(tab.tabId);
          }}
        />
      );
      break;
    case 'psm':
      body = (
        <PsmTab
          tabId={tab.tabId}
          title={tab.title}
          protocol={tab.protocol}
          status={tab.status}
          url={tab.url}
          window={tab.window}
          active={shown}
          onStatus={setTabStatus}
          onReload={() => conn && reconnect(conn, tab.tabId, 'psm')}
          onRequestAccess={conn && needsAccessRequest(conn) ? () => requestAccess(conn) : undefined}
          onClose={() => closeTab(tab.tabId)}
        />
      );
      break;
    case 'sftp':
      body = <SftpTab tabId={tab.tabId} connectionId={tab.connectionId} title={tab.title} active={shown} onStatus={setTabStatus} />;
      break;
    default:
      // SSH terminal, or a database command-line client (psql…) started locally.
      body = (
        <TerminalTab
          tabId={tab.tabId}
          connectionId={tab.connectionId}
          title={tab.title}
          active={shown}
          focused={focused}
          settings={settings}
          onStatus={setTabStatus}
          {...(tab.kind === 'psql' && {
            start: (cols: number, rows: number) => dbapi.psqlStart(tab.tabId, tab.connectionId, tab.db || '', cols, rows),
            connectingText: t('app.database_mfa_caching_token'),
          })}
          protocol={tab.protocol}
          detached={!!tab.detached}
          onDetach={() => void detachTab(tab)}
          onAttach={() => attachTab(tab)}
          onClose={() => closeTab(tab.tabId)}
        />
      );
  }
  return <ToastSource.Provider value={tab.title}>{body}</ToastSource.Provider>;
}
