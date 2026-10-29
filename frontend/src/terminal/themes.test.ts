import { describe, expect, it } from 'vitest';
import {
  AUTO, BUILTIN_THEMES, COLOR_KEYS, customColors, CustomTheme, exportTheme, importTheme, isColor, luminance,
  newCustomTheme, resolveTerminalTheme, toInputColor,
} from './themes';

const settings = (over: Partial<{ theme: 'dark' | 'light'; terminalTheme: string; terminalThemes: CustomTheme[] | null }> = {}) => ({
  theme: 'dark' as const,
  terminalTheme: AUTO,
  terminalThemes: null,
  ...over,
});

describe('built-in themes', () => {
  it('define every color as a hex color, with unique ids', () => {
    expect(new Set(BUILTIN_THEMES.map((th) => th.id)).size).toBe(BUILTIN_THEMES.length);
    for (const th of BUILTIN_THEMES) {
      for (const k of COLOR_KEYS) expect(isColor(th.colors[k]), `${th.id}.${k} = ${th.colors[k]}`).toBe(true);
      expect(Object.keys(th.colors).sort()).toEqual([...COLOR_KEYS].sort());
    }
  });

  it('are flagged dark or light consistently with their background', () => {
    for (const th of BUILTIN_THEMES) expect(luminance(th.colors.background) < 0.5, th.id).toBe(th.dark);
  });

  it('keep the text readable on the background', () => {
    for (const th of BUILTIN_THEMES) {
      expect(Math.abs(luminance(th.colors.foreground) - luminance(th.colors.background)), th.id).toBeGreaterThan(0.3);
    }
  });

  it('include the usual editor themes', () => {
    const ids = BUILTIN_THEMES.map((th) => th.id);
    for (const id of ['darcula', 'monokai', 'dracula', 'solarized-dark', 'solarized-light']) expect(ids).toContain(id);
  });
});

describe('resolveTerminalTheme', () => {
  it('follows the application theme in automatic mode', () => {
    expect(resolveTerminalTheme(settings()).background).toBe('#14161b');
    expect(resolveTerminalTheme(settings({ theme: 'light' })).background).toBe('#fbfcfd');
  });

  it('uses the chosen built-in theme whatever the application theme', () => {
    expect(resolveTerminalTheme(settings({ theme: 'light', terminalTheme: 'monokai' })).background).toBe('#272822');
    expect(resolveTerminalTheme(settings({ terminalTheme: 'darcula' })).foreground).toBe('#a9b7c6');
  });

  it('uses a custom theme, completed by its base theme', () => {
    const th: CustomTheme = { id: 'custom-1', name: 'Mine', base: 'darcula', colors: { background: '#101010', red: '#ff0000' } };
    const c = resolveTerminalTheme(settings({ terminalTheme: 'custom-1', terminalThemes: [th] }));
    expect(c.background).toBe('#101010');
    expect(c.red).toBe('#ff0000');
    expect(c.foreground).toBe('#a9b7c6'); // from Darcula
  });

  it('ignores invalid custom colors (being typed) and unknown bases', () => {
    const th: CustomTheme = { id: 'c', name: 'x', base: 'nope', colors: { background: '#12', foreground: 'red' } };
    const c = customColors(th);
    expect(c.background).toBe('#14161b');
    expect(c.foreground).toBe('#d8dee9');
  });

  it('falls back to automatic for a deleted or unknown theme', () => {
    expect(resolveTerminalTheme(settings({ terminalTheme: 'custom-gone' })).background).toBe('#14161b');
    expect(resolveTerminalTheme(settings({ theme: 'light', terminalTheme: 'nope', terminalThemes: [] })).background).toBe('#fbfcfd');
  });
});

describe('custom themes', () => {
  it('get unique ids and their own copy of the colors', () => {
    const base = BUILTIN_THEMES[0].colors;
    const a = newCustomTheme('A', 'pam-dark', base);
    const b = newCustomTheme('B', 'pam-dark', base);
    expect(a.id).not.toBe(b.id);
    expect(a.id).toMatch(/^custom-/);
    a.colors.red = '#000000';
    expect(base.red).not.toBe('#000000');
  });

  it('export and import round trip', () => {
    const th = newCustomTheme('Mine', 'monokai', { ...BUILTIN_THEMES.find((b) => b.id === 'monokai')!.colors, cursor: '#ff00ff' });
    const back = importTheme(exportTheme(th), 'Imported');
    expect(back.name).toBe('Mine');
    expect(back.id).not.toBe(th.id);
    expect(customColors(back)).toEqual(customColors(th));
  });

  it('import Windows Terminal color schemes (purple, cursorColor)', () => {
    const scheme = JSON.stringify({
      name: 'Campbell', background: '#0C0C0C', foreground: '#CCCCCC', cursorColor: '#FFFFFF', selectionBackground: '#FFFFFF',
      black: '#0C0C0C', red: '#C50F1F', green: '#13A10E', yellow: '#C19C00', blue: '#0037DA', purple: '#881798', cyan: '#3A96DD',
      white: '#CCCCCC', brightBlack: '#767676', brightRed: '#E74856', brightGreen: '#16C60C', brightYellow: '#F9F1A5',
      brightBlue: '#3B78FF', brightPurple: '#B4009E', brightCyan: '#61D6D6', brightWhite: '#F2F2F2',
    });
    const th = importTheme(scheme, 'Imported');
    const c = customColors(th);
    expect(th.name).toBe('Campbell');
    expect(c.magenta).toBe('#881798');
    expect(c.brightMagenta).toBe('#b4009e');
    expect(c.cursor).toBe('#ffffff');
  });

  it('import a partial xterm.js theme, completed from a theme of the same brightness', () => {
    const light = importTheme(JSON.stringify({ background: '#fafafa', foreground: '#111111' }), 'Imported');
    expect(light.name).toBe('Imported');
    expect(light.base).toBe('pam-light');
    expect(customColors(light).red).toBe('#cf222e');
    const dark = importTheme(JSON.stringify({ red: '#ff0000' }), 'Imported');
    expect(dark.base).toBe('pam-dark');
  });

  it('refuse what is not a theme', () => {
    expect(() => importTheme('not json', 'x')).toThrow();
    expect(() => importTheme('{"name":"empty"}', 'x')).toThrow();
    expect(() => importTheme('{"background":"blue"}', 'x')).toThrow();
    expect(() => importTheme('null', 'x')).toThrow();
  });
});

describe('color helpers', () => {
  it('validate hex colors', () => {
    for (const ok of ['#fff', '#ABCDEF', '#12345678']) expect(isColor(ok)).toBe(true);
    for (const bad of ['fff', '#ff', '#ggg', 'red', '', null, 12]) expect(isColor(bad)).toBe(false);
  });

  it('normalize colors for the color picker', () => {
    expect(toInputColor('#ABC')).toBe('#aabbcc');
    expect(toInputColor('#11223344')).toBe('#112233');
    expect(toInputColor('oops')).toBe('#000000');
  });
});
