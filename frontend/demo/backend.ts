// Fictional backend of the demo: answers the App methods the interface calls
// (by name, see runtime.ts) with the data of data.ts, dbdata.ts, files.ts,
// and pushes the events a real session would (connection stages, terminal
// output, transfers). An unknown method answers null: never an exception.
import { emit } from './runtime';
import { scene } from './scene';
import * as D from './data';
import * as DB from './dbdata';
import * as F from './files';
import { sshOutput } from './terminal';

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
const never = () => new Promise<never>(() => {});
let sessionSeq = 0;
const newId = (p: string) => `${p}-${(++sessionSeq).toString(36)}`;

/** Connection opened by each tab (database dialect, terminal prompt). */
const tabConn = new Map<string, D.DemoConnection>();

const dialectOf = (c?: D.DemoConnection): DB.Dialect => (c?.protocol === 'mysql' ? 'mysql' : c?.protocol === 'oracle' ? 'oracle' : 'postgres');

/** Target of the "stepper" scene: its connection stops at the PAM gateway stage. */
const stuck = (c?: D.DemoConnection) => scene === 'stepper' && c?.name === 'dc01';

/** Emits the connection stages one after the other (until done, or until the gateway when stuck). */
async function stages(key: { tabId?: string; connectionId?: string }, c?: D.DemoConnection) {
  const list = stuck(c) ? ['credentials', 'gateway'] : ['credentials', 'gateway', 'session', 'done'];
  for (const stage of list) {
    emit('connect:stage', { ...key, stage });
    await wait(stuck(c) ? 350 : 60);
  }
}

const utf8Base64 = (s: string) => {
  const bytes = new TextEncoder().encode(s);
  let bin = '';
  for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(bin);
};

const settings = { ...D.settings };

const handlers: Record<string, (...a: any[]) => unknown> = {
  // ---------------------------------------------------------------- state
  GetState: () => D.appState(),
  GetSettings: () => ({ ...settings }),
  GetDefaultSettings: () => ({ ...D.settings }),
  SaveSettings: (s: typeof settings) => void Object.assign(settings, s),
  GetKeyboardInfo: () => ({ layouts: [{ id: 0x040c, name: 'French' }, { id: 0x0409, name: 'US' }, { id: 0x0407, name: 'German' }, { id: 0x0809, name: 'United Kingdom' }], detected: 0x040c }),
  DetectFreeRDP: () => '',

  // ---------------------------------------------------------------- inventory
  ListConnections: async () => {
    await wait(150);
    return D.connections.map((c) => ({ ...c }));
  },
  ListSessions: () => [],
  ToggleFavorite: (id: string) => {
    const c = D.byId(id);
    if (c) c.favorite = !c.favorite;
    return !!c?.favorite;
  },
  ListViews: () => D.views,
  SaveView: (v: unknown) => v,
  ListNetworks: (tenant: string) => D.networks[tenant] ?? [],
  GetConnectionInfo: (id: string) => {
    const c = D.byId(id);
    const t = D.tenants.find((x) => x.key === c?.tenant) ?? D.tenants[0];
    return {
      protocol: c?.protocol ?? 'ssh',
      gateway: `${t.subdomain}.ssh.${t.platformDomain}`,
      host: c?.address ?? '',
      port: 22,
      username: `${t.username}#${t.subdomain}@${c?.targetUser ? c.targetUser + '@' : ''}${c?.address}`,
      command: `ssh -i ~/.ssh/privsock-mfa ${t.username}#${t.subdomain}@${c?.address}@${t.subdomain}.ssh.${t.platformDomain}`,
    };
  },

  // ---------------------------------------------------------------- access requests
  ListAccessRequests: async () => {
    await wait(120);
    return { requests: D.accessRequests, errors: [] };
  },
  AccessRequestForm: (id: string) => ({
    kind: D.byId(id)?.accessMethod === 'zsp' ? 'zsp' : 'vault',
    requireReason: true,
    ticketingSystems: [],
    multiple: true,
    fields: [],
  }),
  RequestAccess: (id: string, input: { reason: string; from: string; to: string }) => ({
    ...D.accessRequests[0], id: 'REQ-20419', connectionId: id, target: D.byId(id)?.name ?? '', reason: input.reason, from: input.from, to: input.to,
  }),

  // ---------------------------------------------------------------- sessions
  ConnectTo: async (id: string, _machine: string, width: number, height: number) => {
    const c = D.byId(id);
    const key = { connectionId: id };
    void stages(key, c);
    if (stuck(c)) return never();
    await wait(250);
    const sessionId = newId(c?.protocol ?? 'tab');
    if (c) tabConn.set(sessionId, c);
    switch (c?.protocol) {
      case 'rdp':
        return { action: 'rdp-embedded', url: `ws://demo.rdp/${sessionId}?w=${width}&h=${height}`, sessionId, name: c.name };
      case 'ssh':
        return { action: 'ssh-embedded', url: '', sessionId, name: c.name };
      default:
        return { action: 'db', url: '', sessionId, name: c?.name ?? '' };
    }
  },
  // PSM: the session window of the real application (a native window) is drawn
  // over the page, showing the demo's static gateway page (psm-gateway.html).
  ConnectPSM: async (tabId: string, id: string) => {
    const c = D.byId(id);
    emit('connect:stage', { tabId, connectionId: id, stage: 'credentials' });
    await wait(300);
    emit('connect:stage', { tabId, connectionId: id, stage: 'gateway' });
    const url = new URL('psm-gateway.html', location.href).href;
    psmWindow(tabId, `${c?.name ?? ''} (PSM)`, url);
    emit('connect:stage', { tabId, connectionId: id, stage: 'done' });
    return { action: 'psm-tab', url, sessionId: tabId, name: c?.name ?? '', window: true };
  },
  PSMOpenInBrowser: () => undefined,
  PSMFocus: (tabId: string) => !!document.getElementById(`demo-psm-${tabId}`),
  PSMClose: (tabId: string) => document.getElementById(`demo-psm-${tabId}`)?.remove(),
  SSHStart: async (tab: string, connectionId: string) => {
    const c = D.byId(connectionId) ?? tabConn.get(tab);
    await stages({ tabId: tab }, c);
    setTimeout(() => {
      const text = sshOutput(c?.name ?? 'web01', c?.targetUser || 'deploy');
      emit('ssh:data', tab, utf8Base64(text), text.length);
    }, 80);
  },
  SFTPOpen: async (tab: string, connectionId: string) => {
    tabConn.set(tab, D.byId(connectionId)!);
    await stages({ tabId: tab });
    setTimeout(() => [...F.transfers(tab)].reverse().forEach((tr) => emit('xfer:update', tr)), 300);
    return F.sftpInfo;
  },
  FilesList: async (_tab: string, side: string, dir: string) => {
    await wait(60);
    return F.listing(side, dir);
  },
  FilesTransfer: (tab: string, direction: string, sources: string[], destDir: string) => ({
    id: newId('x'), tabId: tab, direction, label: sources[0]?.split('/').pop() ?? '', destDir, done: 0, total: 1, current: '', state: 'queued',
  }),

  // ---------------------------------------------------------------- databases
  DBTarget: (id: string) => {
    const c = D.byId(id);
    return { protocol: c?.protocol ?? 'postgres', service: c?.protocol === 'oracle' ? 'ERPPDB' : '' };
  },
  DBOpen: async (tab: string, id: string) => {
    const c = D.byId(id) ?? tabConn.get(tab);
    if (c) tabConn.set(tab, c);
    await stages({ tabId: tab }, c);
    return DB.serverInfo(dialectOf(c), c?.platformId === 'MariaDB');
  },
  DBDatabases: (tab: string) => DB.databases(dialectOf(tabConn.get(tab))),
  DBSchemas: (tab: string, db: string) => DB.schemas(dialectOf(tabConn.get(tab)), db),
  DBObjects: async (tab: string, _db: string, schema: string) => {
    await wait(40);
    return DB.objects(dialectOf(tabConn.get(tab)), schema);
  },
  DBTableDetails: (_tab: string, _db: string, schema: string, table: string) => DB.tableDetails(schema, table),
  DBRoles: () => DB.roles(),
  DBDDL: (_tab: string, _db: string, _kind: string, schema: string, name: string) => DB.ddl(schema, name),
  DBCompletion: () => DB.completion(),
  DBQuery: async (_tab: string, _console: string, _db: string, sql: string) => {
    await wait(180);
    return DB.query(sql);
  },
  DBExec: (_tab: string, _db: string, sql: string) => DB.query(sql),
  DBTableData: async (_tab: string, _db: string, _schema: string, table: string, req: { limit?: number }) => {
    await wait(80);
    return DB.tableData(table, req);
  },
  DBApplyChanges: (_tab: string, _db: string, schema: string, table: string) =>
    `BEGIN;\nUPDATE ${schema}.${table} SET segment = 'enterprise' WHERE id = 10247;\nCOMMIT;`,
  DBBuildSQL: () => '-- generated statement\n',
  DBCommit: () => ({ sets: [], notices: [], txStatus: 'idle', error: null }),
  DBRollback: () => ({ sets: [], notices: [], txStatus: 'idle', error: null }),

  // ---------------------------------------------------------------- misc
  ConnectionMFAPassword: () => 'Xk7#pQ2v-demo-9fLm',
  // Detached window of the "detached" scene (/?viewer=<session>&demo=detached).
  ViewerInfo: (id: string) =>
    scene === 'detached'
      ? { sessionId: id, url: `ws://demo.rdp/${id}?w=${Math.floor(innerWidth * devicePixelRatio)}&h=${Math.floor((innerHeight - 36) * devicePixelRatio)}`, title: 'jump-win01', width: innerWidth, height: innerHeight }
      : null,
};

/** A PSM session window (title bar, the gateway page) over the application. */
function psmWindow(tabId: string, title: string, url: string) {
  document.getElementById(`demo-psm-${tabId}`)?.remove();
  const win = Object.assign(document.createElement('div'), { id: `demo-psm-${tabId}`, className: 'demo-psm-window' });
  const bar = Object.assign(document.createElement('div'), { className: 'demo-psm-title' });
  const lights = Object.assign(document.createElement('div'), { className: 'demo-traffic-lights' });
  lights.append(...[0, 1, 2].map(() => document.createElement('i')));
  bar.append(lights, Object.assign(document.createElement('span'), { textContent: title }));
  win.append(bar, Object.assign(document.createElement('iframe'), { src: url, title }));
  document.body.appendChild(win);
}

export function handle(method: string, args: unknown[]): unknown {
  const h = handlers[method];
  if (!h) return null;
  return h(...args);
}
