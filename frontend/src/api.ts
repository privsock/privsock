// Typed facade over the Wails bindings generated from app.go.
import { Clipboard, Events } from '@wailsio/runtime';
import * as Go from '../bindings/privsock/internal/app/app';
import type * as M from '../bindings/privsock/internal/app/models';
import type * as Files from '../bindings/privsock/internal/files/models';
import type * as Launch from '../bindings/privsock/internal/launch/models';
import type * as Pam from '../bindings/privsock/internal/pam/models';
import type * as Store from '../bindings/privsock/internal/store/models';
import type { CustomTheme } from './terminal/themes';

/** psm: a vaulted account that only opens through PSM (website, application…: no gateway protocol). */
export type Protocol = 'rdp' | 'ssh' | 'postgres' | 'mysql' | 'oracle' | 'psm';

/** Database protocols (opened in a database tab). */
export const isDatabase = (p: Protocol) => p === 'postgres' || p === 'mysql' || p === 'oracle';

/**
 * A generated binding type with some fields narrowed (Go strings to the
 * values the backend sends, nullable lists to lists). Only existing fields
 * can be narrowed, to a type assignable to the generated one: a field renamed
 * or retyped in Go breaks the build here instead of at run time.
 */
type Narrow<T, O extends { [K in keyof O]: K extends keyof T ? T[K] : never }> = Omit<T, keyof O> & O;

/** Merged view of a PAM asset or a local entry. */
/**
 * Where the PAM network of a connection comes from: the target ("portal": the
 * portal asset, or the local entry's own field), chosen on this computer
 * ("override"), the tenant's default ("default"), none ("").
 */
export type NetworkSource = 'portal' | 'override' | 'default' | '';

/**
 * What the approval of a vaulted account is for, from the vault ("": not
 * known yet or not asked; "password": showing the password only).
 */
export type ApprovalScope = '' | 'none' | 'password' | 'connect';

export type Connection = Narrow<M.Connection, { source: 'pam' | 'local'; protocol: Protocol; networkSource: NetworkSource; approvalScope: ApprovalScope }>;

/** PAM network of a tenant, with the connector pools it is assigned to. */
export type PamNetwork = Narrow<Pam.Network, { pools: string[] }>;

/** Vaulted account of the portal (account ID <safe>_<account>). */
export const isVaultedAccount = (c: Connection) => c.source === 'pam' && c.accessMethod === 'vaulted' && /^[0-9]+_[0-9]+$/.test(c.assetId);

/** What the vault says of a vaulted account: the components it offers the user (default first), what its approval is for. */
export type ConnectionDetails = Narrow<M.ConnectionDetails, { psmComponents: Pam.PSMComponent[]; approvalScope: ApprovalScope; remoteMachines: string[] }>;
export type PSMComponent = Pam.PSMComponent;

/**
 * Vaulted account of the portal that can be opened through PSM: RDP and SSH
 * targets (the platform's components are looked up when unknown), and any
 * account with session components of its own (PSM-only ones included).
 */
export const canUsePSM = (c: Connection) =>
  isVaultedAccount(c) &&
  (c.protocol === 'rdp' || c.protocol === 'ssh' || c.protocol === 'psm' || (c.psmComponents?.length ?? 0) > 0);

/** Progress of the fetch of a tenant's portal (event "inventory:progress"). */
export interface InventoryProgress {
  tenant: string;
  /** Portal assets read so far. */
  read: number;
  done: boolean;
}

/** Connection defined locally (tenant "": the only one signed in; service "": asked when connecting). */
export type Entry = Narrow<Store.Entry, { protocol: Protocol }>;

export type Drive = Store.Drive;

export type Settings = Narrow<
  Store.Settings,
  {
    rdpMode: 'password' | 'rdpfile';
    rdpClient: 'embedded' | 'external';
    rdpCodec: 'rfx' | 'h264';
    rdpKeyboard: 'scancode' | 'unicode';
    sshMode: 'embedded' | 'external';
    sshEngine: 'openssh' | 'native';
    theme: 'dark' | 'light';
    groupBy: 'domain' | 'platform' | 'access' | 'network' | 'none';
    terminalThemes: CustomTheme[] | null;
    proxyMode: ProxyMode;
  }
>;

/** Network proxy: the system's (default), a manual one, or none. */
export type ProxyMode = 'system' | 'manual' | 'none';
/** Result of a proxy test (CheckProxy). */
export type ProxyCheck = Narrow<M.ProxyCheck, { source: 'manual' | 'system' | 'pac' | 'environment' | 'bypass' | 'none' | 'local' }>;

export type TenantInfo = M.TenantInfo;

/** Session summary; tenants is never null here (an empty list when signed out). */
export type AppState = Narrow<M.AppState, { tenants: TenantInfo[] }>;

export type Mechanism = Pam.Mechanism;

export type AuthStep = Narrow<Pam.Step, { kind: 'mechanisms' | 'password' | 'answer' | 'new_password' | 'waiting' | 'idp' | 'done' | 'error' }>;

/**
 * Result of opening a connection. psm-tab: url is the HTML5 gateway; window:
 * the session shows in its own window (otherwise the tab offers the browser).
 */
export type ConnectResult = Narrow<M.ConnectResult, { action: 'rdp' | 'rdp-embedded' | 'ssh-external' | 'ssh-embedded' | 'db' | 'psm-tab' }>;

/** External client process (FreeRDP, terminal). */
export type ExternalSession = Launch.Session;

/** Payload of the "rdp:exit" event. */
export interface RdpExit {
  id: string;
  name: string;
  exitCode: number;
  output: string;
}

/** Payload of the "rdp:state" event. */
export interface RdpStateEvent {
  id: string;
  state: 'connecting' | 'connected' | 'closed';
  message: string;
}

/** Kind of a detached window: remote desktop, terminal (SSH or database client), database tab. */
export type DetachKind = 'rdp' | 'ssh' | 'db';
export type ViewerInfo = Narrow<M.ViewerInfo, { kind: DetachKind }>;
const DETACH_KINDS: readonly DetachKind[] = ['rdp', 'ssh', 'db'];
const toViewerInfo = (v: M.ViewerInfo): ViewerInfo => ({ ...v, kind: DETACH_KINDS.find((k) => k === v.kind) ?? 'rdp' });

/** Recent output of a terminal session (base64) and its offset (see "ssh:data"). */
export type SSHScrollback = M.SSHScrollback;

export type ConnectionInfo = Narrow<M.ConnectionInfo, { protocol: Protocol }>;

export type KeyboardInfo = Narrow<M.KeyboardInfo, { layouts: Launch.KeyboardLayout[] }>;

export type FileSide = 'local' | 'remote';

export type FileEntry = Files.Entry;

export type Listing = M.Listing;

export type Transfer = Narrow<M.Transfer, { direction: 'upload' | 'download'; state: 'queued' | 'running' | 'done' | 'error' | 'canceled' }>;

export type DropResult = M.DropResult;

/** Access request (dual control) statuses and sources, as normalized by the backend. */
export type AccessStatus = 'pending' | 'approved' | 'rejected' | 'expired' | 'canceled' | 'failed' | 'unknown';
export type AccessSource = 'vault' | 'zsp';
const ACCESS_STATUSES: readonly AccessStatus[] = ['pending', 'approved', 'rejected', 'expired', 'canceled', 'failed', 'unknown'];

/** Access request of the user (vault: vaulted accounts; zsp: zero standing privileges machines). */
export type AccessRequest = Narrow<M.AccessRequest, { source: AccessSource; status: AccessStatus; approvers: string[]; details: Record<string, string> }>;
export type AccessRequestList = Narrow<M.AccessRequestList, { requests: AccessRequest[]; errors: string[] }>;
export type AccessRequestInput = M.AccessRequestInput;
/** Question of the platform's request form (ZSP machines). */
export type AccessFormField = Narrow<Pam.FormField, { choices: string[] }>;
export type AccessForm = Narrow<M.AccessForm, { kind: AccessSource; ticketingSystems: string[]; fields: AccessFormField[] }>;

const accessSource = (s: string): AccessSource => (s === 'zsp' ? 'zsp' : 'vault');
const toAccessRequest = (r: M.AccessRequest): AccessRequest => ({
  ...r,
  source: accessSource(r.source),
  status: ACCESS_STATUSES.find((x) => x === r.status) ?? 'unknown',
  approvers: r.approvers ?? [],
  details: Object.fromEntries(Object.entries(r.details ?? {}).flatMap(([k, v]) => (v === undefined ? [] : [[k, v]]))),
});
const toAccessList = (l: M.AccessRequestList): AccessRequestList => ({ requests: (l.requests ?? []).map(toAccessRequest), errors: l.errors ?? [] });
const toAccessForm = (f: M.AccessForm): AccessForm => ({
  ...f,
  kind: accessSource(f.kind),
  ticketingSystems: f.ticketingSystems ?? [],
  fields: (f.fields ?? []).map((x) => ({ ...x, choices: x.choices ?? [] })),
});

/** Section of a custom view: connection IDs in their manual order. */
export type ViewSection = Narrow<Store.ViewSection, { items: string[] }>;

/** Custom view of the sidebar (sections in their manual order). */
export type CustomView = Narrow<Store.View, { sections: ViewSection[] }>;

/** Null lists of a view (older or hand-edited configuration) as empty ones. */
const toView = (v: Store.View): CustomView => ({ ...v, sections: (v.sections ?? []).map((s) => ({ ...s, items: s.items ?? [] })) });

// Narrowing of the values returned by Go (checked against the generated types,
// see Narrow): the backend only sends the listed values.
const asSettings = (s: Store.Settings) => s as Settings;
const asConnectResult = (r: M.ConnectResult) => r as ConnectResult;
const asAuthStep = (s: Pam.Step) => s as AuthStep;

export const api = {
  state: () => Go.GetState().then((s): AppState => ({ ...s, tenants: s.tenants ?? [] })),
  settings: () => Go.GetSettings().then(asSettings),
  defaultSettings: () => Go.GetDefaultSettings().then(asSettings),
  saveSettings: (s: Settings) => Go.SaveSettings(s satisfies Store.Settings),
  detectFreeRDP: (path: string) => Go.DetectFreeRDP(path),
  checkProxy: (mode: ProxyMode, url: string, bypass: string, target: string) =>
    Go.CheckProxy(mode, url, bypass, target) as Promise<ProxyCheck>,
  proxyTarget: () => Go.ProxyTarget(),
  browseFile: (title: string) => Go.BrowseFile(title),

  authStart: (user: string, password: string, subdomain: string, identityUrl: string) => Go.AuthStart(user, password, subdomain, identityUrl).then(asAuthStep),
  authSelect: (id: string) => Go.AuthSelect(id).then(asAuthStep),
  authAnswer: (answer: string) => Go.AuthAnswer(answer).then(asAuthStep),
  authCancel: () => Go.AuthCancel(),
  logout: () => Go.Logout(),
  logoutTenant: (key: string) => Go.LogoutTenant(key),

  connections: (refresh: boolean) => Go.ListConnections(refresh).then((l) => (l ?? []) as Connection[]),
  saveEntry: (e: Entry) => Go.SaveEntry(e satisfies Store.Entry).then((r) => r as Entry),
  deleteEntry: (id: string) => Go.DeleteEntry(id),
  toggleFavorite: (id: string) => Go.ToggleFavorite(id),
  /** PAM networks of a tenant; may be refused to end users (the UI then takes free text). */
  listNetworks: (tenant: string) => Go.ListNetworks(tenant).then((l): PamNetwork[] => (l ?? []).map((n) => ({ ...n, pools: n.pools ?? [] }))),
  /** Network of a connection chosen on this computer ("" clears it); a local entry gets it in its own field. */
  setNetworkOverride: (connectionId: string, network: string) => Go.SetNetworkOverride(connectionId, network),
  /** Default network of a tenant's targets without one ("" removes it). */
  setDefaultNetwork: (tenant: string, network: string) => Go.SetDefaultNetwork(tenant, network),
  listViews: () => Go.ListViews().then((l) => (l ?? []).map(toView)),
  /** Creates (id "") or replaces a view; returns it as saved (IDs generated, names trimmed). */
  saveView: (v: CustomView) => Go.SaveView(v satisfies Store.View).then(toView),
  deleteView: (id: string) => Go.DeleteView(id),
  /** Remembers the view of the sidebar ("" = every target). */
  setCurrentView: (id: string) => Go.SetCurrentView(id),

  /** machine: the machine a domain account logs on to (ConnectionDetails.chooseMachine), '' = its address. */
  connect: (id: string, machine: string, width: number, height: number, scale: number) => Go.ConnectTo(id, machine, width, height, scale).then(asConnectResult),
  /**
   * Opens a vaulted account through PSM in the tab tabId: the HTML5 gateway
   * (reason: justification, when required; component: one of
   * Connection.psmComponents, '' = the default).
   */
  connectPSM: (tabId: string, id: string, reason: string, component: string) => Go.ConnectPSM(tabId, id, reason, component).then(asConnectResult),
  /** PSM on a chosen machine (a domain account, '' = its address) and/or with a ticket of one of the connection's ticketing systems. */
  connectPSMTicket: (tabId: string, id: string, reason: string, component: string, machine: string, ticketingSystem: string, ticketId: string) =>
    Go.ConnectPSMTicket(tabId, id, reason, component, machine, ticketingSystem, ticketId).then(asConnectResult),
  /** No session window: opens the PSM session of the tab in the browser (its request, once). */
  psmOpenInBrowser: (tabId: string) => Go.PSMOpenInBrowser(tabId),
  /** What the vault says of a vaulted account (cached a minute by the backend). */
  connectionDetails: (id: string) => Go.ConnectionDetails(id) as Promise<ConnectionDetails>,
  /** Brings the session window of a PSM tab to the front (false: it is closed). */
  psmFocus: (tabId: string) => Go.PSMFocus(tabId),
  /** Ends the PSM session of a tab (closed): its window closes. */
  psmClose: (tabId: string) => Go.PSMClose(tabId),
  /** Access requests (dual control) of every signed-in tenant, and the sources that could not be read. */
  accessRequests: () => Go.ListAccessRequests().then(toAccessList),
  accessRequestForm: (connectionId: string) => Go.AccessRequestForm(connectionId).then(toAccessForm),
  requestAccess: (connectionId: string, input: AccessRequestInput) => Go.RequestAccess(connectionId, input).then(toAccessRequest),
  cancelAccessRequest: (r: Pick<AccessRequest, 'tenant' | 'source' | 'id'>, reason: string) => Go.CancelAccessRequest(r.tenant, r.source, r.id, reason),
  rdpClose: (id: string) => Go.RDPClose(id),
  rdpDetach: (id: string, title: string, w: number, h: number) => Go.RDPDetach(id, title, w, h),
  rdpAttach: (id: string) => Go.RDPAttach(id),
  benchReport: (r: string) => Go.BenchReport(r),
  /**
   * Session of a detached window (its URL: /?viewer=<id> for a remote
   * desktop, /?detached=<kind>&session=<id> otherwise), null in the main window.
   */
  viewerInfo: (): Promise<ViewerInfo | null> => {
    const q = new URLSearchParams(location.search);
    const id = q.get('viewer') || (q.get('detached') ? q.get('session') : null);
    return id ? Go.ViewerInfo(id).then(toViewerInfo) : Promise.resolve(null);
  },
  /** Shows a terminal or a database tab in its own window (no reconnection); "session:attached" when it closes. */
  sessionDetach: (kind: 'ssh' | 'db', id: string, title: string, protocol: string, w: number, h: number) => Go.SessionDetach(kind, id, title, protocol, w, h),
  /** Closes the detached window of a session: its tab shows it again. */
  sessionAttach: (id: string) => Go.SessionAttach(id),
  /** Brings the detached window of a session forward; false when it is not detached. */
  focusDetached: (id: string) => Go.FocusDetached(id),
  /** System tray menu: the open tabs and the favorites. */
  setTray: (state: { sessions: M.TrayItem[]; favorites: M.TrayItem[] }) => Go.SetTray(state satisfies M.TrayState),
  connectionInfo: (id: string) => Go.GetConnectionInfo(id).then((i) => i as ConnectionInfo),
  /** MFA caching password (DPA-RDP) for an RDP connection: fetched on request, never kept. */
  connectionMfaPassword: (connectionId: string) => Go.ConnectionMFAPassword(connectionId),
  /** Database MFA caching token (DPA-DB) for a PostgreSQL or MySQL connection. */
  connectionMfaDbToken: (connectionId: string) => Go.ConnectionMFADBToken(connectionId),
  /** Saves the MFA caching SSH key of an SSH connection's tenant (path, "" when canceled). */
  saveConnectionMfaKey: (connectionId: string) => Go.SaveConnectionMFASSHKey(connectionId),
  /** "Don't ask again" of the close confirmation (settings:changed follows). */
  setConfirmCloseSession: (on: boolean) => Go.SetConfirmCloseSession(on),

  sshStart: (tab: string, conn: string, cols: number, rows: number) => Go.SSHStart(tab, conn, cols, rows),
  sshWrite: (tab: string, data: string) => Go.SSHWrite(tab, data),
  sshResize: (tab: string, cols: number, rows: number) => Go.SSHResize(tab, cols, rows),
  sshClose: (tab: string) => Go.SSHClose(tab),
  /** Recent output of a running terminal session (a window attaching to it). */
  sshScrollback: (tab: string): Promise<SSHScrollback> => Go.SSHScrollback(tab),
  /** Snapshot of a database tab's interface while it moves between windows ("" forgets it). */
  dbTabStateSet: (tab: string, state: string) => Go.DBTabStateSet(tab, state),
  dbTabStateGet: (tab: string) => Go.DBTabStateGet(tab),
  /** Asks the main window to open the command-line client of a database tab (from a detached window). */
  dbOpenCLI: (tab: string, db: string) => Go.DBOpenCLI(tab, db),

  sftpOpen: (tab: string, conn: string) => Go.SFTPOpen(tab, conn),
  sftpClose: (tab: string) => Go.SFTPClose(tab),
  filesList: (tab: string, side: FileSide, dir: string) => Go.FilesList(tab, side, dir),
  filesMkdir: (tab: string, side: FileSide, dir: string, name: string) => Go.FilesMkdir(tab, side, dir, name),
  filesRename: (tab: string, side: FileSide, path: string, name: string) => Go.FilesRename(tab, side, path, name),
  filesDelete: (tab: string, side: FileSide, paths: string[]) => Go.FilesDelete(tab, side, paths),
  filesOpenLocal: (path: string) => Go.FilesOpenLocal(path),
  filesTransfer: (tab: string, direction: Transfer['direction'], sources: string[], destDir: string) =>
    Go.FilesTransfer(tab, direction, sources, destDir).then((x) => x as Transfer),
  filesCancel: (id: string) => Go.FilesCancel(id),
  rdpDropFiles: (paths: string[]) => Go.RDPDropFiles(paths),
  openDropFolder: () => Go.OpenDropFolder(),
  browseFolder: (title: string) => Go.BrowseFolder(title),
  openLogsFolder: () => Go.OpenLogsFolder(),
  clearLogs: () => Go.ClearLogs(),
  createDiagnosticReport: () => Go.CreateDiagnosticReport(),
  keyboardInfo: () => Go.GetKeyboardInfo().then((k): KeyboardInfo => ({ ...k, layouts: k.layouts ?? [] })),

  sessions: () => Go.ListSessions().then((l) => l ?? []),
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
