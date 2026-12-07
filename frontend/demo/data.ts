// Fictional inventory of the demo: two tenants on example.com / example.net,
// Windows (RDP), Linux (SSH) and database targets, local entries, a custom
// view, access requests and PAM networks. No real host, company or person.
import { ago, now, scene, theme } from './scene';

type Proto = 'rdp' | 'ssh' | 'postgres' | 'mysql' | 'oracle';

export interface DemoConnection {
  id: string;
  source: 'pam' | 'local';
  tenant: string;
  assetId: string;
  service: string;
  name: string;
  protocol: Proto;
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
  requireReason: boolean;
  approvalStatus: string;
  ticketingSystems: string[] | null;
  networkSource: string;
}

let seq = 100;
function pam(tenant: string, name: string, protocol: Proto, o: Partial<DemoConnection> = {}): DemoConnection {
  const vaulted = o.accessMethod !== 'zsp';
  const assetId = o.assetId ?? (vaulted ? `${12 + (seq % 7)}_${seq++}` : `a${(seq++).toString(16)}-zsp`);
  const domain = tenant === 'acme' ? 'acme.example.com' : 'globex.example.net';
  const platformType = protocol === 'rdp' ? 'Windows' : protocol === 'ssh' ? 'Linux' : 'Database';
  const platformId =
    { rdp: 'WinDomainServer', ssh: 'UnixSSH', postgres: 'PostgreSQL', mysql: 'MySQL', oracle: 'Oracle' }[protocol];
  return {
    id: `pam:${tenant}:${assetId}`,
    source: 'pam',
    tenant,
    assetId,
    service: '',
    name,
    protocol,
    address: `${name}.${protocol === 'rdp' ? 'corp' : protocol === 'ssh' ? 'prod' : 'data'}.${domain}`,
    port: 0,
    targetUser: vaulted ? (protocol === 'rdp' ? 'adm-ops' : protocol === 'ssh' ? 'deploy' : 'app_owner') : '',
    domain: protocol === 'rdp' ? `CORP.${domain.toUpperCase()}` : '',
    networkName: '',
    accessMethod: vaulted ? 'vaulted' : 'zsp',
    platformId,
    platformType,
    osType: protocol === 'rdp' ? 'Windows' : protocol === 'ssh' ? 'Linux' : '',
    folder: '',
    description: '',
    favorite: false,
    lastUsed: '',
    requireReason: false,
    approvalStatus: 'Not_Required',
    ticketingSystems: null,
    networkSource: '',
    ...o,
  };
}

function local(name: string, protocol: Proto, address: string, folder: string, o: Partial<DemoConnection> = {}): DemoConnection {
  return {
    ...pam('', name, protocol, o),
    id: `local:${name}`,
    source: 'local',
    tenant: 'acme',
    assetId: '',
    address,
    folder,
    accessMethod: 'local',
    platformId: '',
    platformType: '',
    targetUser: o.targetUser ?? '',
    domain: '',
    ...o,
  };
}

export const connections: DemoConnection[] = [
  // acme — Windows
  pam('acme', 'dc01', 'rdp', { description: 'Domain controller, primary site', lastUsed: ago(60 * 26) }),
  pam('acme', 'dc02', 'rdp', { description: 'Domain controller, secondary site', approvalStatus: 'Approval_Required' }),
  pam('acme', 'fileserver01', 'rdp', { description: 'File shares (departments)', lastUsed: ago(60 * 50) }),
  pam('acme', 'jump-win01', 'rdp', { description: 'Administration jump host', favorite: true, lastUsed: ago(12), networkName: 'paris-dc', networkSource: 'portal' }),
  pam('acme', 'app-billing01', 'rdp', { description: 'Billing application server', approvalStatus: 'Pending', requireReason: true }),
  pam('acme', 'print01', 'rdp', { accessMethod: 'zsp', description: 'Print server' }),
  // acme — Linux
  pam('acme', 'web01', 'ssh', { description: 'Front web server (nginx)', favorite: true, lastUsed: ago(3) }),
  pam('acme', 'web02', 'ssh', { description: 'Front web server (nginx)', lastUsed: ago(60 * 5) }),
  pam('acme', 'api01', 'ssh', { description: 'Public API', lastUsed: ago(60 * 2) }),
  pam('acme', 'batch01', 'ssh', { accessMethod: 'zsp', description: 'Nightly jobs' }),
  pam('acme', 'bastion01', 'ssh', { accessMethod: 'zsp', description: 'Bastion, operations network', networkName: 'lyon-ops', networkSource: 'override' }),
  pam('acme', 'k8s-node01', 'ssh', { description: 'Container cluster node', approvalStatus: 'Approval_Required' }),
  pam('acme', 'monitoring01', 'ssh', { description: 'Metrics and alerting' }),
  pam('acme', 'backup01', 'ssh', { description: 'Backup server', lastUsed: ago(60 * 75) }),
  // acme — databases
  pam('acme', 'pg-orders', 'postgres', { description: 'Orders (PostgreSQL 16)', favorite: true, lastUsed: ago(25) }),
  pam('acme', 'pg-analytics', 'postgres', { description: 'Reporting warehouse' }),
  pam('acme', 'mysql-crm', 'mysql', { description: 'Customer relationship (MySQL 8.4)', lastUsed: ago(60 * 30) }),
  pam('acme', 'mariadb-wiki', 'mysql', { description: 'Internal wiki (MariaDB 11)', platformId: 'MariaDB' }),
  pam('acme', 'ora-erp', 'oracle', { description: 'ERP (Oracle 19c)', favorite: true, lastUsed: ago(60 * 8) }),
  pam('acme', 'ora-finance', 'oracle', { description: 'Finance ledger', requireReason: true }),
  // globex
  pam('globex', 'build01', 'ssh', { description: 'CI build agent', lastUsed: ago(60 * 3) }),
  pam('globex', 'artifacts01', 'ssh', { accessMethod: 'zsp', description: 'Package repository' }),
  pam('globex', 'win-lab01', 'rdp', { accessMethod: 'zsp', description: 'Test lab' }),
  pam('globex', 'pg-staging', 'postgres', { description: 'Staging database' }),
  // local entries
  local('test-vm01', 'ssh', '192.0.2.41', 'Lab', { targetUser: 'admin', description: 'Disposable test machine' }),
  local('pg-local', 'postgres', '192.0.2.50', 'Lab', { targetUser: 'postgres' }),
];

export const byName = (name: string) => connections.find((c) => c.name === name)!;
export const byId = (id: string) => connections.find((c) => c.id === id);

// ------------------------------------------------------------------ tenants

const hour = 3600_000;
export const tenants = [
  { key: 'acme', username: 'alex.morgan@acme.example.com', subdomain: 'acme', platformDomain: 'example.com', expiresAt: new Date(now + 0.2 * hour).toISOString(), renewedAt: ago(2), sessionExpired: false },
  { key: 'globex', username: 'alex.morgan@globex.example.net', subdomain: 'globex', platformDomain: 'example.net', expiresAt: new Date(now + 0.2 * hour).toISOString(), renewedAt: ago(4), sessionExpired: false },
];

export function appState() {
  const signedIn = scene !== 'login';
  return {
    loggedIn: signedIn,
    tenants: signedIn ? tenants : [],
    username: signedIn ? tenants[0].username : '',
    subdomain: signedIn ? 'acme' : '',
    platformDomain: signedIn ? 'example.com' : '',
    expiresAt: signedIn ? tenants[0].expiresAt : '',
    version: 'v1.5.0',
    os: 'darwin',
    freerdp: '',
    rdpEmbedded: true,
    language: 'en',
    freerdpError: '',
  };
}

// ------------------------------------------------------------------ settings

export const settings = {
  lastUsername: 'alex.morgan@acme.example.com',
  tenantSubdomain: '',
  identityUrl: '',
  rdpMode: 'password',
  rdpClient: 'embedded',
  freerdpPath: '',
  freerdpExtraArgs: '',
  rdpGatewayHost: '{subdomain}.rdp.{platformDomain}',
  rdpFullscreen: false,
  rdpWidth: 1600,
  rdpHeight: 900,
  rdpDynamicResolution: true,
  rdpClipboard: true,
  rdpIgnoreCert: false,
  rdpElevated: false,
  rdpCodec: 'rfx',
  rdpNla: false,
  rdpLightProfile: false,
  rdpDropFolder: true,
  rdpDropDir: '~/Privsock Transferts',
  rdpDrives: [{ name: 'Projects', path: '~/Projects' }],
  rdpKeyboard: 'scancode',
  rdpKeyboardLayout: '',
  rdpResolution: 'auto',
  rdpNoHiDpi: false,
  sshMode: 'embedded',
  sshEngine: 'openssh',
  sshPath: 'ssh',
  sshTerminal: '',
  terminalFontSize: 13,
  terminalFont: "'SF Mono', Menlo, Consolas, 'DejaVu Sans Mono', monospace",
  terminalTheme: '',
  terminalThemes: [],
  dbDefaultDatabase: 'postgres',
  dbSslMode: 'verify-full',
  dbMaxRows: 500,
  psqlPath: 'psql',
  mysqlPath: 'mysql',
  oraclePath: 'sqlplus',
  psmMode: 'html5',
  psmComponentRdp: 'PSM-RDP',
  psmComponentSsh: 'PSM-SSH',
  diagnostics: false,
  language: '',
  theme,
  groupBy: 'platform',
  closeToTray: true,
  trayNoticeDismissed: true,
  confirmCloseSession: true,
  defaultNetworks: { acme: 'paris-dc' },
  currentView: scene === 'views' ? 'view-oncall' : '',
};

// ------------------------------------------------------------------ custom views

const ids = (...names: string[]) => names.map((n) => byName(n).id);
export const views = [
  {
    id: 'view-oncall',
    name: 'On-call',
    sections: [
      { id: 's-front', name: 'Front end', collapsed: false, items: ids('web01', 'web02', 'api01') },
      { id: 's-data', name: 'Data', collapsed: false, items: ids('pg-orders', 'mysql-crm', 'ora-erp') },
      { id: 's-win', name: 'Windows', collapsed: false, items: ids('jump-win01', 'dc01', 'fileserver01') },
      { id: 's-ops', name: 'Operations', collapsed: false, items: ids('bastion01', 'monitoring01', 'backup01', 'batch01') },
    ],
  },
  {
    id: 'view-release',
    name: 'Release night',
    sections: [{ id: 's-rel', name: '', collapsed: false, items: ids('build01', 'artifacts01', 'web01', 'pg-orders') }],
  },
];

// ------------------------------------------------------------------ access requests

const inHours = (h: number) => new Date(now + h * hour).toISOString();
export const accessRequests = [
  {
    id: 'REQ-20418', source: 'vault', tenant: 'acme', connectionId: byName('app-billing01').id, target: 'app-billing01', account: 'adm-ops',
    status: 'pending', state: 'Pending', result: '', from: inHours(0.5), to: inHours(4.5), reason: 'Quarterly closing: restart of the billing service (CHG-1182)',
    created: ago(18), approvers: ['Security operations'], details: {},
  },
  {
    id: 'a7f3-91c2', source: 'zsp', tenant: 'acme', connectionId: byName('k8s-node01').id, target: 'k8s-node01', account: '',
    status: 'approved', state: 'Approved', result: '', from: ago(40), to: inHours(2), reason: 'Kernel update on the cluster nodes',
    created: ago(95), approvers: ['Platform team'], details: { Ticket: 'CHG-1175' },
  },
  {
    id: 'REQ-20377', source: 'vault', tenant: 'acme', connectionId: byName('ora-finance').id, target: 'ora-finance', account: 'app_owner',
    status: 'rejected', state: 'Rejected', result: '', from: ago(60 * 26), to: ago(60 * 22), reason: 'Data fix requested by accounting',
    created: ago(60 * 27), approvers: ['Finance DBA'], details: {},
  },
  {
    id: 'REQ-20301', source: 'vault', tenant: 'acme', connectionId: byName('dc02').id, target: 'dc02', account: 'adm-ops',
    status: 'expired', state: 'Expired', result: '', from: ago(60 * 72), to: ago(60 * 70), reason: 'Group policy review',
    created: ago(60 * 73), approvers: ['Security operations'], details: {},
  },
];

export const networks: Record<string, { id: string; name: string; pools: string[] }[]> = {
  acme: [
    { id: 'n1', name: 'paris-dc', pools: ['paris-connectors'] },
    { id: 'n2', name: 'lyon-ops', pools: ['lyon-connectors'] },
    { id: 'n3', name: 'cloud-eu-west', pools: ['eu-west-a', 'eu-west-b'] },
    { id: 'n4', name: 'dmz', pools: ['dmz-connectors'] },
  ],
  globex: [{ id: 'g1', name: 'lab', pools: ['lab-pool'] }],
};
