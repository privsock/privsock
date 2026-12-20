import { cleanup, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { t } from '../i18n';
import type { DbApi, Fake } from '../test/fakeDbApi';
import { renderUI } from '../test/render';
import AccountEditor from './AccountEditor';
import type { Operation, Role } from './dbapi';
import { Dialect, DialectContext } from './dialect';
import RoleEditor from './RoleEditor';

const fake = vi.hoisted(() => ({ db: undefined as unknown as Fake<DbApi> }));
vi.mock('./dbapi', async (orig) => {
  const { makeFake } = await import('../test/fakeDbApi');
  fake.db = makeFake<DbApi>('dbapi');
  return { ...(await orig<typeof import('./dbapi')>()), dbapi: fake.db.api };
});

afterEach(cleanup);

const role = (r: Partial<Role>): Role => ({
  name: '',
  superuser: false,
  createDb: false,
  createRole: false,
  inherit: true,
  login: true,
  replication: false,
  bypassRls: false,
  connLimit: -1,
  validUntil: '',
  memberOf: [],
  members: [],
  comment: '',
  system: false,
  host: '',
  privileges: [],
  isRole: false,
  ...r,
});

let roles: Role[];
let built: Operation[];
beforeEach(() => {
  built = [];
  roles = [];
  fake.db.reset({
    roles: vi.fn(async () => roles),
    buildSQL: vi.fn(async (_tab: string, op: Operation) => {
      built.push(op);
      return '-- sql';
    }) as never,
    exec: vi.fn(async () => ({ sets: [{ command: 'ALTER ROLE' }], notices: null, txStatus: 'idle', error: null }) as never),
  });
});

function renderEditor(dialect: Dialect, roleName: string | null, onSaved = vi.fn()) {
  const Editor = dialect === 'postgres' ? RoleEditor : AccountEditor;
  const r = renderUI(
    <DialectContext.Provider value={dialect}>
      <Editor tabId="tab" role={roleName} db="db" active onSaved={onSaved} onOpenConsole={() => {}} />
    </DialectContext.Provider>,
  );
  return { ...r, onSaved };
}

const save = (label: string) => screen.getByRole('button', { name: label });
const modal = () => within(document.querySelector<HTMLElement>('.modal')!);

describe('RoleEditor', () => {
  it('applies only once a field changed, then saves through the preview and reloads', async () => {
    roles = [role({ name: 'app', memberOf: ['readers'] }), role({ name: 'readers', login: false })];
    const { user, onSaved } = renderEditor('postgres', 'app');
    await screen.findByText(t('db.attributes'));
    expect((save(t('db.apply')) as HTMLButtonElement).disabled).toBe(true);
    await user.click(screen.getByText(t('db.create_databases_createdb')));
    expect((save(t('db.apply')) as HTMLButtonElement).disabled).toBe(false);
    await user.click(save(t('db.apply')));
    await waitFor(() => expect(built).toHaveLength(1));
    expect(built[0]).toMatchObject({ kind: 'alter_role', name: 'app', role: { name: 'app', createDb: true, memberOf: ['readers'] } });
    await user.click(await modal().findByRole('button', { name: t('db.execute') }));
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith('app'));
    await waitFor(() => expect(fake.db.api.roles).toHaveBeenCalledTimes(2));
  });

  it('creates a role once named, the passwords matching', async () => {
    const { user, onSaved } = renderEditor('postgres', null);
    await screen.findByText(t('db.attributes'));
    expect((save(t('db.create')) as HTMLButtonElement).disabled).toBe(true);
    await user.type(screen.getByLabelText(t('common.name')), 'newbie');
    await user.type(screen.getByLabelText(t('common.password')), 'pw');
    expect(screen.getByText(t('db.passwords_do_not_match'))).toBeTruthy();
    expect((save(t('db.create')) as HTMLButtonElement).disabled).toBe(true);
    await user.type(screen.getByLabelText(t('db.confirmation')), 'pw');
    await user.click(save(t('db.create')));
    await waitFor(() => expect(built[0]).toMatchObject({ kind: 'create_role', name: 'newbie', role: { name: 'newbie', password: 'pw' } }));
    await user.click(await modal().findByRole('button', { name: t('db.execute') }));
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith('newbie'));
    expect(fake.db.api.roles).toHaveBeenCalledTimes(1);
  });

  it('says when the role is gone', async () => {
    renderEditor('postgres', 'ghost');
    expect(await screen.findByText(t('db.role_no_longer_exists', { name: 'ghost' }))).toBeTruthy();
  });
});

describe('AccountEditor', () => {
  it('MySQL: edits user@host and reports the account key', async () => {
    roles = [role({ name: 'app', host: 'localhost', privileges: ['SELECT'] }), role({ name: 'r1', host: '%', isRole: true })];
    const { user, onSaved } = renderEditor('mysql', 'app@localhost');
    await screen.findByText(t('db.granted_roles'));
    expect((save(t('db.apply')) as HTMLButtonElement).disabled).toBe(true);
    await user.click(screen.getByText('r1@%'));
    await user.click(save(t('db.apply')));
    await waitFor(() => expect(built[0]).toMatchObject({ kind: 'alter_role', name: 'app@localhost', role: { name: 'app', host: 'localhost', memberOf: ['r1@%'], privileges: ['SELECT'] } }));
    await user.click(await modal().findByRole('button', { name: t('db.execute') }));
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith('app@localhost'));
  });

  it('Oracle: a new user needs a password, a role does not', async () => {
    const { user, onSaved } = renderEditor('oracle', null);
    await screen.findByText(t('db.granted_roles'));
    await user.type(screen.getByLabelText(t('db.user')), 'SCOTT');
    expect((save(t('db.create')) as HTMLButtonElement).disabled).toBe(true);
    await user.click(screen.getByRole('button', { name: t('db.role') }));
    expect((save(t('db.create')) as HTMLButtonElement).disabled).toBe(false);
    await user.click(save(t('db.create')));
    await waitFor(() => expect(built[0]).toMatchObject({ kind: 'create_role', name: 'SCOTT', role: { name: 'SCOTT', host: '', isRole: true, login: false } }));
    await user.click(await modal().findByRole('button', { name: t('db.execute') }));
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith('SCOTT'));
  });
});
