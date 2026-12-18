import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ToastProvider } from '../components/Toasts';
import { t } from '../i18n';
import type { DbApi, Fake } from '../test/fakeDbApi';
import { useRoleNames } from './AdminDialogs';
import type { Role } from './dbapi';

const fake = vi.hoisted(() => ({ db: undefined as unknown as Fake<DbApi> }));
vi.mock('./dbapi', async (orig) => {
  const { makeFake } = await import('../test/fakeDbApi');
  fake.db = makeFake<DbApi>('dbapi');
  return { ...(await orig<typeof import('./dbapi')>()), dbapi: fake.db.api };
});

afterEach(cleanup);

function Names({ system }: { system?: boolean }) {
  return <ul>{useRoleNames('tab', system).map((n) => <li key={n}>{n}</li>)}</ul>;
}
const role = (name: string, system = false) => ({ name, system }) as Role;

describe('useRoleNames', () => {
  it('lists the roles, sorted, system ones only when asked', async () => {
    fake.db.reset({ roles: vi.fn().mockResolvedValue([role('zed'), role('pg_monitor', true), role('app')]) });
    render(<Names />);
    expect((await screen.findAllByRole('listitem')).map((x) => x.textContent)).toEqual(['app', 'zed']);
  });

  it('says when the roles cannot be read', async () => {
    fake.db.reset({ roles: vi.fn().mockRejectedValue(new Error('permission denied for pg_authid')) });
    render(
      <ToastProvider>
        <Names />
      </ToastProvider>,
    );
    expect(await screen.findByText('permission denied for pg_authid')).toBeTruthy();
    expect(screen.getByText(t('db.unable_to_load_roles'))).toBeTruthy();
  });
});
