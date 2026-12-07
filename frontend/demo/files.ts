// Fictional file listings of the SFTP tab (local computer and server) and
// the transfers shown in its queue.
import { now } from './scene';

const min = 60_000;
const day = 86_400_000;

type E = [name: string, dir: boolean, size: number, age: number, mode?: string];

const local: Record<string, E[]> = {
  '/Users/alex': [
    ['Desktop', true, 0, 2 * day],
    ['Documents', true, 0, 5 * day],
    ['Downloads', true, 0, 40 * min],
    ['Privsock Transferts', true, 0, 3 * day],
    ['Projects', true, 0, 1 * day],
    ['backup-web01-2026-12-06.tar.gz', false, 1_482_113_024, 20 * 60 * min],
    ['nginx-site.conf', false, 3_912, 3 * day],
    ['release-1.18.2.tar.gz', false, 84_220_416, 55 * min],
    ['rollout-checklist.md', false, 6_204, 2 * 60 * min],
  ],
};

const remote: Record<string, E[]> = {
  '/home/deploy': [
    ['app', true, 0, 2 * 60 * min, 'drwxr-xr-x'],
    ['config', true, 0, 9 * day, 'drwxr-x---'],
    ['logs', true, 0, 3 * min, 'drwxr-xr-x'],
    ['releases', true, 0, 50 * min, 'drwxr-xr-x'],
    ['scripts', true, 0, 12 * day, 'drwxr-xr-x'],
    ['docker-compose.yml', false, 2_841, 9 * day, '-rw-r--r--'],
    ['healthcheck.sh', false, 1_208, 30 * day, '-rwxr-xr-x'],
    ['nginx-site.conf', false, 3_870, 30 * day, '-rw-r--r--'],
    ['release-1.18.1.tar.gz', false, 83_901_184, 6 * day, '-rw-r--r--'],
    ['release-1.18.2.tar.gz', false, 0, 1 * min, '-rw-r--r--'],
    ['README.md', false, 4_410, 60 * day, '-rw-r--r--'],
  ],
};

const join = (dir: string, name: string) => (dir.endsWith('/') ? dir + name : `${dir}/${name}`);

export function listing(side: string, dir: string) {
  const tree = side === 'local' ? local : remote;
  const path = dir && tree[dir] ? dir : side === 'local' ? '/Users/alex' : '/home/deploy';
  const parent = path.slice(0, path.lastIndexOf('/')) || '/';
  return {
    path,
    parent,
    entries: (tree[path] ?? []).map(([name, d, size, age, mode]) => ({
      name, path: join(path, name), dir: d, link: false, size, mode: mode ?? (d ? 'drwxr-xr-x' : '-rw-r--r--'), modTime: now - age,
    })),
  };
}

export const sftpInfo = { localHome: '/Users/alex', remoteHome: '/home/deploy' };

/** Transfers of the queue: one running, one queued, two done. */
export function transfers(tabId: string) {
  return [
    { id: 'x4', tabId, direction: 'upload', label: 'rollout-checklist.md', destDir: '/home/deploy', done: 0, total: 6_204, current: '', state: 'queued' },
    { id: 'x3', tabId, direction: 'upload', label: 'release-1.18.2.tar.gz', destDir: '/home/deploy', done: 52_428_800, total: 84_220_416, current: 'release-1.18.2.tar.gz', state: 'running' },
    { id: 'x2', tabId, direction: 'download', label: 'logs/app-2026-12-06.log', destDir: '/Users/alex/Downloads', done: 18_874_368, total: 18_874_368, current: '', state: 'done' },
    { id: 'x1', tabId, direction: 'download', label: 'nginx-site.conf', destDir: '/Users/alex', done: 3_870, total: 3_870, current: '', state: 'done' },
  ];
}
