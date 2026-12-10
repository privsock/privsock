// Machine a domain account logs on to. The address of a domain account is its
// domain: the user picks the machine (the vault's ConnectionDetails.chooseMachine),
// among the account's remote machines when it is restricted to them, else any
// (its remote machines and the last ones used offered). Asked before an RDP
// session through the gateway and before a PSM session; the last choice per
// connection is remembered for the application session.
import type { Connection, ConnectionDetails } from '../api';
import type { Ask } from './Ask';
import { t } from '../i18n';

/** Last machines used per connection, the latest first. */
const recent = new Map<string, string[]>();
const RECENT_MAX = 5;

const LABEL = '[A-Za-z0-9]([A-Za-z0-9_-]*[A-Za-z0-9])?';
const HOST = new RegExp(`^${LABEL}(\\.${LABEL})*\\.?$`);

/** A host name or an IP address (the backend checks it again). */
export function validMachine(v: string): boolean {
  if (!v || v.length > 253 || /[\s/\\%;,]/.test(v)) return false;
  if (/^\[?[0-9a-fA-F:.]+\]?$/.test(v) && v.includes(':')) return true; // IPv6
  return HOST.test(v);
}

/**
 * The machine c logs on to: '' when there is none to choose (its address),
 * the user's choice otherwise; null when canceled.
 */
export async function chooseMachine(ask: Pick<Ask, 'choose' | 'prompt'>, c: Connection, d: ConnectionDetails | null): Promise<string | null> {
  if (!d?.chooseMachine) return '';
  const listed = d.remoteMachines ?? [];
  const last = recent.get(c.id) ?? [];
  const title = t('machine.title', { name: c.name });
  const account = c.targetUser || c.name;
  let v: string | null;
  if (d.remoteMachinesOnly && listed.length) {
    v = await ask.choose({
      title,
      message: t('machine.restricted_message', { account }),
      choices: listed.map((m) => ({ value: m, label: m })),
      initial: last.find((m) => listed.some((x) => x.toLowerCase() === m.toLowerCase())),
      confirmLabel: t('common.open_session'),
    });
  } else {
    const offered: string[] = [];
    for (const m of [...last, ...listed]) if (!offered.some((x) => x.toLowerCase() === m.toLowerCase())) offered.push(m);
    v = await ask.prompt({
      title,
      message: t('machine.message', { account }),
      label: t('machine.label'),
      initial: last[0] ?? listed[0] ?? '',
      placeholder: t('machine.placeholder'),
      suggestions: offered,
      suggestionsLabel: listed.length ? t('machine.suggestions') : t('machine.recent'),
      validate: (x) => (validMachine(x) ? '' : t('machine.invalid')),
      confirmLabel: t('common.open_session'),
    });
  }
  if (v) remember(c.id, v);
  return v;
}

function remember(id: string, machine: string) {
  const list = (recent.get(id) ?? []).filter((m) => m.toLowerCase() !== machine.toLowerCase());
  recent.set(id, [machine, ...list].slice(0, RECENT_MAX));
}

/** Title of a session tab on a chosen machine. */
export const machineTitle = (machine: string, rest: string) => `${machine} (${rest})`;

/** Forgets the remembered machines (tests). */
export const resetMachines = () => recent.clear();
