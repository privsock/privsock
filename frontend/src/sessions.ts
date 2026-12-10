// Session tabs of the main window (shared by the tab bar, the dashboard and the status bar).
import type { ExternalSession, Protocol } from './api';

export type TabKind = 'ssh' | 'rdp' | 'sftp' | 'db' | 'psql' | 'psm';

export interface SessionTab {
  kind: TabKind;
  db?: string; // psql: database
  tabId: string;
  connectionId: string;
  /** Protocol of the connection (colour of the tab icon; database tabs: the engine). */
  protocol?: Protocol;
  title: string;
  status: string;
  url?: string; // rdp: viewer stream; psm: the HTML5 gateway
  /** psm: the session shows in its own window (false: the tab offers the browser). */
  window?: boolean;
  /** psm: the connection component chosen ('' = the default), reused by Reload. */
  psmComponent?: string;
  /** rdp, psm: the machine a domain account logs on to ('' = its address), reused by Reload. */
  targetMachine?: string;
  detached?: boolean;
  tenant: string; // PAM tenant the session was opened through (closed with its sign-out)
}

/** Sessions counted as active: connected tabs and external client processes. */
export const activeSessionCount = (tabs: SessionTab[], sessions: ExternalSession[]) =>
  tabs.filter((x) => x.status === 'connected').length + sessions.length;
