import { describe, expect, it } from 'vitest';
import type { Settings } from '../api';
import { legacyGraphics, resolutionMode } from './resolution';

const settings = (s: Partial<Settings>) => s as Settings;

describe('resolutionMode', () => {
  it('defaults to auto without settings', () => {
    expect(resolutionMode(null)).toBe('auto');
    expect(resolutionMode(settings({}))).toBe('auto');
  });

  it('uses the explicit setting', () => {
    expect(resolutionMode(settings({ rdpResolution: 'hidpi' }))).toBe('hidpi');
    expect(resolutionMode(settings({ rdpResolution: 'logical' }))).toBe('logical');
    expect(resolutionMode(settings({ rdpResolution: 'auto' }))).toBe('auto');
  });

  it('prefers the explicit setting over the legacy "no HiDPI" option', () => {
    expect(resolutionMode(settings({ rdpResolution: 'hidpi', rdpNoHiDpi: true }))).toBe('hidpi');
    expect(resolutionMode(settings({ rdpResolution: 'auto', rdpNoHiDpi: true }))).toBe('auto');
  });

  it('migrates the legacy "no HiDPI" option when the mode is unset or unknown', () => {
    expect(resolutionMode(settings({ rdpNoHiDpi: true }))).toBe('logical');
    expect(resolutionMode(settings({ rdpResolution: '' as never, rdpNoHiDpi: true }))).toBe('logical');
    expect(resolutionMode(settings({ rdpResolution: 'bogus' as never, rdpNoHiDpi: false }))).toBe('auto');
  });

  it('remembers connections without graphics pipeline for the run', () => {
    legacyGraphics.add('c1');
    expect(legacyGraphics.has('c1')).toBe(true);
    legacyGraphics.delete('c1');
    expect(legacyGraphics.has('c1')).toBe(false);
  });
});
