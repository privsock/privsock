import { afterEach, describe, expect, it } from 'vitest';
import type { Connection } from './api';
import { setLanguage, t } from './i18n';
import { buildTree, ConnNode, findFolder, folderConnections, FolderNode, matches, ROOT_LOCAL, ROOT_PAM, TreeNode, visibleRows } from './tree';

let seq = 0;
function conn(c: Partial<Connection>): Connection {
  seq++;
  return {
    id: c.id ?? `c${seq}`,
    source: 'pam',
    name: `srv${seq}`,
    protocol: 'ssh',
    address: `10.0.0.${seq}`,
    port: 22,
    targetUser: '',
    domain: '',
    networkName: '',
    networkSource: '',
    accessMethod: 'vaulted',
    platformId: '',
    platformType: '',
    osType: '',
    folder: '',
    description: '',
    favorite: false,
    lastUsed: '',
    tenant: '',
    assetId: '',
    service: '',
    requireReason: false,
    approvalStatus: '',
    ticketingSystems: null,
    psmComponents: null,
    approvalScope: '',
    ...c,
  };
}

const names = (nodes: TreeNode[]) => nodes.map((n) => (n.kind === 'folder' ? `[${n.name}]` : n.conn.name));
const folderOf = (nodes: FolderNode[], id: string) => {
  const f = findFolder(nodes, id);
  if (!f) throw new Error(`no folder ${id}`);
  return f;
};

afterEach(() => setLanguage('fr'));

describe('matches', () => {
  const c = conn({ name: 'Web-Prod-01', address: 'web01.corp.local', targetUser: 'Administrator', domain: 'CORP', platformId: 'WinDomain', networkName: 'dmz', folder: 'Prod/Web' });

  it('matches everything with an empty query', () => {
    expect(matches(c, '')).toBe(true);
  });

  it('is case-insensitive and searches every field', () => {
    for (const q of ['web-prod', 'WEB01.CORP', 'administrator', 'corp', 'windomain', 'DMZ', 'prod/web']) {
      expect(matches(c, q), q).toBe(true);
    }
  });

  it('requires every word of the query, in any order and field', () => {
    expect(matches(c, 'dmz  admin   prod')).toBe(true);
    expect(matches(c, 'dmz staging')).toBe(false);
  });

  it('ignores surrounding blanks', () => {
    expect(matches(c, '   ')).toBe(true);
    expect(matches(c, '  web01 ')).toBe(true);
  });
});

describe('buildTree — all connections', () => {
  const conns = [
    conn({ name: 'beta', domain: 'CORP' }),
    conn({ name: 'Alpha', domain: 'CORP' }),
    conn({ name: 'srv10', domain: 'LAB' }),
    conn({ name: 'srv9', domain: 'LAB' }),
    conn({ name: 'orphan', domain: '' }),
    conn({ name: 'local-db', source: 'local', folder: 'Prod / Databases', accessMethod: 'local', protocol: 'postgres' }),
    conn({ name: 'local-web', source: 'local', folder: 'Prod', accessMethod: 'local' }),
    conn({ name: 'loose', source: 'local', folder: '', accessMethod: 'local' }),
    conn({ name: 'Another', source: 'local', folder: 'Prod/', accessMethod: 'local' }),
  ];

  it('returns the PAM and local roots with total counts', () => {
    const [pam, local] = buildTree(conns, 'domain', 'all', '');
    expect(pam.id).toBe(ROOT_PAM);
    expect(pam.icon).toBe('pam');
    expect(pam.count).toBe(5);
    expect(local.id).toBe(ROOT_LOCAL);
    expect(local.name).toBe('Entrées locales');
    expect(local.count).toBe(4);
  });

  it('groups PAM connections by domain, folders first, names in natural order', () => {
    const [pam] = buildTree(conns, 'domain', 'all', '');
    expect(names(pam.children)).toEqual(['[CORP]', '[LAB]', '[Sans domaine]']);
    expect(names(folderOf([pam], `${ROOT_PAM}/CORP`).children)).toEqual(['Alpha', 'beta']);
    // numeric collation: srv9 before srv10
    expect(names(folderOf([pam], `${ROOT_PAM}/LAB`).children)).toEqual(['srv9', 'srv10']);
    expect(folderOf([pam], `${ROOT_PAM}/LAB`).count).toBe(2);
  });

  it('translates the group of connections without domain', () => {
    setLanguage('en');
    const [pam] = buildTree(conns, 'domain', 'all', '');
    expect(names(pam.children)).toContain('[No domain]');
  });

  it('lists PAM connections flat when not grouped', () => {
    const [pam] = buildTree(conns, 'none', 'all', '');
    expect(names(pam.children)).toEqual(['Alpha', 'beta', 'orphan', 'srv9', 'srv10']);
  });

  it('groups by platform with a fallback from the protocol', () => {
    const list = [
      conn({ name: 'a', platformType: 'Windows Server' }),
      conn({ name: 'b', osType: 'Ubuntu' }),
      conn({ name: 'c', protocol: 'rdp' }),
      conn({ name: 'd', protocol: 'ssh' }),
    ];
    const [pam] = buildTree(list, 'platform', 'all', '');
    expect(names(pam.children)).toEqual(['[Linux / Unix]', '[Ubuntu]', '[Windows]', '[Windows Server]']);
  });

  it('groups by access method and by network', () => {
    const list = [
      conn({ name: 'v', accessMethod: 'vaulted', networkName: 'dmz' }),
      conn({ name: 'z', accessMethod: 'zsp' }),
    ];
    const [byAccess] = buildTree(list, 'access', 'all', '');
    expect(names(byAccess.children)).toEqual(['[Compte vaulté]', `[${t('icons.zero_standing_privileges')}]`]);
    const [byNet] = buildTree(list, 'network', 'all', '');
    expect(names(byNet.children)).toEqual(['[dmz]', '[Réseau par défaut]']);
  });

  it('nests local entries in their folder path, trimming blanks and empty segments', () => {
    const [, local] = buildTree(conns, 'domain', 'all', '');
    expect(names(local.children)).toEqual(['[Prod]', 'loose']);
    const prod = folderOf([local], `${ROOT_LOCAL}/Prod`);
    expect(names(prod.children)).toEqual(['[Databases]', 'Another', 'local-web']);
    expect(prod.count).toBe(3);
    const dbs = folderOf([local], `${ROOT_LOCAL}/Prod/Databases`);
    expect(names(dbs.children)).toEqual(['local-db']);
  });

  it('filters with the search query and recomputes the counts', () => {
    const [pam, local] = buildTree(conns, 'domain', 'all', 'srv');
    expect(pam.count).toBe(2);
    expect(names(pam.children)).toEqual(['[LAB]']);
    expect(local.count).toBe(0);
    expect(local.children).toEqual([]);
  });

  it('does not mutate the input list order', () => {
    const before = conns.map((c) => c.name);
    buildTree(conns, 'domain', 'all', '');
    expect(conns.map((c) => c.name)).toEqual(before);
  });
});

describe('buildTree — favorites and recents', () => {
  it('lists the favorites of both sources, sorted by name', () => {
    const list = [
      conn({ name: 'zeta', favorite: true }),
      conn({ name: 'alpha', favorite: true, source: 'local' }),
      conn({ name: 'mid', favorite: false }),
    ];
    const tree = buildTree(list, 'domain', 'favorites', '');
    expect(tree).toHaveLength(1);
    expect(tree[0].name).toBe('Favoris');
    expect(tree[0].icon).toBe('star');
    expect(names(tree[0].children)).toEqual(['alpha', 'zeta']);
    expect(tree[0].count).toBe(2);
  });

  it('lists the 30 most recently used connections, most recent first', () => {
    const list = Array.from({ length: 40 }, (_, i) =>
      conn({ name: `r${i}`, lastUsed: new Date(Date.UTC(2026, 0, 1, 0, i)).toISOString() }),
    );
    list.push(conn({ name: 'never' }));
    const [root] = buildTree(list, 'domain', 'recent', '');
    expect(root.name).toBe('Récents');
    expect(root.count).toBe(30);
    expect(names(root.children).slice(0, 3)).toEqual(['r39', 'r38', 'r37']);
    expect(names(root.children)).not.toContain('never');
    expect(names(root.children)).not.toContain('r9');
  });

  it('applies the search query to favorites and recents', () => {
    const list = [
      conn({ name: 'db1', favorite: true, lastUsed: '2026-01-02T00:00:00Z' }),
      conn({ name: 'web1', favorite: true, lastUsed: '2026-01-03T00:00:00Z' }),
    ];
    expect(names(buildTree(list, 'domain', 'favorites', 'web')[0].children)).toEqual(['web1']);
    expect(names(buildTree(list, 'domain', 'recent', 'db')[0].children)).toEqual(['db1']);
  });
});

describe('tree navigation helpers', () => {
  const list = [
    conn({ id: 'p1', name: 'p1', domain: 'CORP' }),
    conn({ id: 'p2', name: 'p2', domain: 'CORP' }),
    conn({ id: 'l1', name: 'l1', source: 'local', folder: 'A/B' }),
  ];
  const tree = buildTree(list, 'domain', 'all', '');

  it('flattens only expanded folders, with their depth', () => {
    const rows = visibleRows(tree, new Set([ROOT_PAM]), false);
    expect(rows.map((r) => [r.node.id, r.depth])).toEqual([
      [ROOT_PAM, 0],
      [`${ROOT_PAM}/CORP`, 1],
      [ROOT_LOCAL, 0],
    ]);
  });

  it('flattens everything when forced open (search)', () => {
    const rows = visibleRows(tree, new Set(), true);
    expect(rows.map((r) => r.node.id)).toEqual([ROOT_PAM, `${ROOT_PAM}/CORP`, 'p1', 'p2', ROOT_LOCAL, `${ROOT_LOCAL}/A`, `${ROOT_LOCAL}/A/B`, 'l1']);
    expect(rows.at(-1)!.depth).toBe(3);
  });

  it('hides the folders collapsed during a search', () => {
    const rows = visibleRows(tree, new Set(), true, new Set([`${ROOT_LOCAL}/A`]));
    expect(rows.map((r) => r.node.id)).toEqual([ROOT_PAM, `${ROOT_PAM}/CORP`, 'p1', 'p2', ROOT_LOCAL, `${ROOT_LOCAL}/A`]);
  });

  it('does not show children of a collapsed parent even if they are expanded', () => {
    const rows = visibleRows(tree, new Set([`${ROOT_LOCAL}/A`]), false);
    expect(rows.map((r) => r.node.id)).toEqual([ROOT_PAM, ROOT_LOCAL]);
  });

  it('finds nested folders and collects their connections recursively', () => {
    expect(findFolder(tree, 'nope')).toBeNull();
    expect(findFolder(tree, 'p1')).toBeNull(); // connections are not folders
    const local = folderOf(tree, ROOT_LOCAL);
    expect(folderConnections(local).map((c) => c.id)).toEqual(['l1']);
    expect(folderConnections(folderOf(tree, ROOT_PAM)).map((c) => c.id)).toEqual(['p1', 'p2']);
    const b = folderOf(tree, `${ROOT_LOCAL}/A/B`);
    expect((b.children[0] as ConnNode).conn.id).toBe('l1');
  });
});

describe('several tenants', () => {
  it('puts the machines of each tenant under its own root, local entries apart', () => {
    const list = [
      conn({ name: 'a-srv', tenant: 'acme', domain: 'corp' }),
      conn({ name: 'g-srv', tenant: 'globex', domain: 'corp' }),
      conn({ name: 'loc', source: 'local', tenant: 'globex' }),
    ];
    const tree = buildTree(list, 'domain', 'all', '');
    expect(names(tree)).toEqual(['[PAM · acme]', '[PAM · globex]', `[${tree[2].name}]`]);
    // Same group name in both tenants: two distinct folders.
    expect(folderOf(tree, 'folder:pam@acme/corp').children.map((n) => (n as ConnNode).conn.name)).toEqual(['a-srv']);
    expect(folderOf(tree, 'folder:pam@globex/corp').children.map((n) => (n as ConnNode).conn.name)).toEqual(['g-srv']);
    expect(folderConnections(folderOf(tree, ROOT_LOCAL)).map((c) => c.name)).toEqual(['loc']);
  });

  it('keeps a single "PAM" root with one tenant', () => {
    const tree = buildTree([conn({ tenant: 'acme' }), conn({ tenant: 'acme' })], 'none', 'all', '');
    expect(tree[0].id).toBe(ROOT_PAM);
    expect(tree[0].count).toBe(2);
  });
});

describe('translated tree', () => {
  it('sorts the names with the collation of the interface language', () => {
    const list = [conn({ name: 'ñandu' }), conn({ name: 'nzeta' })];
    setLanguage('es');
    expect(names(buildTree(list, 'none', 'all', '')[0].children)).toEqual(['nzeta', 'ñandu']);
    setLanguage('fr');
    expect(names(buildTree(list, 'none', 'all', '')[0].children)).toEqual(['ñandu', 'nzeta']);
  });

  it('names the roots and the default platform groups through the catalogs', () => {
    setLanguage('en');
    const single = buildTree([conn({ tenant: 'acme', protocol: 'rdp' }), conn({ tenant: 'acme', protocol: 'ssh' })], 'platform', 'all', '');
    expect(single[0].name).toBe(t('tree.pam_root'));
    expect(names(single[0].children)).toEqual([`[${t('tree.platform_linux_unix')}]`, `[${t('tree.platform_windows')}]`]);
    const several = buildTree([conn({ tenant: 'acme' }), conn({ tenant: 'globex' })], 'none', 'all', '');
    expect(several[0].name).toBe(t('tree.pam_root_tenant', { tenant: 'acme' }));
  });
});
