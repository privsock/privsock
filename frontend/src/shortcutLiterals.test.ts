// Source guard: key symbols are written by shortcutLabel (shortcuts.ts) for
// the platform, never by hand in the code (a "⌘" shown on Windows, an "↵"
// that does not follow the platform). Comments may name the keys.
import { describe, expect, it } from 'vitest';

const sources = import.meta.glob<string>('./**/*.{ts,tsx}', { query: '?raw', import: 'default', eager: true });

const SYMBOLS = /[⌘⌥⇧⌃⌫⌦↵]/;
const isTest = (path: string) => /\.test\.tsx?$/.test(path);

/** The code without its comments (line and block), line numbers kept. */
function stripComments(src: string): string {
  return src
    .replace(/\/\*[\s\S]*?\*\//g, (c) => c.replace(/[^\n]/g, ' '))
    .replace(/(^|[^:\\])\/\/.*$/gm, (m, before: string) => before);
}

describe('key symbols in the sources', () => {
  it('finds the sources', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(50);
    expect(Object.keys(sources)).toContain('./shortcuts.ts');
  });

  it('strips the comments only', () => {
    const code = stripComments('a // ⌘F\nb /* ⌘\n ⌥ */ c "https://x" // ⇧\nd("↵")');
    expect(code.split('\n').map((l) => l.trim())).toEqual(['a', 'b', 'c "https://x"', 'd("↵")']);
  });

  it('are only written by shortcuts.ts', () => {
    const found: string[] = [];
    for (const [path, src] of Object.entries(sources)) {
      if (path === './shortcuts.ts' || isTest(path)) continue;
      stripComments(src)
        .split('\n')
        .forEach((line, i) => {
          if (SYMBOLS.test(line)) found.push(`${path.slice(2)}:${i + 1}: ${line.trim()}`);
        });
    }
    expect(found, 'use shortcutLabel() (shortcuts.ts) for key symbols').toEqual([]);
  });
});
