import { afterAll, describe, expect, it } from 'vitest';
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

  it('keeps the detected platform when the OS is unknown', () => {
    setPlatform('darwin');
    setPlatform('');
    expect(isMacPlatform()).toBe(true);
  });
});
