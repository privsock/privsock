// Notifications history of the demo: what a morning of work leaves in the
// panel (the toasts of the real application are added to the same history).
import { notices } from '../src/components/notifications';
import { now } from './scene';

export function seedNotices() {
  const m = 60_000;
  const add = (minutes: number, kind: 'success' | 'error' | 'info' | 'warning', title: string, detail?: string, source?: string) =>
    notices.add({ time: now - minutes * m, kind, title, detail, source });
  add(96, 'success', 'Connected to the PAM platform', 'Synchronising the machines…');
  add(95, 'success', 'Connected to the PAM platform', 'Tenant globex added', 'globex');
  add(71, 'info', 'Access request approved', 'k8s-node01 — Kernel update on the cluster nodes (until 11:40)', 'k8s-node01');
  add(64, 'error', 'Unable to connect to ora-finance', 'The PAM platform requires a justification for this target: open it through PSM or request access.', 'ora-finance');
  add(52, 'warning', 'Transfer slowed down', 'backup-web01-2026-12-06.tar.gz: the server limits the throughput (2.1 MB/s)', 'web01');
  add(47, 'success', 'Transfer complete', 'logs/app-2026-12-06.log → ~/Downloads', 'web01');
  add(33, 'info', 'Full resolution', 'The session uses the full resolution of the display (2880 × 1676).', 'jump-win01');
  add(28, 'success', 'Changes committed', '3 rows updated in sales.customers', 'pg-orders');
  add(21, 'error', 'Unable to connect to build01', 'PAM gateway: no connector available in the network "lab" (DPA_CREATE_TUNNEL_NO_CONNECTOR_AVAILABLE)', 'build01');
  add(19, 'success', 'Connected to build01', 'Retry succeeded through the network "lab"', 'build01');
  notices.markRead();
  add(9, 'info', 'Token renewed automatically', 'The PAM session continues', 'acme');
  add(4, 'success', 'Settings saved');
}
