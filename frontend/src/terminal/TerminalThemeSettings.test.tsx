import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import type { Settings } from '../api';
import { AskProvider } from '../components/Ask';
import { setLanguage } from '../i18n';
import TerminalThemeSettings from './TerminalThemeSettings';
import { customColors, resolveTerminalTheme } from './themes';

const clipboard = { text: '' };
vi.mock('../api', () => ({
  api: {
    copy: vi.fn(async (text: string) => {
      clipboard.text = text;
    }),
    clipboardText: vi.fn(async () => clipboard.text),
  },
}));

// The texts below are the French ones.
beforeAll(() => setLanguage('fr'));
afterEach(cleanup);

// Holds the settings like the settings dialog does, exposing the latest value.
let current: Settings;
function Harness({ initial }: { initial: Partial<Settings> }) {
  const [s, setS] = useState({ theme: 'dark', terminalTheme: '', terminalThemes: null, ...initial } as Settings);
  current = s;
  return <TerminalThemeSettings s={s} update={(p) => setS((prev) => ({ ...prev, ...p }))} />;
}

function setup(initial: Partial<Settings> = {}) {
  const user = userEvent.setup();
  render(
    <AskProvider>
      <Harness initial={initial} />
    </AskProvider>,
  );
  return user;
}

const select = () => screen.getByRole('combobox') as HTMLSelectElement;

describe('TerminalThemeSettings', () => {
  it('lists automatic, the built-in themes and the custom ones', () => {
    setup({ terminalThemes: [{ id: 'custom-1', name: 'Mine', base: 'darcula', colors: {} }] });
    const labels = [...select().options].map((o) => o.textContent);
    expect(labels[0]).toMatch(/Automatique/);
    expect(labels).toEqual(expect.arrayContaining(['Darcula', 'Monokai', 'PAM sombre', 'Mine']));
  });

  it('selects a built-in theme and previews it', async () => {
    const user = setup();
    await user.selectOptions(select(), 'monokai');
    expect(current.terminalTheme).toBe('monokai');
    const preview = document.querySelector('.theme-preview') as HTMLElement;
    expect(preview.style.background).toBe('rgb(39, 40, 34)'); // #272822
    expect(screen.queryByText('Nom du thème')).toBeNull(); // no editor for built-in themes
  });

  it('customizes the shown theme into an editable copy', async () => {
    const user = setup({ terminalTheme: 'darcula' });
    await user.click(screen.getByRole('button', { name: /Personnaliser/ }));
    expect(current.terminalThemes).toHaveLength(1);
    const th = current.terminalThemes![0];
    expect(current.terminalTheme).toBe(th.id);
    expect(th.name).toBe('Darcula (personnalisé)');
    expect(th.base).toBe('darcula');
    expect(customColors(th)).toEqual(resolveTerminalTheme({ theme: 'dark', terminalTheme: 'darcula', terminalThemes: null }));

    // Edit the name and a color (text field and color picker).
    const name = screen.getByLabelText('Nom du thème');
    await user.clear(name);
    await user.type(name, 'Prod');
    expect(current.terminalThemes![0].name).toBe('Prod');
    const hex = screen.getByLabelText('Fond', { selector: 'input.mono' });
    await user.clear(hex);
    await user.type(hex, '#101010');
    expect(current.terminalThemes![0].colors.background).toBe('#101010');
    fireEvent.input(screen.getByLabelText('Rouge vif', { selector: 'input[type=color]' }), { target: { value: '#ff0000' } });
    expect(current.terminalThemes![0].colors.brightRed).toBe('#ff0000');
    expect(resolveTerminalTheme(current).background).toBe('#101010');
  });

  it('customizes an unknown theme (removed meanwhile) as the automatic one', async () => {
    const user = setup({ terminalTheme: 'custom-gone' });
    await user.click(screen.getByRole('button', { name: /Personnaliser/ }));
    const th = current.terminalThemes![0];
    expect(th.name).toMatch(/^Automatique/);
    expect(th.base).toBe('pam-dark'); // the automatic theme of the dark interface
  });

  it('keeps the previous color while a hex value is being typed', async () => {
    const user = setup({ terminalTheme: 'custom-1', terminalThemes: [{ id: 'custom-1', name: 'Mine', base: 'nord', colors: {} }] });
    const hex = screen.getByLabelText('Texte', { selector: 'input.mono' });
    await user.clear(hex);
    await user.type(hex, '#12');
    expect(hex.getAttribute('aria-invalid')).toBe('true');
    expect(resolveTerminalTheme(current).foreground).toBe('#d8dee9'); // Nord's, until valid
  });

  it('exports to and imports from the clipboard', async () => {
    const user = setup({ terminalTheme: 'custom-1', terminalThemes: [{ id: 'custom-1', name: 'Mine', base: 'monokai', colors: { cursor: '#ff00ff' } }] });
    await user.click(screen.getByRole('button', { name: /Exporter/ }));
    expect(JSON.parse(clipboard.text)).toMatchObject({ name: 'Mine', colors: { cursor: '#ff00ff', background: '#272822' } });
    await user.click(screen.getByRole('button', { name: /Importer/ }));
    expect(current.terminalThemes).toHaveLength(2);
    expect(current.terminalTheme).toBe(current.terminalThemes![1].id);
    expect(customColors(current.terminalThemes![1]).cursor).toBe('#ff00ff');
  });

  it('reports a clipboard without theme and changes nothing', async () => {
    clipboard.text = 'hello';
    const user = setup();
    await user.click(screen.getByRole('button', { name: /Importer/ }));
    expect(current.terminalThemes).toBeNull();
    expect(current.terminalTheme).toBe('');
  });

  it('deletes a custom theme after confirmation, back to automatic', async () => {
    const user = setup({ terminalTheme: 'custom-1', terminalThemes: [{ id: 'custom-1', name: 'Mine', base: 'nord', colors: {} }] });
    await user.click(screen.getByRole('button', { name: /^Supprimer$/ }));
    expect(screen.getByText(/« Mine » sera supprimé/)).toBeTruthy();
    const buttons = screen.getAllByRole('button', { name: /^Supprimer$/ });
    await user.click(buttons[buttons.length - 1]); // confirmation dialog
    expect(current.terminalThemes).toEqual([]);
    expect(current.terminalTheme).toBe('');
  });
});
