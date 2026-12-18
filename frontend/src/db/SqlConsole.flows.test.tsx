// SQL console with the real CodeMirror editor (jsdom): what runs for each
// command (statement under the cursor, selection, script, EXPLAIN), where an
// error is marked, cancel and the manual transaction mode.
//
// CodeMirror reads the platform once, when it loads (navigator.platform):
// this file runs as Windows (Ctrl is the command modifier), see
// SqlConsole.mac.test.tsx for macOS.
import { act, cleanup, screen, waitFor, within } from '@testing-library/react';
import { EditorSelection } from '@codemirror/state';
import { EditorView } from '@codemirror/view';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { t } from '../i18n';
import { deferred } from '../test/fakeApi';
import type { DbApi, Fake } from '../test/fakeDbApi';
import { eachLanguage, eachPlatform, renderUI, resetNotices, tr } from '../test/render';
import { plain } from '../testText';
import type { QueryResult } from './dbapi';
import { DialectContext, type Dialect } from './dialect';
import SqlConsole from './SqlConsole';

vi.hoisted(() => {
  // Before CodeMirror loads: its keymaps follow the platform it sees then.
  Object.defineProperty(window.navigator, 'platform', { value: 'Win32', configurable: true });
});

const fake = vi.hoisted(() => ({ db: undefined as unknown as Fake<DbApi> }));
vi.mock('./dbapi', async (orig) => {
  const { makeFake } = await import('../test/fakeDbApi');
  fake.db = makeFake<DbApi>('dbapi');
  return { ...(await orig<typeof import('./dbapi')>()), dbapi: fake.db.api };
});

// jsdom has no layout: CodeMirror measures through these.
beforeAll(() => {
  const rect = { x: 0, y: 0, top: 0, left: 0, right: 0, bottom: 0, width: 0, height: 0, toJSON() {} } as DOMRect;
  const rects = Object.assign([], { item: () => null }) as unknown as DOMRectList;
  Range.prototype.getClientRects ??= () => rects;
  Range.prototype.getBoundingClientRect ??= () => rect;
  document.elementFromPoint ??= () => null;
  Element.prototype.scrollIntoView ??= function () {};
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
});

const ok = (command = 'SELECT 1', rows: string[][] = [['1']]): QueryResult => ({
  sets: [{ command, columns: [{ name: 'x', type: 'int4', numeric: true }], rows, rowsAffected: 0, truncated: false, durationMs: 1 }],
  notices: [],
  txStatus: 'idle',
  error: null,
});
const failed = (message: string, position: number, txStatus: QueryResult['txStatus'] = 'idle'): QueryResult => ({
  sets: [],
  notices: [],
  txStatus,
  error: { message, detail: '', hint: '', code: '42703', position },
});

let query: ReturnType<typeof vi.fn>;
beforeEach(() => {
  resetNotices();
  query = vi.fn().mockResolvedValue(ok());
  fake.db.reset({
    completion: vi.fn().mockResolvedValue({ schemas: [], tables: {} }),
    closeConsole: vi.fn().mockResolvedValue(undefined),
    query,
  });
});
afterEach(cleanup);

const SCRIPT = 'select 1;\nselect name from users;\nselect 3;';

async function open(sql = SCRIPT, dialect: Dialect = 'postgres') {
  const r = renderUI(
    <DialectContext.Provider value={dialect}>
      <SqlConsole tabId="tab" consoleId="c1" db="shop" databases={['shop']} onDbChange={() => {}} initialSql={sql} active />
    </DialectContext.Provider>,
  );
  // The editor module loads on demand.
  const content = await waitFor(() => {
    const el = document.querySelector<HTMLElement>('.cm-content');
    if (!el) throw new Error('editor not loaded');
    return el;
  });
  const view = EditorView.findFromDOM(content)!;
  return { ...r, view, content };
}

/** Puts the cursor (or a selection) in the editor, as a click or a drag would. */
const select = (view: EditorView, from: number, to = from) => act(() => view.dispatch({ selection: EditorSelection.single(from, to) }));

const pressRun = async (user: ReturnType<typeof renderUI>['user'], content: HTMLElement, keys: string) => {
  content.focus();
  await user.keyboard(keys);
};

const errorMark = () => [...document.querySelectorAll('.cm-sql-error')].map((e) => e.textContent).join('');
const button = (key: string) => screen.getByRole('button', { name: t(key) });

describe('SqlConsole with the editor', () => {
  eachPlatform(['windows'], () => {
    it('runs the statement under the cursor with Ctrl+Enter', async () => {
      const { user, view, content } = await open();
      await select(view, SCRIPT.indexOf('name'));
      await pressRun(user, content, '{Control>}{Enter}{/Control}');
      expect(query).toHaveBeenCalledTimes(1);
      expect(query).toHaveBeenCalledWith('tab', 'c1', 'shop', 'select name from users');
      // The grid of the result shows.
      expect(await screen.findByText('1', { selector: '.rg-cell' })).toBeTruthy();
    });

    it('leaves Meta+Enter alone (not the command modifier here)', async () => {
      const { user, view, content } = await open();
      await select(view, 2);
      await pressRun(user, content, '{Meta>}{Enter}{/Meta}');
      expect(query).not.toHaveBeenCalled();
    });

    it('runs the whole script with Shift+Ctrl+Enter, wherever the cursor is', async () => {
      query.mockResolvedValue({ ...ok(), sets: [ok().sets![0], ok('SELECT 1', [['n']]).sets![0], ok('SELECT 1', [['3']]).sets![0]] });
      const { user, view, content } = await open();
      await select(view, SCRIPT.indexOf('name'));
      await pressRun(user, content, '{Control>}{Shift>}{Enter}{/Shift}{/Control}');
      expect(query).toHaveBeenCalledWith('tab', 'c1', 'shop', SCRIPT);
      // One output line per statement, with its own text.
      await user.click(screen.getByRole('button', { name: tr('db.output') }));
      for (const stmt of ['select 1', 'select name from users', 'select 3']) expect(screen.getByText(stmt)).toBeTruthy();
    });
  });

  it('runs only the selection, even across statements', async () => {
    const { user, view } = await open();
    const from = SCRIPT.indexOf('name');
    const to = SCRIPT.indexOf('3');
    await select(view, from, to + 1);
    await user.click(button('db.execute'));
    expect(query).toHaveBeenCalledWith('tab', 'c1', 'shop', 'name from users;\nselect 3');
  });

  it('says there is nothing to run in an empty editor, without calling the server', async () => {
    const { user } = await open('');
    await user.click(button('db.execute'));
    expect(query).not.toHaveBeenCalled();
    expect(await screen.findByText(t('db.no_query_to_execute'))).toBeTruthy();
  });

  it('marks the error on the word the server points at, and Go to error moves there again', async () => {
    // Position 8 of "select name from users": the "n" of name (1-based characters).
    query.mockResolvedValue(failed('column "name" does not exist', 8));
    const { user, view } = await open();
    await select(view, SCRIPT.indexOf('users'));
    await user.click(button('db.execute'));
    await screen.findByText('column "name" does not exist');
    expect(errorMark()).toBe('name');
    expect(view.state.selection.main.head).toBe(SCRIPT.indexOf('name'));
    // The cursor moves away; Go to error brings it back.
    await select(view, 0);
    await user.click(screen.getByRole('button', { name: tr('db.go_to_error') }));
    expect(view.state.selection.main.head).toBe(SCRIPT.indexOf('name'));
    // Editing clears the mark.
    await act(() => view.dispatch({ changes: { from: 0, insert: ' ' } }));
    expect(errorMark()).toBe('');
  });

  it('marks an error of a script run at its position in the whole script', async () => {
    // The engines add the offset of the failing statement: the position is in the script.
    query.mockResolvedValue({ ...failed('division by zero', SCRIPT.indexOf('3') + 1), sets: ok().sets });
    const { user } = await open();
    await user.click(screen.getByRole('button', { name: t('db.execute_entire_script') }));
    await screen.findByText('division by zero');
    expect(errorMark()).toBe('3');
    expect(screen.getByText(t('db.statements_executed_before_error', { n: 1 }))).toBeTruthy();
  });

  it('marks the error on the statement run when text was typed above it meanwhile', async () => {
    const run = deferred<QueryResult>();
    query.mockReturnValue(run.promise);
    const { user, view } = await open();
    await select(view, SCRIPT.indexOf('users'));
    await user.click(button('db.execute'));
    // While the query runs, a line is added at the top of the script.
    await act(() => view.dispatch({ changes: { from: 0, insert: '-- note\n' } }));
    await act(async () => run.resolve(failed('column "name" does not exist', 8)));
    await screen.findByText('column "name" does not exist');
    expect(errorMark()).toBe('name');
    expect(view.state.sliceDoc(view.state.selection.main.head, view.state.selection.main.head + 4)).toBe('name');
  });

  it('marks nothing when the statement itself was edited while it ran', async () => {
    const run = deferred<QueryResult>();
    query.mockReturnValue(run.promise);
    const { user, view } = await open();
    await select(view, SCRIPT.indexOf('users'));
    await user.click(button('db.execute'));
    await act(() => view.dispatch({ changes: { from: SCRIPT.indexOf('name'), insert: 'u.' } }));
    await act(async () => run.resolve(failed('column "name" does not exist', 8)));
    await screen.findByText('column "name" does not exist');
    expect(errorMark()).toBe('');
    expect(screen.queryByRole('button', { name: tr('db.go_to_error') })).toBeNull();
  });

  it('MySQL: a DELIMITER block statement keeps the editor usable while it runs, its error marked', async () => {
    const sql = 'DELIMITER $$\nCREATE PROCEDURE p() BEGIN SELECT 1; END$$';
    const run = deferred<QueryResult>();
    query.mockReturnValue(run.promise);
    const { user, view } = await open(sql, 'mysql');
    await select(view, sql.indexOf('PROCEDURE'));
    await user.click(button('db.execute'));
    // Sent alone with its delimiter.
    expect(query.mock.calls[0][3]).toBe('DELIMITER $$\nCREATE PROCEDURE p() BEGIN SELECT 1; END$$\nDELIMITER ;');
    // Typing while it runs (the sent text is longer than the editor's).
    await act(() => view.dispatch({ changes: { from: view.state.doc.length, insert: '\n' } }));
    expect(view.state.doc.toString()).toBe(`${sql}\n`);
    // An error in the routine (position in the sent text) lands on the editor's text.
    const sent = query.mock.calls[0][3] as string;
    await act(async () => run.resolve(failed('PROCEDURE p already exists', sent.indexOf('p()') + 1)));
    await screen.findByText('PROCEDURE p already exists');
    expect(errorMark()).toBe('p');
  });

  it('counts the error position in characters, not UTF-16 units', async () => {
    const sql = "select '😀😀', nme from t";
    // "n" of nme is the 14th character (each emoji is one character, two units).
    query.mockResolvedValue(failed('column "nme" does not exist', 14));
    const { user, view } = await open(sql);
    await select(view, 3);
    await user.click(button('db.execute'));
    await screen.findByText('column "nme" does not exist');
    expect(errorMark()).toBe('nme');
  });

  it('marks an EXPLAIN error in the statement, the EXPLAIN prefix left out', async () => {
    // Sent: "EXPLAIN select name from users"; "name" starts at character 16.
    query.mockResolvedValue(failed('column "name" does not exist', 16));
    const { user, view } = await open();
    await select(view, SCRIPT.indexOf('users'));
    await user.click(button('db.execution_plan_current_statement'));
    expect(query).toHaveBeenCalledWith('tab', 'c1', 'shop', 'EXPLAIN select name from users');
    await screen.findByText('column "name" does not exist');
    expect(errorMark()).toBe('name');
  });

  it('EXPLAIN ANALYZE: the longer prefix is left out too', async () => {
    const prefix = 'EXPLAIN (ANALYZE, BUFFERS) ';
    query.mockResolvedValue(failed('column "name" does not exist', prefix.length + 8));
    const { user, view } = await open();
    await select(view, SCRIPT.indexOf('users'));
    await user.click(screen.getByRole('button', { name: 'ANALYZE' }));
    await user.click(button('db.execution_plan_current_statement'));
    expect(query).toHaveBeenCalledWith('tab', 'c1', 'shop', `${prefix}select name from users`);
    await screen.findByText('column "name" does not exist');
    expect(errorMark()).toBe('name');
  });

  it('asks before EXPLAIN ANALYZE of a statement that changes data; Cancel runs nothing', async () => {
    const { user, view } = await open('delete from users');
    await select(view, 3);
    await user.click(screen.getByRole('button', { name: 'ANALYZE' }));
    await user.click(button('db.execution_plan_current_statement'));
    expect(await screen.findByText(plain(t('db.explain_analyze_actually_executes_statement')))).toBeTruthy();
    await user.click(within(document.querySelector<HTMLElement>('.modal-footer')!).getByRole('button', { name: t('common.cancel') }));
    expect(query).not.toHaveBeenCalled();
  });

  it('Oracle: EXPLAIN PLAN FOR then the plan; an error in the statement is marked, one in the plan query is not', async () => {
    const prefix = 'EXPLAIN PLAN FOR ';
    query.mockResolvedValueOnce(failed('ORA-00904: "NAME": invalid identifier', prefix.length + 8));
    const { user, view } = await open(SCRIPT, 'oracle');
    await select(view, SCRIPT.indexOf('users'));
    await user.click(button('db.execution_plan_current_statement'));
    const sent = query.mock.calls[0][3] as string;
    expect(sent.startsWith(`${prefix}select name from users;\nSELECT plan_table_output`)).toBe(true);
    await screen.findByText('ORA-00904: "NAME": invalid identifier');
    expect(errorMark()).toBe('name');
    // A position past the statement (in the DBMS_XPLAN query): no mark.
    query.mockResolvedValueOnce(failed('ORA-00942: table or view does not exist', sent.length - 3));
    await user.click(button('db.execution_plan_current_statement'));
    await screen.findByText('ORA-00942: table or view does not exist');
    expect(errorMark()).toBe('');
    expect(screen.queryByRole('button', { name: tr('db.go_to_error') })).toBeNull();
  });

  it('cancels a running query: Cancel asks the server, the run ends with its answer', async () => {
    const run = deferred<QueryResult>();
    query.mockReturnValue(run.promise);
    const cancel = vi.fn().mockResolvedValue(undefined);
    fake.db.set({ cancel });
    const { user, view } = await open();
    await select(view, 2);
    await user.click(button('db.execute'));
    // Running: the commands are disabled, Cancel shows.
    expect((button('db.execute') as HTMLButtonElement).disabled).toBe(true);
    await user.click(screen.getByRole('button', { name: t('common.cancel') }));
    expect(cancel).toHaveBeenCalledWith('tab', 'c1');
    await act(async () => run.resolve(failed('canceling statement due to user request', 0)));
    expect(await screen.findByText('canceling statement due to user request')).toBeTruthy();
    expect(screen.queryByRole('button', { name: t('common.cancel') })).toBeNull();
    expect((button('db.execute') as HTMLButtonElement).disabled).toBe(false);
    await user.click(screen.getByRole('button', { name: tr('db.output') }));
    expect(screen.getByText(t('db.cancellation_requested'))).toBeTruthy();
  });

  it('tells when the cancel request fails, and the query keeps running', async () => {
    const run = deferred<QueryResult>();
    query.mockReturnValue(run.promise);
    fake.db.set({ cancel: vi.fn().mockRejectedValue(new Error('connection busy')) });
    const { user, view } = await open();
    await select(view, 2);
    await user.click(button('db.execute'));
    await user.click(screen.getByRole('button', { name: t('common.cancel') }));
    expect(await screen.findByText(t('db.cannot_cancel_query'))).toBeTruthy();
    expect(screen.getByRole('button', { name: t('common.cancel') })).toBeTruthy();
    await act(async () => run.resolve(ok()));
  });
});

eachLanguage(['fr', 'en'], () => {
  describe('SqlConsole manual transactions', () => {
    let setAutoCommit: ReturnType<typeof vi.fn>;
    let commit: ReturnType<typeof vi.fn>;
    let rollback: ReturnType<typeof vi.fn>;
    beforeEach(() => {
      setAutoCommit = vi.fn().mockResolvedValue(undefined);
      commit = vi.fn().mockResolvedValue({ sets: [{ command: 'COMMIT', columns: null, rows: null, rowsAffected: 0, truncated: false, durationMs: 1 }], notices: [], txStatus: 'idle', error: null });
      rollback = vi.fn().mockResolvedValue({ sets: [{ command: 'ROLLBACK', columns: null, rows: null, rowsAffected: 0, truncated: false, durationMs: 1 }], notices: [], txStatus: 'idle', error: null });
      fake.db.set({ setAutoCommit, commit, rollback });
    });

    /** Manual mode, then an UPDATE that opens the transaction. */
    async function inTransaction() {
      const o = await open('update users set name = 1');
      await o.user.click(button('db.manual'));
      expect(setAutoCommit).toHaveBeenCalledWith('tab', 'c1', false);
      // No transaction yet: nothing to commit.
      expect((button('db.commit') as HTMLButtonElement).disabled).toBe(true);
      query.mockResolvedValue({ sets: [{ command: 'UPDATE 1', columns: null, rows: null, rowsAffected: 1, truncated: false, durationMs: 1 }], notices: [], txStatus: 'transaction', error: null });
      await select(o.view, 3);
      await o.user.click(button('db.execute'));
      expect(await screen.findByText(t('db.transaction_open'))).toBeTruthy();
      // Auto-commit cannot come back while the transaction is open.
      expect((button('db.auto_commit') as HTMLButtonElement).disabled).toBe(true);
      return o;
    }

    it('commits the open transaction', async () => {
      const { user } = await inTransaction();
      await user.click(button('db.commit'));
      expect(commit).toHaveBeenCalledWith('tab', 'c1');
      await waitFor(() => expect(screen.queryByText(t('db.transaction_open'))).toBeNull());
      expect((button('db.commit') as HTMLButtonElement).disabled).toBe(true);
      expect((button('db.auto_commit') as HTMLButtonElement).disabled).toBe(false);
      await user.click(screen.getByRole('button', { name: tr('db.output') }));
      expect(screen.getByText('COMMIT')).toBeTruthy();
    });

    it('rolls back the open transaction', async () => {
      const { user } = await inTransaction();
      await user.click(button('db.rollback'));
      expect(rollback).toHaveBeenCalledWith('tab', 'c1');
      expect(commit).not.toHaveBeenCalled();
      await waitFor(() => expect(screen.queryByText(t('db.transaction_open'))).toBeNull());
      await user.click(screen.getByRole('button', { name: tr('db.output') }));
      expect(screen.getByText('ROLLBACK')).toBeTruthy();
    });

    it('shows a refused commit: the server message, and the transaction state it reports', async () => {
      const { user } = await inTransaction();
      commit.mockResolvedValue({ sets: [], notices: [], txStatus: 'failed', error: { message: 'deferred constraint violated', detail: '', hint: '', code: '23503', position: 0 } });
      await user.click(button('db.commit'));
      expect(await screen.findByText(t('db.commit_failed'))).toBeTruthy();
      expect(screen.getAllByText('deferred constraint violated').length).toBeGreaterThan(0);
      expect(screen.getByText(t('db.transaction_failed'))).toBeTruthy();
      // Still something to roll back.
      expect((button('db.rollback') as HTMLButtonElement).disabled).toBe(false);
    });

    it('shows a commit that could not reach the server', async () => {
      const { user } = await inTransaction();
      commit.mockRejectedValue(new Error('connection lost'));
      await user.click(button('db.commit'));
      expect(await screen.findByText(t('db.commit_failed'))).toBeTruthy();
      expect(screen.getByText('connection lost')).toBeTruthy();
      expect((button('db.commit') as HTMLButtonElement).disabled).toBe(false);
    });

    it('keeps auto-commit when the server refuses the mode change', async () => {
      setAutoCommit.mockRejectedValue(new Error('not allowed'));
      const { user } = await open('select 1');
      await user.click(button('db.manual'));
      expect(await screen.findByText(t('db.unable_to_change_mode'))).toBeTruthy();
      expect(screen.queryByRole('button', { name: t('db.commit') })).toBeNull();
    });
  });
});
