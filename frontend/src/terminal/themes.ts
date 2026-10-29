// Color themes of the terminal tabs (SSH, psql): built-in themes and the
// user's custom themes (Settings.terminalThemes, saved by the Go side).
import type { Settings } from '../api';

/** The xterm.js theme keys a theme defines. */
export const COLOR_KEYS = [
  'background', 'foreground', 'cursor', 'selectionBackground',
  'black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white',
  'brightBlack', 'brightRed', 'brightGreen', 'brightYellow', 'brightBlue', 'brightMagenta', 'brightCyan', 'brightWhite',
] as const;

export type ColorKey = (typeof COLOR_KEYS)[number];
export type ThemeColors = Record<ColorKey, string>;

export interface BuiltinTheme {
  id: string;
  /** Proper name of the theme; translated names are in TerminalThemeSettings. */
  name?: string;
  dark: boolean;
  colors: ThemeColors;
}

/** A custom theme, as saved in the settings (store.TerminalTheme). */
export interface CustomTheme {
  id: string;
  name: string;
  /** Built-in theme it was created from: provides the colors it lacks. */
  base: string;
  colors: Partial<Record<ColorKey, string>>;
}

/** "" in the settings: the terminal follows the application theme. */
export const AUTO = '';

const ansi = (c: string[]): Pick<ThemeColors, Exclude<ColorKey, 'background' | 'foreground' | 'cursor' | 'selectionBackground'>> => ({
  black: c[0], red: c[1], green: c[2], yellow: c[3], blue: c[4], magenta: c[5], cyan: c[6], white: c[7],
  brightBlack: c[8], brightRed: c[9], brightGreen: c[10], brightYellow: c[11],
  brightBlue: c[12], brightMagenta: c[13], brightCyan: c[14], brightWhite: c[15],
});

const solarized = ansi(['#073642', '#dc322f', '#859900', '#b58900', '#268bd2', '#d33682', '#2aa198', '#eee8d5',
  '#002b36', '#cb4b16', '#586e75', '#657b83', '#839496', '#6c71c4', '#93a1a1', '#fdf6e3']);

export const BUILTIN_THEMES: BuiltinTheme[] = [
  {
    id: 'pam-dark', dark: true,
    colors: {
      background: '#14161b', foreground: '#d8dee9', cursor: '#5eb1ff', selectionBackground: '#2c4a6e',
      ...ansi(['#1d2026', '#f2777a', '#99cc99', '#ffcc66', '#6699cc', '#cc99cc', '#66cccc', '#d3d0c8',
        '#5c6370', '#ff8a8d', '#b5e8b5', '#ffd98a', '#8cbcf0', '#e0b3e0', '#8ae6e6', '#ffffff']),
    },
  },
  {
    id: 'pam-light', dark: false,
    colors: {
      background: '#fbfcfd', foreground: '#24292f', cursor: '#0969da', selectionBackground: '#b6d7ff',
      ...ansi(['#24292f', '#cf222e', '#116329', '#9a6700', '#0969da', '#8250df', '#1b7c83', '#6e7781',
        '#57606a', '#a40e26', '#1a7f37', '#633c01', '#218bff', '#a475f9', '#3192aa', '#8c959f']),
    },
  },
  {
    id: 'darcula', name: 'Darcula', dark: true,
    colors: {
      background: '#2b2b2b', foreground: '#a9b7c6', cursor: '#bbbbbb', selectionBackground: '#214283',
      ...ansi(['#000000', '#ff6b68', '#a8c023', '#d6bf55', '#5394ec', '#ae8abe', '#299999', '#999999',
        '#555555', '#ff8785', '#a8c023', '#ffff00', '#7eaef1', '#ff99ff', '#6cdada', '#ffffff']),
    },
  },
  {
    id: 'ide-light', dark: false,
    colors: {
      background: '#ffffff', foreground: '#080808', cursor: '#000000', selectionBackground: '#a6d2ff',
      ...ansi(['#000000', '#f0524f', '#5c962c', '#a68a0d', '#3993d4', '#a771bf', '#00a3a3', '#808080',
        '#595959', '#ff4050', '#4fc414', '#e5bf00', '#1fb0ff', '#ed7eed', '#00e5e5', '#ffffff']),
    },
  },
  {
    id: 'monokai', name: 'Monokai', dark: true,
    colors: {
      background: '#272822', foreground: '#f8f8f2', cursor: '#f8f8f0', selectionBackground: '#49483e',
      ...ansi(['#272822', '#f92672', '#a6e22e', '#f4bf75', '#66d9ef', '#ae81ff', '#a1efe4', '#f8f8f2',
        '#75715e', '#f92672', '#a6e22e', '#f4bf75', '#66d9ef', '#ae81ff', '#a1efe4', '#f9f8f5']),
    },
  },
  {
    id: 'dracula', name: 'Dracula', dark: true,
    colors: {
      background: '#282a36', foreground: '#f8f8f2', cursor: '#f8f8f2', selectionBackground: '#44475a',
      ...ansi(['#21222c', '#ff5555', '#50fa7b', '#f1fa8c', '#bd93f9', '#ff79c6', '#8be9fd', '#f8f8f2',
        '#6272a4', '#ff6e6e', '#69ff94', '#ffffa5', '#d6acff', '#ff92df', '#a4ffff', '#ffffff']),
    },
  },
  {
    id: 'one-dark', name: 'One Dark', dark: true,
    colors: {
      background: '#282c34', foreground: '#abb2bf', cursor: '#528bff', selectionBackground: '#3e4451',
      ...ansi(['#282c34', '#e06c75', '#98c379', '#e5c07b', '#61afef', '#c678dd', '#56b6c2', '#abb2bf',
        '#5c6370', '#e06c75', '#98c379', '#e5c07b', '#61afef', '#c678dd', '#56b6c2', '#ffffff']),
    },
  },
  {
    id: 'nord', name: 'Nord', dark: true,
    colors: {
      background: '#2e3440', foreground: '#d8dee9', cursor: '#d8dee9', selectionBackground: '#434c5e',
      ...ansi(['#3b4252', '#bf616a', '#a3be8c', '#ebcb8b', '#81a1c1', '#b48ead', '#88c0d0', '#e5e9f0',
        '#4c566a', '#bf616a', '#a3be8c', '#ebcb8b', '#81a1c1', '#b48ead', '#8fbcbb', '#eceff4']),
    },
  },
  {
    id: 'solarized-dark', dark: true,
    colors: { background: '#002b36', foreground: '#839496', cursor: '#93a1a1', selectionBackground: '#073642', ...solarized },
  },
  {
    id: 'solarized-light', dark: false,
    colors: { background: '#fdf6e3', foreground: '#657b83', cursor: '#586e75', selectionBackground: '#eee8d5', ...solarized },
  },
  {
    id: 'high-contrast', dark: true,
    colors: {
      background: '#000000', foreground: '#ffffff', cursor: '#ffffff', selectionBackground: '#1a5fb4',
      ...ansi(['#000000', '#ff5555', '#55ff55', '#ffff55', '#5c9dff', '#ff55ff', '#55ffff', '#e0e0e0',
        '#808080', '#ff8080', '#80ff80', '#ffff80', '#80b3ff', '#ff80ff', '#80ffff', '#ffffff']),
    },
  },
];

const builtin = (id: string) => BUILTIN_THEMES.find((th) => th.id === id);

/** A CSS hex color (#rgb, #rrggbb or #rrggbbaa). */
export const isColor = (v: unknown): v is string => typeof v === 'string' && /^#([0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})$/i.test(v);

/** #rgb / #rrggbbaa → #rrggbb, for <input type="color">. */
export function toInputColor(v: string): string {
  if (!isColor(v)) return '#000000';
  const h = v.slice(1);
  if (h.length === 3) return '#' + [...h].map((c) => c + c).join('').toLowerCase();
  return '#' + h.slice(0, 6).toLowerCase();
}

/** Built-in theme following the application theme (dark / light). */
export const autoTheme = (appTheme: Settings['theme']) => builtin(appTheme === 'light' ? 'pam-light' : 'pam-dark')!;

/** Complete colors of a custom theme: its valid colors over those of its base. */
export function customColors(th: CustomTheme): ThemeColors {
  const base = (builtin(th.base) ?? builtin('pam-dark')!).colors;
  const out = { ...base };
  for (const k of COLOR_KEYS) {
    const v = th.colors?.[k];
    if (isColor(v)) out[k] = v;
  }
  return out;
}

/** Colors of the terminal for the settings (unknown theme: automatic). */
export function resolveTerminalTheme(s: Pick<Settings, 'theme' | 'terminalTheme' | 'terminalThemes'>): ThemeColors {
  const id = s.terminalTheme || AUTO;
  if (id !== AUTO) {
    const custom = s.terminalThemes?.find((th) => th.id === id);
    if (custom) return customColors(custom);
    const b = builtin(id);
    if (b) return b.colors;
  }
  return autoTheme(s.theme).colors;
}

/** A new custom theme with the given colors. */
export function newCustomTheme(name: string, base: string, colors: ThemeColors): CustomTheme {
  return { id: `custom-${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`, name, base, colors: { ...colors } };
}

/** JSON to share a custom theme (name + complete colors). */
export function exportTheme(th: CustomTheme): string {
  return JSON.stringify({ name: th.name, colors: customColors(th) }, null, 2);
}

// Key names of other terminal theme formats, mapped to ours.
const ALIASES: Record<string, ColorKey> = {
  purple: 'magenta', brightPurple: 'brightMagenta', cursorColor: 'cursor', selection: 'selectionBackground',
};

/**
 * Reads a shared theme: this application's export ({name, colors}), an xterm.js
 * theme object, or a Windows Terminal color scheme (purple, cursorColor…).
 * Throws when no color is recognized.
 */
export function importTheme(json: string, fallbackName: string): CustomTheme {
  const data = JSON.parse(json) as Record<string, unknown>;
  if (!data || typeof data !== 'object') throw new Error('not an object');
  const src = (data.colors && typeof data.colors === 'object' ? data.colors : data) as Record<string, unknown>;
  const colors: Partial<Record<ColorKey, string>> = {};
  for (const [k, v] of Object.entries(src)) {
    const key = (COLOR_KEYS as readonly string[]).includes(k) ? (k as ColorKey) : ALIASES[k];
    if (key && isColor(v)) colors[key] = v.toLowerCase();
  }
  if (!Object.keys(colors).length) throw new Error('no color');
  // Missing colors: from the built-in theme of the same brightness.
  const dark = !isColor(colors.background) || luminance(colors.background) < 0.5;
  const name = typeof data.name === 'string' && data.name.trim() ? data.name.trim() : fallbackName;
  return newCustomTheme(name, dark ? 'pam-dark' : 'pam-light', customColors({ id: '', name, base: dark ? 'pam-dark' : 'pam-light', colors }));
}

/** Relative luminance (0 black … 1 white) of a hex color. */
export function luminance(color: string): number {
  const h = toInputColor(color).slice(1);
  const [r, g, b] = [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16) / 255);
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
