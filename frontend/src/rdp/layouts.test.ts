import { afterEach, describe, expect, it, vi } from 'vitest';
import { layoutFor, SC_ALTGR, SC_SHIFT, SC_SPACE, supportedLayouts } from './layouts';
import { buttonFlags, PTR_FLAGS_BUTTON1, PTR_FLAGS_BUTTON2, PTR_FLAGS_BUTTON3, PTR_FLAGS_HWHEEL, PTR_FLAGS_WHEEL, scancodes, wheelFlags } from './keymap';

const US = 0x409;
const UK = 0x809;
const FR = 0x40c;
const BE = 0x80c;
const CH_FR = 0x100c;
const CH_DE = 0x807;
const DE = 0x407;
const ES = 0x40a;
const IT = 0x410;
const ALL = [US, UK, FR, BE, CH_FR, CH_DE, DE, ES, IT];

const ASCII = Array.from({ length: 0x7f - 0x20 }, (_, i) => String.fromCharCode(0x20 + i));

const strokes = (id: number, ch: string) => layoutFor(id)!.strokes(ch);

describe('layout tables', () => {
  afterEach(() => vi.resetModules());

  it('have the expected number of keys (no console.error at load)', async () => {
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    vi.resetModules();
    const mod = await import('./layouts');
    expect(error).not.toHaveBeenCalled();
    expect(mod.supportedLayouts.length).toBe(ALL.length);
  });

  it('cover the nine supported layouts and nothing else', () => {
    expect([...supportedLayouts].sort()).toEqual([...ALL].sort());
    expect(layoutFor(0x411)).toBeNull();
    expect(layoutFor(0)).toBeNull();
  });

  it('are built once per layout (cached)', () => {
    expect(layoutFor(FR)).toBe(layoutFor(FR));
  });

  it('can type every printable ASCII character (Italian has no ` and ~)', () => {
    for (const id of ALL) {
      const missing = ASCII.filter((ch) => !strokes(id, ch));
      expect(missing, `layout ${id.toString(16)}`).toEqual(id === IT ? ['`', '~'] : []);
    }
  });

  it('types every ASCII character on US with a single stroke, Shift at most', () => {
    for (const ch of ASCII) {
      const s = strokes(US, ch)!;
      expect(s, ch).toHaveLength(1);
      expect(s[0].mods.every((m) => m === SC_SHIFT), ch).toBe(true);
    }
  });

  it('types letters and digits without AltGr on every layout', () => {
    const plain = 'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789';
    for (const id of ALL) {
      for (const ch of plain) {
        const s = strokes(id, ch)!;
        expect(s, `${id.toString(16)} ${ch}`).toHaveLength(1);
        expect(s[0].mods.includes(SC_ALTGR), `${id.toString(16)} ${ch}`).toBe(false);
      }
    }
  });

  it('maps upper-case letters to Shift + the key of the lower-case letter', () => {
    for (const id of ALL) {
      for (const ch of 'abcdefghijklmnopqrstuvwxyz') {
        const lower = strokes(id, ch)![0];
        expect(strokes(id, ch.toUpperCase()), `${id.toString(16)} ${ch}`).toEqual([{ sc: lower.sc, mods: [SC_SHIFT] }]);
      }
    }
  });

  it('places AZERTY, QWERTZ and QWERTY letters on their physical keys', () => {
    expect(strokes(FR, 'a')).toEqual([{ sc: scancodes.KeyQ, mods: [] }]);
    expect(strokes(FR, 'm')).toEqual([{ sc: scancodes.Semicolon, mods: [] }]);
    expect(strokes(BE, 'w')).toEqual([{ sc: scancodes.KeyZ, mods: [] }]);
    expect(strokes(DE, 'z')).toEqual([{ sc: scancodes.KeyY, mods: [] }]);
    expect(strokes(US, 'a')).toEqual([{ sc: scancodes.KeyA, mods: [] }]);
  });

  it('types the ISO key characters (< >) and the hash key', () => {
    expect(strokes(FR, '<')).toEqual([{ sc: scancodes.IntlBackslash, mods: [] }]);
    expect(strokes(FR, '>')).toEqual([{ sc: scancodes.IntlBackslash, mods: [SC_SHIFT] }]);
    expect(strokes(DE, '|')).toEqual([{ sc: scancodes.IntlBackslash, mods: [SC_ALTGR] }]);
    expect(strokes(UK, '#')).toEqual([{ sc: scancodes.Backslash, mods: [] }]);
    expect(strokes(DE, "'")).toEqual([{ sc: scancodes.Backslash, mods: [SC_SHIFT] }]);
  });

  it('prefers a key typing the character directly over a dead key', () => {
    // FR: ^ is the dead key right of P and AltGr+9 (direct).
    expect(strokes(FR, '^')).toEqual([{ sc: scancodes.Digit9, mods: [SC_ALTGR] }]);
    // CH: ¨ is a dead key (normal level) only.
    expect(strokes(CH_FR, '¨')).toEqual([
      { sc: scancodes.BracketRight, mods: [] },
      { sc: SC_SPACE, mods: [] },
    ]);
  });

  it('types a lone dead key followed by a space', () => {
    expect(strokes(DE, '^')).toEqual([
      { sc: scancodes.Backquote, mods: [] },
      { sc: SC_SPACE, mods: [] },
    ]);
    expect(strokes(DE, '`')).toEqual([
      { sc: scancodes.Equal, mods: [SC_SHIFT] },
      { sc: SC_SPACE, mods: [] },
    ]);
    expect(strokes(FR, '~')).toEqual([
      { sc: scancodes.Digit2, mods: [SC_ALTGR] },
      { sc: SC_SPACE, mods: [] },
    ]);
    expect(strokes(ES, '¨')).toEqual([
      { sc: scancodes.Quote, mods: [SC_SHIFT] },
      { sc: SC_SPACE, mods: [] },
    ]);
  });

  it('composes accented letters with the dead key of the server layout', () => {
    // FR: dead ^ (not AltGr+9) then the letter.
    expect(strokes(FR, 'ô')).toEqual([
      { sc: scancodes.BracketLeft, mods: [] },
      { sc: scancodes.KeyO, mods: [] },
    ]);
    expect(strokes(FR, 'Ô')).toEqual([
      { sc: scancodes.BracketLeft, mods: [] },
      { sc: scancodes.KeyO, mods: [SC_SHIFT] },
    ]);
    // FR: ñ = AltGr+é (dead ~) then n; ï = Shift+dead ¨ then i.
    expect(strokes(FR, 'ñ')).toEqual([
      { sc: scancodes.Digit2, mods: [SC_ALTGR] },
      { sc: scancodes.KeyN, mods: [] },
    ]);
    expect(strokes(FR, 'ï')).toEqual([
      { sc: scancodes.BracketLeft, mods: [SC_SHIFT] },
      { sc: scancodes.KeyI, mods: [] },
    ]);
    // ES: à = dead ` then a; ñ is a key of its own.
    expect(strokes(ES, 'à')).toEqual([
      { sc: scancodes.BracketLeft, mods: [] },
      { sc: scancodes.KeyA, mods: [] },
    ]);
    expect(strokes(ES, 'ñ')).toEqual([{ sc: scancodes.Semicolon, mods: [] }]);
    // DE: á = dead ´ then a; ü direct.
    expect(strokes(DE, 'á')).toEqual([
      { sc: scancodes.Equal, mods: [] },
      { sc: scancodes.KeyA, mods: [] },
    ]);
    expect(strokes(DE, 'ü')).toEqual([{ sc: scancodes.BracketLeft, mods: [] }]);
    // BE: ã = AltGr+= (dead ~) then a.
    expect(strokes(BE, 'ã')).toEqual([
      { sc: scancodes.Slash, mods: [SC_ALTGR] },
      { sc: scancodes.KeyQ, mods: [] },
    ]);
  });

  it('cannot type accented letters without a dead key nor letters outside the layout', () => {
    expect(strokes(US, 'ê')).toBeNull();
    expect(strokes(IT, 'ê')).toBeNull();
    expect(strokes(FR, 'ő')).toBeNull(); // double acute: no dead key for it
    expect(strokes(FR, 'ç̂')).toBeNull(); // two combining marks
    expect(strokes(FR, 'ß')).toBeNull();
    expect(strokes(DE, 'ß')).toEqual([{ sc: scancodes.Minus, mods: [] }]);
    expect(strokes(US, '')).toBeNull();
  });

  it('uses AltGr+Shift on the Italian layout for braces', () => {
    expect(strokes(IT, '{')).toEqual([{ sc: scancodes.BracketLeft, mods: [SC_SHIFT, SC_ALTGR] }]);
    expect(strokes(IT, '[')).toEqual([{ sc: scancodes.BracketLeft, mods: [SC_ALTGR] }]);
  });

  it('types the euro sign with AltGr on European layouts', () => {
    expect(strokes(US, '€')).toBeNull();
    for (const id of [UK, FR, BE, CH_FR, CH_DE, DE, ES, IT]) {
      expect(strokes(id, '€')?.[0].mods, id.toString(16)).toEqual([SC_ALTGR]);
    }
  });

  it('types the space bar', () => {
    for (const id of ALL) expect(strokes(id, ' ')).toEqual([{ sc: SC_SPACE, mods: [] }]);
  });
});

describe('scancodes and mouse flags', () => {
  it('uses extended scancodes for navigation keys, right modifiers and Windows keys', () => {
    for (const code of ['ArrowUp', 'ArrowDown', 'Home', 'End', 'Delete', 'Insert', 'ControlRight', 'AltRight', 'MetaLeft', 'MetaRight', 'NumpadEnter']) {
      expect(scancodes[code] & 0x100, code).toBe(0x100);
    }
    expect(scancodes.AltRight).toBe(SC_ALTGR);
    expect(scancodes.ShiftLeft).toBe(SC_SHIFT);
    expect(scancodes.Space).toBe(SC_SPACE);
  });

  it('has no duplicate scancode', () => {
    const values = Object.values(scancodes);
    expect(new Set(values).size).toBe(values.length);
  });

  it('maps DOM mouse buttons to RDP button flags', () => {
    expect(buttonFlags[0]).toBe(PTR_FLAGS_BUTTON1);
    expect(buttonFlags[1]).toBe(PTR_FLAGS_BUTTON3);
    expect(buttonFlags[2]).toBe(PTR_FLAGS_BUTTON2);
  });

  it('encodes wheel rotation as 9-bit two complement, 120 per notch, at most 2 notches', () => {
    const rot = (f: number) => {
      const r = f & 0x1ff;
      return r & 0x100 ? r - 0x200 : r;
    };
    // Scrolling down (positive delta) is a negative rotation.
    expect(rot(wheelFlags(100, false))).toBe(-240);
    expect(rot(wheelFlags(50, false))).toBe(-120);
    expect(rot(wheelFlags(-50, false))).toBe(120);
    // Large deltas are clamped, small ones still scroll one notch.
    expect(rot(wheelFlags(5000, false))).toBe(-240);
    expect(rot(wheelFlags(-5000, false))).toBe(240);
    expect(rot(wheelFlags(3, false))).toBe(-120);
    expect(rot(wheelFlags(-3, false))).toBe(120);
  });

  it('flags vertical and horizontal wheels', () => {
    expect(wheelFlags(50, false) & PTR_FLAGS_WHEEL).toBe(PTR_FLAGS_WHEEL);
    expect(wheelFlags(50, false) & PTR_FLAGS_HWHEEL).toBe(0);
    expect(wheelFlags(50, true) & PTR_FLAGS_HWHEEL).toBe(PTR_FLAGS_HWHEEL);
    expect(wheelFlags(50, true) & PTR_FLAGS_WHEEL).toBe(0);
  });
});
