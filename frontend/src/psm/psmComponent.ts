// Connection component of a PSM connection. The vault says which components
// a vaulted account offers the user, with their names and its default
// (api.connectionDetails, read when the account is shown, so the choice is
// immediate); otherwise the portal's list (Connection.psmComponents, the
// default first). With several, the user picks one; the last choice per
// connection is remembered for the application session (preselected next
// time, reused by Reload through the tab).
import { api } from '../api';
import type { Connection, ConnectionDetails, PSMComponent } from '../api';
import type { Ask } from '../components/Ask';
import { t } from '../i18n';

const lastChoice = new Map<string, string>();

// Details read from the vault (and requests in flight), per connection: the
// backend keeps them a minute too, this only avoids asking twice at once.
const DETAILS_TTL = 60_000;
const details = new Map<string, { at: number; p: Promise<ConnectionDetails | null> }>();
const names = new Map<string, string>();

/** What the vault says of a vaulted account; null when it does not answer (the portal's data applies). */
export function connectionDetails(id: string): Promise<ConnectionDetails | null> {
  const hit = details.get(id);
  if (hit && Date.now() - hit.at < DETAILS_TTL) return hit.p;
  const p = api
    .connectionDetails(id)
    .then((d) => {
      d.psmComponents.forEach((c) => names.set(c.id, c.name));
      return d;
    })
    .catch(() => {
      details.delete(id);
      return null;
    });
  details.set(id, { at: Date.now(), p });
  return p;
}

/** Display name of a component, once the vault gave it (its ID otherwise). */
export const componentName = (id: string) => names.get(id) || id;

/** The components to offer for c: the vault's when known, else the portal's. */
export function componentsOf(c: Connection, d: ConnectionDetails | null): PSMComponent[] {
  if (d?.psmComponents.length) return d.psmComponents;
  return (c.psmComponents ?? []).map((id) => ({ id, name: componentName(id) }));
}

/**
 * The component to open c with: '' (the backend's default) with one
 * component or none known, the user's choice otherwise; null when the choice
 * is canceled.
 */
export async function choosePsmComponent(ask: Pick<Ask, 'choose'>, c: Connection, d: ConnectionDetails | null): Promise<string | null> {
  const list = componentsOf(c, d);
  if (list.length < 2) return '';
  const v = await ask.choose({
    title: t('psm.choose_component_title', { name: c.name }),
    message: t('psm.choose_component_message'),
    choices: list.map((cc, i) => ({
      value: cc.id,
      label: cc.name,
      detail: cc.name !== cc.id ? cc.id : undefined,
      badge: i === 0 ? t('psm.component_default') : undefined,
    })),
    initial: lastChoice.get(c.id),
    confirmLabel: t('common.open_session'),
  });
  if (v !== null) lastChoice.set(c.id, v);
  return v;
}

/** Forgets the remembered choices and details (tests). */
export const resetPsmChoices = () => {
  lastChoice.clear();
  details.clear();
  names.clear();
};
