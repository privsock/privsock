// Session tabs of the main window (shared by the tab bar, the dashboard and the status bar).
import type { ExternalSession, Protocol } from './api';

export type TabKind = 'ssh' | 'rdp' | 'sftp' | 'db' | 'psql';

export interface SessionTab {
  kind: TabKind;
  db?: string; // psql: database
  tabId: string;
  connectionId: string;
  /** Protocol of the connection (colour of the tab icon; database tabs: the engine). */
  protocol?: Protocol;
  title: string;
  status: string;
  url?: string; // rdp: viewer stream
  detached?: boolean;
  tenant: string; // PAM tenant the session was opened through (closed with its sign-out)
}

/** Sessions counted as active: connected tabs and external client processes. */
export const activeSessionCount = (tabs: SessionTab[], sessions: ExternalSession[]) =>
  tabs.filter((x) => x.status === 'connected').length + sessions.length;
