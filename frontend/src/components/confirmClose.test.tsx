import { cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { t } from '../i18n';
import { AskProvider, CheckboxAnswer, useAsk } from './Ask';
import { confirmCloseSession } from './confirmClose';
import { plain } from '../testText';

const mocks = vi.hoisted(() => ({ setConfirmCloseSession: vi.fn() }));
vi.mock('../api', async (orig) => ({ ...(await orig<typeof import('../api')>()), api: mocks }));

const results: unknown[] = [];
/** Buttons of the dialog's footer (the title bar has its own close button). */
const footer = () => within(document.querySelector<HTMLElement>('.modal-footer')!);
const flush = () => new Promise((r) => setTimeout(r, 0));

beforeEach(() => {
  results.length = 0;
  mocks.setConfirmCloseSession.mockReset().mockResolvedValue(undefined);
});
afterEach(cleanup);

function WithCheckbox() {
  const ask = useAsk();
  return (
    <button onClick={async () => results.push(await ask.confirmWithCheckbox({ title: 'Fermer', message: 'Fermer la session ?', confirmLabel: 'Fermer', checkbox: 'Ne plus demander' }))}>
      go
    </button>
  );
}

function Close({ confirm }: { confirm: boolean }) {
  const ask = useAsk();
  return <button onClick={async () => results.push(await confirmCloseSession(ask, { confirmCloseSession: confirm }, 'srv01'))}>close</button>;
}

describe('confirmWithCheckbox', () => {
  it('returns the checkbox state with the answer', async () => {
    const user = userEvent.setup();
    render(
      <AskProvider>
        <WithCheckbox />
      </AskProvider>,
    );
    await user.click(screen.getByText('go'));
    const box = screen.getByRole('checkbox', { name: 'Ne plus demander' }) as HTMLInputElement;
    expect(box.checked).toBe(false);
    await user.click(box);
    await user.click(footer().getByRole('button', { name: 'Fermer' }));
    await flush();
    // Canceled: never "checked" (nothing to remember).
    await user.click(screen.getByText('go'));
    await user.click(screen.getByRole('checkbox', { name: 'Ne plus demander' }));
    await user.keyboard('{Escape}');
    await flush();
    expect(results).toEqual([{ ok: true, checked: true }, { ok: false, checked: false }] satisfies CheckboxAnswer[]);
  });

  it('keeps the plain confirmation without a checkbox', async () => {
    const user = userEvent.setup();
    function Plain() {
      const ask = useAsk();
      return <button onClick={async () => results.push(await ask.confirm({ title: 'Q', message: 'Sûr ?' }))}>plain</button>;
    }
    render(
      <AskProvider>
        <Plain />
      </AskProvider>,
    );
    await user.click(screen.getByText('plain'));
    expect(screen.queryByRole('checkbox')).toBeNull();
    await user.click(screen.getByRole('button', { name: t('ask.confirm') }));
    await flush();
    expect(results).toEqual([true]);
  });
});

describe('confirmCloseSession', () => {
  it('asks with "Don\'t ask again", which turns the confirmation off', async () => {
    const user = userEvent.setup();
    render(
      <AskProvider>
        <Close confirm />
      </AskProvider>,
    );
    await user.click(screen.getByText('close'));
    expect(screen.getByText(plain(t('app.close_session_message', { name: 'srv01' })))).toBeTruthy();
    await user.click(screen.getByRole('checkbox', { name: t('app.dont_ask_again') }));
    await user.click(footer().getByRole('button', { name: t('common.close') }));
    await flush();
    expect(results).toEqual([true]);
    expect(mocks.setConfirmCloseSession).toHaveBeenCalledWith(false);
  });

  it('does not save anything when confirmed without the checkbox, nor when canceled', async () => {
    const user = userEvent.setup();
    render(
      <AskProvider>
        <Close confirm />
      </AskProvider>,
    );
    await user.click(screen.getByText('close'));
    await user.click(footer().getByRole('button', { name: t('common.close') }));
    await user.click(screen.getByText('close'));
    await user.click(screen.getByRole('button', { name: t('common.cancel') }));
    await flush();
    expect(results).toEqual([true, false]);
    expect(mocks.setConfirmCloseSession).not.toHaveBeenCalled();
  });

  it('closes without asking once turned off', async () => {
    const user = userEvent.setup();
    render(
      <AskProvider>
        <Close confirm={false} />
      </AskProvider>,
    );
    await user.click(screen.getByText('close'));
    await flush();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(results).toEqual([true]);
  });
});
