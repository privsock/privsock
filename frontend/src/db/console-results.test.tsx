import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { setLanguage, t } from '../i18n';
import ConsoleResults, { fmtMs, OutputEntry, setMessage } from './console-results';

afterEach(() => {
  cleanup();
  setLanguage('fr');
});

describe('fmtMs', () => {
  it('formats durations in the language, rounding before choosing the unit', () => {
    setLanguage('en');
    expect(fmtMs(0.25)).toBe(t('db.duration_ms', { n: '0.25' }));
    expect(fmtMs(12.4)).toBe(t('db.duration_ms', { n: '12' }));
    expect(fmtMs(999.7)).toBe(t('db.duration_s', { n: '1' }));
    expect(fmtMs(1234)).toBe(t('db.duration_s', { n: '1.23' }));
    expect(fmtMs(59999)).toBe(t('db.duration_min_s', { m: 1, s: 0 }));
    expect(fmtMs(119500)).toBe(t('db.duration_min_s', { m: 2, s: 0 }));
    expect(fmtMs(125400)).toBe(t('db.duration_min_s', { m: 2, s: 5 }));
  });

  it('never shows 60 seconds', () => {
    for (const ms of [59995, 59999, 119500, 179999]) expect(fmtMs(ms)).not.toMatch(/\b60\b/);
  });

  it('names a result without command tag', () => {
    expect(setMessage({ command: '', columns: null, rows: null, rowsAffected: 0, truncated: false, durationMs: 3 })).toBe(`${t('db.command_ok')} — ${fmtMs(3)}`);
  });
});

describe('output log', () => {
  const entries = (from: number, n: number): OutputEntry[] =>
    Array.from({ length: n }, (_, i) => ({ id: from + i, time: new Date(0), kind: 'info' as const, text: `line ${from + i}` }));
  const ui = (output: OutputEntry[]) => (
    <ConsoleResults result={null} output={output} tab="output" onTab={() => {}} running={false} elapsed={0} onGotoError={() => {}} onClearOutput={() => {}} onOpenSql={() => {}} />
  );

  it('keeps scrolling to the end once the log is full (2000 entries)', () => {
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    const { rerender } = render(ui(entries(1, 2000)));
    scroll.mockClear();
    // Same length, newer entries (the oldest dropped).
    rerender(ui(entries(2, 2000)));
    expect(scroll).toHaveBeenCalled();
  });
});
