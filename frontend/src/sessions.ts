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
  url?: string; // rdp: viewer stream; psm: the HTML5 gateway (its token is never here: psm/psmRequests.ts)
  /** psm: the gateway lets the application frame its pages (false: notice and browser fallback). */
  framed?: boolean;
  /** psm: connection attempt, bumped by each new gateway request (the tab posts it once). */
  attempt?: number;
  detached?: boolean;
  tenant: string; // PAM tenant the session was opened through (closed with its sign-out)
}

/** Sessions counted as active: connected tabs and external client processes. */
export const activeSessionCount = (tabs: SessionTab[], sessions: ExternalSession[]) =>
  tabs.filter((x) => x.status === 'connected').length + sessions.length;
