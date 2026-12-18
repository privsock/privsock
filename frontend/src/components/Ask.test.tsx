import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeAll, describe, expect, it } from 'vitest';
import { setLanguage } from '../i18n';
import { AskProvider, useAsk } from './Ask';

// The texts below are the French ones.
beforeAll(() => setLanguage('fr'));
afterEach(cleanup);

const results: unknown[] = [];

function Confirm() {
  const ask = useAsk();
  return (
    <button onClick={async () => results.push(await ask.confirm({ title: 'Supprimer ?', message: 'Supprimer « srv1 » ?', confirmLabel: 'Supprimer', danger: true }))}>
      go-confirm
    </button>
  );
}

function Prompt({ initial }: { initial?: string }) {
  const ask = useAsk();
  return <button onClick={async () => results.push(await ask.prompt({ title: 'Renommer', label: 'Nom', initial }))}>go-prompt</button>;
}

const flush = () => new Promise((r) => setTimeout(r, 0));

function setup(ui: React.ReactNode) {
  results.length = 0;
  const user = userEvent.setup();
  render(<AskProvider>{ui}</AskProvider>);
  return user;
}

describe('useAsk — confirm', () => {
  it('resolves true when confirmed and closes the dialog', async () => {
    const user = setup(<Confirm />);
    await user.click(screen.getByText('go-confirm'));
    expect(screen.getByText('Supprimer « srv1 » ?')).toBeTruthy();
    const ok = screen.getByRole('button', { name: 'Supprimer' });
    expect(ok.className).toContain('danger');
    await user.click(ok);
    await flush();
    expect(results).toEqual([true]);
    expect(screen.queryByText('Supprimer « srv1 » ?')).toBeNull();
  });

  it('resolves false on Cancel, on Escape and on a backdrop click', async () => {
    const user = setup(<Confirm />);
    await user.click(screen.getByText('go-confirm'));
    await user.click(screen.getByRole('button', { name: 'Annuler' }));
    await user.click(screen.getByText('go-confirm'));
    await user.keyboard('{Escape}');
    await user.click(screen.getByText('go-confirm'));
    await user.click(document.querySelector('.modal-backdrop')!);
    await flush();
    expect(results).toEqual([false, false, false]);
  });

  it('resolves false without a provider (no native dialog in the web view)', async () => {
    results.length = 0;
    const user = userEvent.setup();
    render(<Confirm />);
    await user.click(screen.getByText('go-confirm'));
    await flush();
    expect(results).toEqual([false]);
  });
});

describe('useAsk — several questions', () => {
  function Both() {
    const ask = useAsk();
    return (
      <button
        onClick={() => {
          ask.confirm({ title: 'Premier', message: 'premier ?' }).then((v) => results.push(['premier', v]));
          ask.prompt({ title: 'Second', label: 'Nom' }).then((v) => results.push(['second', v]));
        }}
      >
        go-both
      </button>
    );
  }

  it('asks them in turn and resolves every promise', async () => {
    const user = setup(<Both />);
    await user.click(screen.getByText('go-both'));
    // One dialog at a time: the first question first.
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(screen.getByRole('dialog', { name: 'Premier' })).toBeTruthy();
    await user.keyboard('{Escape}');
    await flush();
    expect(results).toEqual([['premier', false]]);
    expect(screen.getByRole('dialog', { name: 'Second' })).toBeTruthy();
    await user.keyboard('srv{Enter}');
    await flush();
    expect(results).toEqual([['premier', false], ['second', 'srv']]);
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});

describe('useAsk — prompt', () => {
  it('selects the name without extension and returns the value on Enter', async () => {
    const user = setup(<Prompt initial="rapport.final.pdf" />);
    await user.click(screen.getByText('go-prompt'));
    const input = screen.getByRole('textbox') as HTMLInputElement;
    // The name is selected without its extension.
    expect(input.value).toBe('rapport.final.pdf');
    expect([input.selectionStart, input.selectionEnd]).toEqual([0, 'rapport.final'.length]);
    await user.keyboard('nouveau{Enter}');
    await flush();
    expect(results).toEqual(['nouveau.pdf']);
  });

  it('trims the value', async () => {
    const user = setup(<Prompt />);
    await user.click(screen.getByText('go-prompt'));
    await user.type(screen.getByRole('textbox'), '  srv 2  ');
    await user.click(screen.getByRole('button', { name: 'Valider' }));
    await flush();
    expect(results).toEqual(['srv 2']);
  });

  it('cannot be validated empty and returns null when canceled', async () => {
    const user = setup(<Prompt />);
    await user.click(screen.getByText('go-prompt'));
    const ok = screen.getByRole('button', { name: 'Valider' }) as HTMLButtonElement;
    expect(ok.disabled).toBe(true);
    await user.type(screen.getByRole('textbox'), '   {Enter}');
    expect(results).toEqual([]);
    await user.click(screen.getByRole('button', { name: 'Annuler' }));
    await flush();
    expect(results).toEqual([null]);
  });
});

function PromptMachine() {
  const ask = useAsk();
  return (
    <button
      onClick={async () =>
        results.push(
          await ask.prompt({
            title: 'Machine cible',
            label: 'Machine',
            initial: 'dc01.corp.local',
            suggestions: ['dc01.corp.local', 'srv01.corp.local'],
            suggestionsLabel: 'Machines du compte',
            validate: (v) => (v.includes(' ') ? 'Nom invalide' : ''),
          }),
        )
      }
    >
      go-machine
    </button>
  );
}

describe('useAsk — prompt with suggestions and validation', () => {
  it('selects the whole value, fills in a suggestion clicked, submits one double-clicked', async () => {
    const user = setup(<PromptMachine />);
    await user.click(screen.getByText('go-machine'));
    const input = screen.getByRole('textbox') as HTMLInputElement;
    expect([input.selectionStart, input.selectionEnd]).toEqual([0, 'dc01.corp.local'.length]);
    expect(screen.getByRole('button', { name: 'dc01.corp.local' }).getAttribute('aria-pressed')).toBe('true');
    await user.click(screen.getByRole('button', { name: 'srv01.corp.local' }));
    expect(input.value).toBe('srv01.corp.local');
    await user.dblClick(screen.getByRole('button', { name: 'dc01.corp.local' }));
    await flush();
    expect(results).toEqual(['dc01.corp.local']);
  });

  it('refuses an invalid value and says why', async () => {
    const user = setup(<PromptMachine />);
    await user.click(screen.getByText('go-machine'));
    const input = screen.getByRole('textbox');
    await user.clear(input);
    await user.type(input, 'srv 01{Enter}');
    expect(results).toEqual([]);
    expect(screen.getByRole('alert').textContent).toBe('Nom invalide');
    expect((screen.getByRole('button', { name: 'Valider' }) as HTMLButtonElement).disabled).toBe(true);
  });
});

function Choose({ initial }: { initial?: string }) {
  const ask = useAsk();
  const choices = [{ value: 'PSM-RDP', label: 'PSM-RDP', badge: 'default' }, { value: 'PSM-ADUC', label: 'PSM-ADUC' }, { value: 'PSM-DNS', label: 'PSM-DNS' }];
  return <button onClick={async () => results.push(await ask.choose({ title: 'Composant', choices, initial, confirmLabel: 'Ouvrir' }))}>go-choose</button>;
}

describe('useAsk — choose', () => {
  it('preselects the initial choice (the first otherwise) and resolves the one confirmed', async () => {
    const user = setup(<Choose />);
    await user.click(screen.getByText('go-choose'));
    expect((screen.getByRole('radio', { name: /PSM-RDP/ }) as HTMLInputElement).checked).toBe(true);
    expect(screen.getByText('default')).toBeTruthy();
    await user.click(screen.getByRole('radio', { name: /PSM-DNS/ }));
    await user.click(screen.getByRole('button', { name: 'Ouvrir' }));
    await flush();
    expect(results).toEqual(['PSM-DNS']);
    expect(screen.queryByRole('radio')).toBeNull();
  });

  it('takes Enter on a choice, and null when canceled', async () => {
    const user = setup(<Choose initial="PSM-ADUC" />);
    await user.click(screen.getByText('go-choose'));
    const aduc = screen.getByRole('radio', { name: /PSM-ADUC/ }) as HTMLInputElement;
    expect(aduc.checked).toBe(true);
    expect(document.activeElement).toBe(aduc);
    await user.keyboard('{Enter}');
    await flush();
    await user.click(screen.getByText('go-choose'));
    await user.click(screen.getByRole('button', { name: 'Annuler' }));
    await flush();
    expect(results).toEqual(['PSM-ADUC', null]);
  });
});
