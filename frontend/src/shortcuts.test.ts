import { afterAll, describe, expect, it } from 'vitest';
import de from './i18n/de.json';
import en from './i18n/en.json';
import es from './i18n/es.json';
import fr from './i18n/fr.json';
import it_ from './i18n/it.json';
import { deleteShortcut, isMacPlatform, modPrefix, setPlatform, shortcutLabel } from './shortcuts';

describe('shortcut labels', () => {
  const initial = isMacPlatform();
  afterAll(() => setPlatform(initial ? 'darwin' : 'linux'));

  it('uses the macOS symbols on macOS', () => {
    setPlatform('darwin');
    expect(shortcutLabel('Mod+Enter')).toBe('⌘↵');
    expect(shortcutLabel('Mod+C')).toBe('⌘C');
    expect(shortcutLabel('Shift+Mod+Enter')).toBe('⇧⌘↵');
    expect(shortcutLabel('Alt+Shift+E')).toBe('⌥⇧E');
    expect(shortcutLabel('F5')).toBe('F5');
    expect(modPrefix()).toBe('⌘');
    // No forward delete key on macOS laptops: the handlers take ⌘⌫.
    expect(deleteShortcut()).toBe('⌘⌫');
  });

  it('spells the keys out elsewhere', () => {
    for (const os of ['windows', 'linux']) {
      setPlatform(os);
      expect(shortcutLabel('Mod+Enter')).toBe('Ctrl+Enter');
      expect(shortcutLabel('Mod+C')).toBe('Ctrl+C');
      expect(shortcutLabel('Shift+Mod+Enter')).toBe('Shift+Ctrl+Enter');
      expect(shortcutLabel('F2')).toBe('F2');
      expect(modPrefix()).toBe('Ctrl+');
      expect(deleteShortcut()).toBe('Del');
    }
  });

  it('labels the shortcuts shown in menus and toolbars per platform', () => {
    setPlatform('darwin');
    expect([shortcutLabel('Mod+F'), shortcutLabel('Enter'), shortcutLabel('Ctrl+Alt+Enter'), shortcutLabel('Alt+Shift+↑'), shortcutLabel('Mod+Shift+W')]).toEqual([
      '⌘F',
      '↵',
      '⌃⌥↵',
      '⌥⇧↑',
      '⌘⇧W',
    ]);
    setPlatform('windows');
    expect([shortcutLabel('Mod+F'), shortcutLabel('Enter'), shortcutLabel('Ctrl+Alt+Enter'), shortcutLabel('Alt+Shift+↑'), shortcutLabel('Mod+Shift+W')]).toEqual([
      'Ctrl+F',
      'Enter',
      'Ctrl+Alt+Enter',
      'Alt+Shift+↑',
      'Ctrl+Shift+W',
    ]);
  });

  // A shortcut written in a text would show the macOS symbols everywhere:
  // texts take it as a {key} placeholder filled by shortcutLabel.
  it('writes no macOS key symbol in the translated texts', () => {
    for (const [lang, catalog] of Object.entries({ de, en, es, fr, it: it_ })) {
      for (const [key, text] of Object.entries(catalog as Record<string, string>)) {
        expect(/[⌘⌥⇧⌃⌫⌦↵]/.test(text), `${lang} ${key}: ${text}`).toBe(false);
      }
    }
  });

  it('keeps the detected platform when the OS is unknown', () => {
    setPlatform('darwin');
    setPlatform('');
    expect(isMacPlatform()).toBe(true);
  });
});
