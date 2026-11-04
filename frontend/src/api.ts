// Typed facade over the Wails bindings generated from app.go.
import { Clipboard, Events } from '@wailsio/runtime';
import * as Go from '../bindings/privsock/app';
import type { CustomTheme } from './terminal/themes';

export type Protocol = 'rdp' | 'ssh' | 'postgres' | 'mysql';

/** Database protocols (opened in a database tab). */
export const isDatabase = (p: Protocol) => p === 'postgres' || p === 'mysql';

export interface Connection {
  id: string;
  source: 'pam' | 'local';
  name: string;
  protocol: Protocol;
  address: string;
  port: number;
  targetUser: string;
  domain: string;
  networkName: string;
  accessMethod: string;
  platformId: string;
  platformType: string;
  osType: string;
  folder: string;
  description: string;
  favorite: boolean;
  lastUsed: string;
  /** PAM tenant (subdomain): the portal's, or the one chosen for a local entry ("" = the only one signed in). */
  tenant: string;
  assetId: string;
}

export interface Entry {
  id: string;
  name: string;
  folder: string;
  protocol: Protocol;
  address: string;
  port: number;
  targetUser: string;
  domain: string;
  networkName: string;
  description: string;
  /** PAM tenant to connect through ("" = the only one signed in). */
  tenant?: string;
}

export interface Settings {
  lastUsername: string;
  tenantSubdomain: string;
  identityUrl: string;
  rdpMode: 'password' | 'rdpfile';
  rdpClient: 'embedded' | 'external';
  freerdpPath: string;
  freerdpExtraArgs: string;
  rdpGatewayHost: string;
  rdpFullscreen: boolean;
  rdpWidth: number;
  rdpHeight: number;
  rdpDynamicResolution: boolean;
  rdpClipboard: boolean;
  rdpIgnoreCert: boolean;
  rdpElevated: boolean;
  rdpCodec: 'rfx' | 'h264';
  rdpNla: boolean;
  rdpLightProfile: boolean;
  rdpNoHiDpi: boolean;
  rdpResolution: string;
  rdpKeyboard: 'scancode' | 'unicode';
  rdpKeyboardLayout: string;
  rdpDropFolder: boolean;
  rdpDropDir: string;
  rdpDrives: Drive[] | null;
  sshMode: 'embedded' | 'external';
  sshEngine: 'openssh' | 'native';
  sshPath: string;
  sshTerminal: string;
  terminalFontSize: number;
  terminalFont: string;
  /** "" follows the application theme; otherwise a built-in or custom theme ID. */
  terminalTheme: string;
  terminalThemes: CustomTheme[] | null;
  diagnostics: boolean;
  dbDefaultDatabase: string;
  dbSslMode: string;
  dbMaxRows: number;
  psqlPath: string;
  /** mysql client of the CLI tabs (MySQL / MariaDB). */
  mysqlPath: string;
  language: string;
  theme: 'dark' | 'light';
  groupBy: 'domain' | 'platform' | 'access' | 'network' | 'none';
  /** Closing the main window keeps the application in the system tray. */
  closeToTray: boolean;
  /** The "still running in the background" notice is not shown any more. */
  trayNoticeDismissed: boolean;
}

export interface TenantInfo {
  key: string;
  username: string;
  subdomain: string;
  platformDomain: string;
  expiresAt: string;
}

export interface AppState {
  loggedIn: boolean;
  /** Signed-in PAM tenants, in sign-in order. */
  tenants: TenantInfo[];
  username: string;
  subdomain: string;
  platformDomain: string;
  expiresAt: string;
  version: string;
  os: string;
  freerdp: string;
  freerdpError: string;
  language: string;
  dbDev?: boolean;
  dbDevAutopilot?: boolean;
  rdpEmbedded: boolean;
  benchUrl?: string;
}

export interface Mechanism {
  id: string;
  name: string;
  label: string;
}

export interface AuthStep {
  kind: 'mechanisms' | 'password' | 'answer' | 'waiting' | 'idp' | 'done' | 'error';
  prompt?: string;
  message?: string;
  mechanisms?: Mechanism[];
  mechanism?: Mechanism;
  generatedValue?: string;
  canAnswer?: boolean;
  url?: string;
}

export interface ConnectResult {
  action: 'rdp' | 'rdp-embedded' | 'ssh-external' | 'ssh-embedded' | 'db';
  url: string;
  sessionId: string;
  name: string;
}

export interface ExternalSession {
  id: string;
  connectionId: string;
  name: string;
  protocol: string;
  target: string;
  startedAt: string;
  pid: number;
}

export interface RdpExit {
  id: string;
  name: string;
  exitCode: number;
  output: string;
}

export interface RdpStateEvent {
  id: string;
  state: 'connecting' | 'connected' | 'closed';
  message: string;
}

export interface ViewerInfo {
  sessionId: string;
  url: string;
  title: string;
  width: number;
  height: number;
}

export interface ConnectionInfo {
  protocol: Protocol;
  gateway: string;
  host: string;
  port: number;
  username: string;
  command: string;
}

export interface Drive {
  name: string;
  path: string;
}

export type FileSide = 'local' | 'remote';

export interface FileEntry {
  name: string;
  path: string;
  dir: boolean;
  link: boolean;
  size: number;
  mode: string;
  modTime: number;
}

export interface Listing {
  path: string;
  parent: string;
  entries: FileEntry[] | null;
}

export interface Transfer {
  id: string;
  tabId: string;
  direction: 'upload' | 'download';
  label: string;
  destDir: string;
  done: number;
  total: number;
  current: string;
  state: 'queued' | 'running' | 'done' | 'error' | 'canceled';
  error?: string;
}

export interface DropResult {
  count: number;
  dir: string;
  share: string;
}

const cast = <T,>(p: Promise<unknown>) => p as Promise<T>;

export const api = {
  state: () => cast<AppState>(Go.GetState()),
  settings: () => cast<Settings>(Go.GetSettings()),
  defaultSettings: () => cast<Settings>(Go.GetDefaultSettings()),
  saveSettings: (s: Settings) => Go.SaveSettings(s as never),
  detectFreeRDP: (path: string) => Go.DetectFreeRDP(path),
  browseFile: (title: string) => Go.BrowseFile(title),

  authStart: (user: string, password: string, subdomain: string, identityUrl: string) =>
    cast<AuthStep>(Go.AuthStart(user, password, subdomain, identityUrl)),
  authSelect: (id: string) => cast<AuthStep>(Go.AuthSelect(id)),
  authAnswer: (answer: string) => cast<AuthStep>(Go.AuthAnswer(answer)),
  authCancel: () => Go.AuthCancel(),
  logout: () => Go.Logout(),
  logoutTenant: (key: string) => Go.LogoutTenant(key),

  connections: (refresh: boolean) => cast<Connection[]>(Go.ListConnections(refresh)),
  saveEntry: (e: Entry) => cast<Entry>(Go.SaveEntry(e as never)),
  deleteEntry: (id: string) => Go.DeleteEntry(id),
  toggleFavorite: (id: string) => Go.ToggleFavorite(id),

  connect: (id: string, width: number, height: number, scale: number) => cast<ConnectResult>(Go.Connect(id, width, height, scale)),
  rdpClose: (id: string) => Go.RDPClose(id),
  rdpDetach: (id: string, title: string, w: number, h: number) => Go.RDPDetach(id, title, w, h),
  rdpAttach: (id: string) => Go.RDPAttach(id),
  benchReport: (r: string) => Go.BenchReport(r),
  /** Session of a detached window (its URL: /?viewer=<id>), null in the main window. */
  viewerInfo: () => {
    const id = new URLSearchParams(location.search).get('viewer');
    return id ? cast<ViewerInfo>(Go.ViewerInfo(id)) : Promise.resolve(null);
  },
  /** System tray menu: the open tabs and the favorites. */
  setTray: (state: { sessions: { id: string; label: string }[]; favorites: { id: string; label: string }[] }) => Go.SetTray(state),
  connectionInfo: (id: string) => cast<ConnectionInfo>(Go.GetConnectionInfo(id)),
  mfaPassword: (tenant: string) => Go.GetMFAPassword(tenant),
  saveMfaKey: (tenant: string) => Go.SaveMFASSHKey(tenant),

  sshStart: (tab: string, conn: string, cols: number, rows: number) => Go.SSHStart(tab, conn, cols, rows),
  sshWrite: (tab: string, data: string) => Go.SSHWrite(tab, data),
  sshResize: (tab: string, cols: number, rows: number) => Go.SSHResize(tab, cols, rows),
  sshClose: (tab: string) => Go.SSHClose(tab),

  sftpOpen: (tab: string, conn: string) => cast<{ localHome: string; remoteHome: string }>(Go.SFTPOpen(tab, conn)),
  sftpClose: (tab: string) => Go.SFTPClose(tab),
  filesList: (tab: string, side: FileSide, dir: string) => cast<Listing>(Go.FilesList(tab, side, dir)),
  filesMkdir: (tab: string, side: FileSide, dir: string, name: string) => Go.FilesMkdir(tab, side, dir, name),
  filesRename: (tab: string, side: FileSide, path: string, name: string) => Go.FilesRename(tab, side, path, name),
  filesDelete: (tab: string, side: FileSide, paths: string[]) => Go.FilesDelete(tab, side, paths),
  filesOpenLocal: (path: string) => Go.FilesOpenLocal(path),
  filesTransfer: (tab: string, direction: 'upload' | 'download', sources: string[], destDir: string) =>
    cast<Transfer>(Go.FilesTransfer(tab, direction, sources, destDir)),
  filesCancel: (id: string) => Go.FilesCancel(id),
  rdpDropFiles: (paths: string[]) => cast<DropResult>(Go.RDPDropFiles(paths)),
  openDropFolder: () => Go.OpenDropFolder(),
  browseFolder: (title: string) => Go.BrowseFolder(title),
  openLogsFolder: () => Go.OpenLogsFolder(),
  clearLogs: () => Go.ClearLogs(),
  createDiagnosticReport: () => Go.CreateDiagnosticReport(),
  keyboardInfo: () => cast<{ layouts: { id: number; name: string }[]; detected: number }>(Go.GetKeyboardInfo()),

  sessions: () => cast<ExternalSession[]>(Go.ListSessions()),
  killSession: (id: string) => Go.KillSession(id),

  copy: (text: string) => Clipboard.SetText(text),
  clipboardText: () => Clipboard.Text(),
  /** Listens to an event of the application; Go sends its arguments as one array. */
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  on: (name: string, cb: (...args: any[]) => void) => Events.On(name, (ev) => cb(...((ev.data as unknown[]) ?? []))),
};

export function errorMessage(e: unknown): string {
  if (typeof e === 'string') return e;
  if (e instanceof Error) return e.message;
  return String(e);
}
