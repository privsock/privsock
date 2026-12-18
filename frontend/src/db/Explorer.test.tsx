import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { t } from '../i18n';
import type { DbApi, Fake } from '../test/fakeDbApi';
import type { Column, Database, Relation, Schema, ServerInfo, TableDetails } from './dbapi';
import { DialectContext, dialectOf } from './dialect';
import Explorer, { ExplorerProps, ExplorerState } from './Explorer';
import { DATABASES_ID, databaseId, groupId, schemaId, schemasId } from './explorer-model';

const fake = vi.hoisted(() => ({ db: undefined as unknown as Fake<DbApi>, copy: vi.fn() }));
vi.mock('./dbapi', async (orig) => {
  const { makeFake } = await import('../test/fakeDbApi');
  fake.db = makeFake<DbApi>('dbapi');
  return { ...(await orig<typeof import('./dbapi')>()), dbapi: fake.db.api };
});
vi.mock('../api', async (orig) => ({ ...(await orig<typeof import('../api')>()), api: { copy: fake.copy } }));

if (!globalThis.CSS?.escape) vi.stubGlobal('CSS', { ...globalThis.CSS, escape: (s: string) => s.replace(/["\\]/g, '\\$&') });
Element.prototype.scrollIntoView ??= function () {};

const server = (dialect: ServerInfo['dialect']): ServerInfo => ({ dialect, version: '1', currentUser: 'u', defaultDatabase: 'shop', superuser: false });
const db = (name: string): Database => ({ name, owner: 'o', encoding: 'UTF8', collation: 'C', sizeBytes: 0, comment: '', allowConn: true });
const schema = (name: string): Schema => ({ name, owner: 'o', comment: '', system: false });
const rel = (name: string, kind: Relation['kind']): Relation => ({ name, kind, owner: 'o', comment: '', rowEstimate: -1, sizeBytes: -1 });
const col: Column = { name: 'Order Id', type: 'int', nullable: false, default: '', identity: '', generated: false, comment: '', position: 1 };
const details: TableDetails = { schema: 'Sales', name: 'Orders', kind: 'table', columns: [col], constraints: [], indexes: [], triggers: [], primaryKey: [], comment: '' };

function deferred<T>() {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => (resolve = r));
  return { promise, resolve };
}

const state = (expanded: string[], selected: string | null = null): ExplorerState => ({ expanded, selected, filter: '', showSystemSchemas: false, showSystemRoles: false });

function setup(s: ServerInfo | null, initialState?: ExplorerState) {
  const props: ExplorerProps = {
    tabId: 'tab',
    server: s,
    handleRef: { current: null },
    onSelectDb: vi.fn(),
    onDatabases: vi.fn(),
    onOpenData: vi.fn(),
    onOpenProperties: vi.fn(),
    onOpenDdl: vi.fn(),
    onOpenConsole: vi.fn(),
    onOpenPsql: vi.fn(),
    onOpenRole: vi.fn(),
    initialState,
  };
  const ui = (x: ServerInfo | null) => (
    <DialectContext.Provider value={dialectOf(x?.dialect)}>
      <Explorer {...props} server={x} />
    </DialectContext.Provider>
  );
  const r = render(ui(s));
  return { props, rerender: (x: ServerInfo | null) => r.rerender(ui(x)) };
}

const tree = () => document.querySelector<HTMLElement>('.db-tree')!;
const selectRow = (label: string) => fireEvent.mouseDown(screen.getByText(label, { selector: '.db-row-label' }));

beforeEach(() => fake.db.reset({ databases: vi.fn().mockResolvedValue([db('shop')]) }));
afterEach(cleanup);

describe('Explorer', () => {
  it('labels the roles of the dialect the server turns out to have', async () => {
    const { rerender } = setup(null);
    rerender(server('oracle'));
    expect(await screen.findByText(t('db.users_and_roles'))).toBeTruthy();
    expect(screen.queryByText(t('db.roles'))).toBeNull();
  });

  it('drops the answers of the former connection', async () => {
    const first = deferred<Schema[]>();
    const schemas = vi.fn().mockReturnValueOnce(first.promise).mockResolvedValue([schema('b_schema')]);
    fake.db.set({ schemas });
    const { rerender } = setup(server('postgres'), state([DATABASES_ID, databaseId('shop'), schemasId('shop')]));
    await waitFor(() => expect(schemas).toHaveBeenCalledTimes(1));
    // Reconnected: the database list of the new connection comes later.
    const dbs = deferred<Database[]>();
    fake.db.set({ databases: vi.fn().mockReturnValue(dbs.promise) });
    rerender(server('postgres'));
    await act(async () => first.resolve([schema('a_schema')]));
    await act(async () => dbs.resolve([db('shop')]));
    expect(await screen.findByText('b_schema')).toBeTruthy();
    expect(screen.queryByText('a_schema')).toBeNull();
  });

  describe('shortcuts do what the menu item showing them does', () => {
    const sales = schemaId('shop', 'Sales');
    beforeEach(() => {
      fake.db.set({
        schemas: vi.fn().mockResolvedValue([schema('Sales')]),
        objects: vi.fn().mockResolvedValue({ relations: [rel('Orders', 'table'), rel('order_seq', 'sequence')], routines: [], types: [] }),
        tableDetails: vi.fn().mockResolvedValue(details),
      });
    });
    const open = async () => {
      const r = setup(server('postgres'), state([DATABASES_ID, databaseId('shop'), schemasId('shop'), sales, groupId(sales, 'tables'), groupId(sales, 'sequences')]));
      await screen.findByText('order_seq');
      return r;
    };

    it('Mod+Enter on a schema: a console on its search path', async () => {
      const { props } = await open();
      selectRow('Sales');
      fireEvent.keyDown(tree(), { key: 'Enter', ctrlKey: true });
      expect(props.onOpenConsole).toHaveBeenCalledWith('shop', 'SET search_path TO "Sales";\n\n');
    });

    it('Mod+Enter on a sequence: a console with its query', async () => {
      const { props } = await open();
      selectRow('order_seq');
      fireEvent.keyDown(tree(), { key: 'Enter', ctrlKey: true });
      expect(props.onOpenConsole).toHaveBeenCalledWith('shop', 'SELECT last_value, is_called\nFROM "Sales".order_seq;');
    });

    it('Mod+C on a column: its quoted name', async () => {
      await open();
      // Orders, then its columns, expanded from the keyboard.
      selectRow('Orders');
      fireEvent.keyDown(tree(), { key: 'ArrowRight' });
      await screen.findByText(t('db.columns'));
      selectRow(t('db.columns'));
      fireEvent.keyDown(tree(), { key: 'ArrowRight' });
      selectRow('Order Id');
      fireEvent.keyDown(tree(), { key: 'c', ctrlKey: true });
      expect(fake.copy).toHaveBeenCalledWith('"Order Id"');
    });
  });
});
