// SQL console shortcuts on macOS, with the real CodeMirror editor: ⌘ is the
// command modifier, Ctrl+Enter stays with the editor. CodeMirror reads the
// platform once, when it loads: this file runs as macOS
// (SqlConsole.flows.test.tsx runs as Windows).
import { act, cleanup, screen, waitFor } from '@testing-library/react';
import { EditorSelection } from '@codemirror/state';
import { EditorView } from '@codemirror/view';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { t } from '../i18n';
import { shortcutLabel } from '../shortcuts';
import type { DbApi, Fake } from '../test/fakeDbApi';
import { eachPlatform, renderUI } from '../test/render';
import SqlConsole from './SqlConsole';

vi.hoisted(() => {
  Object.defineProperty(window.navigator, 'platform', { value: 'MacIntel', configurable: true });
});

const fake = vi.hoisted(() => ({ db: undefined as unknown as Fake<DbApi> }));
vi.mock('./dbapi', async (orig) => {
  const { makeFake } = await import('../test/fakeDbApi');
  fake.db = makeFake<DbApi>('dbapi');
  return { ...(await orig<typeof import('./dbapi')>()), dbapi: fake.db.api };
});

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

const SCRIPT = 'select 1;\nselect name from users;\nselect 3;';
let query: ReturnType<typeof vi.fn>;
beforeEach(() => {
  query = vi.fn().mockResolvedValue({ sets: [], notices: [], txStatus: 'idle', error: null });
  fake.db.reset({ completion: vi.fn().mockResolvedValue({ schemas: [], tables: {} }), closeConsole: vi.fn().mockResolvedValue(undefined), query });
});
afterEach(cleanup);

async function open() {
  const r = renderUI(<SqlConsole tabId="tab" consoleId="c1" db="shop" databases={['shop']} onDbChange={() => {}} initialSql={SCRIPT} active />);
  const content = await waitFor(() => {
    const el = document.querySelector<HTMLElement>('.cm-content');
    if (!el) throw new Error('editor not loaded');
    return el;
  });
  const view = EditorView.findFromDOM(content)!;
  await act(() => view.dispatch({ selection: EditorSelection.cursor(SCRIPT.indexOf('name')) }));
  content.focus();
  return { ...r, view };
}

describe('SqlConsole shortcuts', () => {
  eachPlatform(['darwin'], () => {
    it('runs the statement under the cursor with ⌘↵, as the button title says', async () => {
      const { user } = await open();
      expect(screen.getByRole('button', { name: t('db.execute') }).title).toBe(t('db.execute_selection_or_current_key', { key: '⌘↵' }));
      await user.keyboard('{Meta>}{Enter}{/Meta}');
      expect(query).toHaveBeenCalledWith('tab', 'c1', 'shop', 'select name from users');
    });

    it('runs the script with ⇧⌘↵', async () => {
      const { user } = await open();
      expect(screen.getByRole('button', { name: t('db.execute_entire_script') }).title).toContain(shortcutLabel('Shift+Mod+Enter'));
      await user.keyboard('{Meta>}{Shift>}{Enter}{/Shift}{/Meta}');
      expect(query).toHaveBeenCalledWith('tab', 'c1', 'shop', SCRIPT);
    });

    it('leaves Ctrl+Enter to the editor', async () => {
      const { user } = await open();
      await user.keyboard('{Control>}{Enter}{/Control}');
      expect(query).not.toHaveBeenCalled();
    });
  });
});
