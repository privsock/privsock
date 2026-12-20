import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ToastProvider } from '../components/Toasts';
import { t } from '../i18n';
import type { DbApi, Fake } from '../test/fakeDbApi';
import { renderUI } from '../test/render';
import { AdminDialog, useRoleNames } from './AdminDialogs';
import type { Operation, Role } from './dbapi';
import { Dialect, DialectContext } from './dialect';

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

describe('AdminDialog', () => {
  const show = (dialect: Dialect, req: Parameters<typeof AdminDialog>[0]['req']) =>
    renderUI(
      <DialectContext.Provider value={dialect}>
        <AdminDialog tabId="tab" req={req} onClose={() => {}} onDone={() => {}} onOpenConsole={() => {}} />
      </DialectContext.Provider>,
    );
  const indexReq = { kind: 'create_index' as const, db: 'shop', schema: 'shop', table: 'orders', columns: ['id', 'total'] };

  it('offers the index methods of the engine', () => {
    const methods = () => within(screen.getByLabelText(t('db.method'))).getAllByRole('option').map((o) => o.textContent);
    show('mysql', indexReq);
    expect(methods()).toEqual(['btree', 'hash']);
    cleanup();
    show('oracle', indexReq);
    expect(methods()).toEqual(['btree', 'bitmap']);
    cleanup();
    show('postgres', indexReq);
    expect(methods()).toEqual(['btree', 'hash', 'gin', 'gist', 'brin']);
  });

  it('previews the generated SQL, or why it cannot be generated', async () => {
    let fail = true;
    const ops: Operation[] = [];
    fake.db.reset({
      buildSQL: vi.fn(async (_tab: string, op: Operation) => {
        ops.push(op);
        if (fail) throw new Error('cannot build');
        return 'DROP TABLE x CASCADE';
      }) as never,
    });
    const { user } = show('postgres', { kind: 'drop', db: 'shop', op: { kind: 'drop_table', name: 'x' } as Operation, title: 'Drop', message: 'gone', cascade: true });
    expect(await screen.findByText('cannot build')).toBeTruthy();
    const execute = () => screen.getByRole('button', { name: t('common.delete') }) as HTMLButtonElement;
    expect(execute().disabled).toBe(true);
    fail = false;
    await user.click(screen.getByLabelText(t('db.also_drop_dependent_objects')));
    expect(await screen.findByText('DROP TABLE x CASCADE')).toBeTruthy();
    expect(screen.queryByText('cannot build')).toBeNull();
    await waitFor(() => expect(execute().disabled).toBe(false));
    expect(ops.map((o) => o.cascade)).toEqual([false, true]);
  });
});
