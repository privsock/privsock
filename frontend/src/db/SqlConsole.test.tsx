import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { t } from '../i18n';
import { isMacPlatform, setPlatform, shortcutLabel } from '../shortcuts';
import type { DbApi, Fake } from '../test/fakeDbApi';
import SqlConsole from './SqlConsole';

const fake = vi.hoisted(() => ({ db: undefined as unknown as Fake<DbApi> }));
vi.mock('./dbapi', async (orig) => {
  const { makeFake } = await import('../test/fakeDbApi');
  fake.db = makeFake<DbApi>('dbapi');
  return { ...(await orig<typeof import('./dbapi')>()), dbapi: fake.db.api };
});
// The editor is not under test (CodeMirror needs a layout jsdom has not).
vi.mock('./console-editor', () => ({ createEditor: () => ({ destroy() {}, focus() {}, dispatch() {}, state: { doc: { toString: () => '', length: 0 } } }), setCompletion() {} }));

beforeEach(() => {
  fake.db.reset({ completion: vi.fn().mockResolvedValue({ schemas: [], tables: {} }), closeConsole: vi.fn().mockResolvedValue(undefined) });
});
const wasMac = isMacPlatform();
afterEach(() => {
  cleanup();
  setPlatform(wasMac ? 'darwin' : 'linux');
});

describe('SqlConsole', () => {
  it('shows the run shortcut through the translated text, as the platform writes it', () => {
    for (const os of ['darwin', 'windows']) {
      setPlatform(os);
      render(<SqlConsole tabId="tab" consoleId="c1" db="shop" databases={['shop']} onDbChange={() => {}} active={false} />);
      const run = screen.getByRole('button', { name: t('db.execute') });
      expect(run.title).toBe(t('db.execute_selection_or_current_key', { key: shortcutLabel('Mod+Enter') }));
      cleanup();
    }
  });
});
