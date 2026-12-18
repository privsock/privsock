import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { KeyboardSender } from './keyboard';
import { scancodes } from './keymap';
import { SC_ALTGR, SC_SHIFT, SC_SPACE } from './layouts';
import { setPlatform } from '../shortcuts';

// Windows KLIDs of the server layouts with a table.
const US = 0x409;
const UK = 0x809;
const FR = 0x40c;
const BE = 0x80c;
const CH_FR = 0x100c;
const CH_DE = 0x807;
const DE = 0x407;
const ES = 0x40a;
const IT = 0x410;

const SC_CTRL = scancodes.ControlLeft;
const SC_ALT = scancodes.AltLeft;
const SC_META = scancodes.MetaLeft;
const SC_ENTER = scancodes.Enter;
const SC_TAB = scancodes.Tab;

type Msg = { t: string; c?: number; d?: boolean; r?: boolean; s?: string };

interface EvOpts {
  shift?: boolean;
  ctrl?: boolean;
  alt?: boolean;
  meta?: boolean;
  altGraph?: boolean;
  repeat?: boolean;
}

/** KeyboardEvent-like object (only the fields KeyboardSender reads). */
function ev(code: string, key: string, o: EvOpts = {}): KeyboardEvent {
  return {
    code,
    key,
    repeat: !!o.repeat,
    shiftKey: !!o.shift,
    ctrlKey: !!o.ctrl,
    altKey: !!o.alt,
    metaKey: !!o.meta,
    getModifierState: (m: string) => m === 'AltGraph' && !!o.altGraph,
  } as unknown as KeyboardEvent;
}

const k = (c: number, d: boolean, r = false): Msg => ({ t: 'k', c, d, r });
/** Expected messages of one key press with modifiers held around it. */
const tap = (sc: number, mods: number[] = []): Msg[] => [
  ...mods.map((m) => k(m, true)),
  k(sc, true),
  k(sc, false),
  ...[...mods].reverse().map((m) => k(m, false)),
];
const typed = (s: string): Msg => ({ t: 'type', s });

function setup(layout = 0) {
  const sent: Msg[] = [];
  const kb = new KeyboardSender((m) => sent.push(m as Msg));
  kb.setLayout(layout);
  /** Returns the messages sent since the last call. */
  const take = () => sent.splice(0, sent.length);
  return { kb, sent, take };
}

/** Local French AZERTY keyboard (codes are physical US positions). */
const AZ = {
  a: () => ev('KeyQ', 'a'),
  q: () => ev('KeyA', 'q'),
  z: () => ev('KeyW', 'z'),
  w: () => ev('KeyZ', 'w'),
  m: () => ev('Semicolon', 'm'),
  e: () => ev('KeyE', 'e'),
  amp: () => ev('Digit1', '&'),
  eAcute: () => ev('Digit2', 'é'),
  one: () => ev('Digit1', '1', { shift: true }),
  // Windows / Linux AltGr: Ctrl+Alt with the AltGraph modifier state.
  at: () => ev('Digit0', '@', { ctrl: true, alt: true, altGraph: true }),
  euro: () => ev('KeyE', '€', { ctrl: true, alt: true, altGraph: true }),
  hash: () => ev('Digit3', '#', { ctrl: true, alt: true, altGraph: true }),
  circumflexDead: () => ev('BracketLeft', 'Dead'),
  eCirc: () => ev('KeyE', 'ê'),
  eDiaer: () => ev('KeyE', 'ë', { shift: false }),
  ECirc: () => ev('KeyE', 'Ê', { shift: true }),
};

/** Types one character key on the local keyboard, held modifiers around it. */
function press(kb: KeyboardSender, e: KeyboardEvent, mods: string[] = []) {
  for (const m of mods) kb.handle(ev(m, m.replace(/(Left|Right)$/, '')), true, 'unicode');
  kb.handle(e, true, 'unicode');
  kb.handle(e, false, 'unicode');
  for (const m of [...mods].reverse()) kb.handle(ev(m, m.replace(/(Left|Right)$/, '')), false, 'unicode');
}

describe('KeyboardSender — scancode mode', () => {
  it('sends physical keys whatever the server layout', () => {
    const { kb, take } = setup(US);
    expect(kb.handle(AZ.a(), true, 'scancode')).toBe(true);
    expect(kb.handle(AZ.a(), false, 'scancode')).toBe(true);
    // AZERTY "a" is the physical Q key: the server layout decides the character.
    expect(take()).toEqual(tap(scancodes.KeyQ));
  });

  it('forwards Shift and AltGr as keys, AltGr being the extended right Alt', () => {
    const { kb, take } = setup(FR);
    kb.handle(ev('ShiftLeft', 'Shift'), true, 'scancode');
    kb.handle(AZ.one(), true, 'scancode');
    kb.handle(AZ.one(), false, 'scancode');
    kb.handle(ev('ShiftLeft', 'Shift'), false, 'scancode');
    expect(take()).toEqual(tap(scancodes.Digit1, [SC_SHIFT]));

    kb.handle(ev('AltRight', 'AltGraph'), true, 'scancode');
    kb.handle(AZ.at(), true, 'scancode');
    kb.handle(AZ.at(), false, 'scancode');
    kb.handle(ev('AltRight', 'AltGraph'), false, 'scancode');
    expect(take()).toEqual(tap(scancodes.Digit0, [SC_ALTGR]));
  });

  it('marks auto-repeat on keydown only', () => {
    const { kb, take } = setup();
    kb.handle(ev('ArrowDown', 'ArrowDown'), true, 'scancode');
    kb.handle(ev('ArrowDown', 'ArrowDown', { repeat: true }), true, 'scancode');
    kb.handle(ev('ArrowDown', 'ArrowDown', { repeat: true }), false, 'scancode');
    const sc = scancodes.ArrowDown;
    expect(take()).toEqual([k(sc, true), k(sc, true, true), k(sc, false)]);
  });

  it('forwards lock keys and dead keys as physical keys', () => {
    const { kb, take } = setup();
    kb.handle(ev('CapsLock', 'CapsLock'), true, 'scancode');
    kb.handle(AZ.circumflexDead(), true, 'scancode');
    expect(take()).toEqual([k(scancodes.CapsLock, true), k(scancodes.BracketLeft, true)]);
  });

  it('does not handle keys without a scancode', () => {
    const { kb, take } = setup();
    expect(kb.handle(ev('Fn', 'Fn'), true, 'scancode')).toBe(false);
    expect(kb.handle(ev('', 'a'), true, 'scancode')).toBe(false);
    expect(take()).toEqual([]);
  });

  it('releaseAll releases every key still down, once', () => {
    const { kb, take } = setup();
    kb.handle(ev('ControlLeft', 'Control'), true, 'scancode');
    kb.handle(ev('ShiftLeft', 'Shift'), true, 'scancode');
    kb.handle(ev('KeyT', 't'), true, 'scancode');
    take();
    kb.releaseAll();
    expect(take()).toEqual([k(SC_CTRL, false), k(SC_SHIFT, false), k(scancodes.KeyT, false)]);
    kb.releaseAll();
    expect(take()).toEqual([]);
  });
});

describe('KeyboardSender — characters mode, AZERTY keyboard', () => {
  it('types letters at their position on the server layout', () => {
    const { kb, take } = setup(US);
    press(kb, AZ.a());
    press(kb, AZ.q());
    press(kb, AZ.z());
    press(kb, AZ.w());
    press(kb, AZ.m());
    expect(take()).toEqual([
      ...tap(scancodes.KeyA),
      ...tap(scancodes.KeyQ),
      ...tap(scancodes.KeyZ),
      ...tap(scancodes.KeyW),
      ...tap(scancodes.KeyM),
    ]);
  });

  it('types the same letters as physical keys on a French server', () => {
    const { kb, take } = setup(FR);
    press(kb, AZ.a());
    press(kb, AZ.m());
    expect(take()).toEqual([...tap(scancodes.KeyQ), ...tap(scancodes.Semicolon)]);
  });

  it('types QWERTZ letters on German and Swiss servers', () => {
    for (const id of [DE, CH_DE, CH_FR]) {
      const { kb, take } = setup(id);
      press(kb, ev('KeyW', 'z'));
      press(kb, ev('KeyY', 'y'));
      expect(take()).toEqual([...tap(scancodes.KeyY), ...tap(scancodes.KeyZ)]);
    }
  });

  it('does not forward the local Shift: digits typed with Shift on AZERTY are plain digits on QWERTY', () => {
    const { kb, take } = setup(US);
    press(kb, AZ.one(), ['ShiftLeft']);
    expect(take()).toEqual(tap(scancodes.Digit1));
  });

  it('adds Shift when the server layout needs it', () => {
    const { kb, take } = setup(US);
    press(kb, AZ.amp()); // & = Shift+7 on US
    press(kb, ev('KeyA', 'Q', { shift: true }), ['ShiftLeft']);
    expect(take()).toEqual([...tap(scancodes.Digit7, [SC_SHIFT]), ...tap(scancodes.KeyQ, [SC_SHIFT])]);
  });

  it('types AZERTY digits with Shift on a French server and & without', () => {
    const { kb, take } = setup(FR);
    press(kb, AZ.one(), ['ShiftLeft']);
    press(kb, AZ.amp());
    expect(take()).toEqual([...tap(scancodes.Digit1, [SC_SHIFT]), ...tap(scancodes.Digit1)]);
  });

  it('types AltGr characters (Ctrl+Alt on Windows) with the server modifiers only', () => {
    const cases: [number, Msg[]][] = [
      [US, tap(scancodes.Digit2, [SC_SHIFT])], // @ = Shift+2
      [UK, tap(scancodes.Quote, [SC_SHIFT])], // @ = Shift+'
      [FR, tap(scancodes.Digit0, [SC_ALTGR])], // @ = AltGr+à
      [BE, tap(scancodes.Digit2, [SC_ALTGR])], // @ = AltGr+é
      [DE, tap(scancodes.KeyQ, [SC_ALTGR])], // @ = AltGr+Q
      [CH_FR, tap(scancodes.Digit2, [SC_ALTGR])],
      [CH_DE, tap(scancodes.Digit2, [SC_ALTGR])],
      [ES, tap(scancodes.Digit2, [SC_ALTGR])],
      [IT, tap(scancodes.Semicolon, [SC_ALTGR])], // @ = AltGr+ò
    ];
    for (const [id, expected] of cases) {
      const { kb, take } = setup(id);
      press(kb, AZ.at(), ['ControlLeft', 'AltRight']);
      expect(take(), `layout ${id.toString(16)}`).toEqual(expected);
    }
  });

  it('types # and € with the server layout or falls back to a Unicode event', () => {
    const us = setup(US);
    press(us.kb, AZ.hash(), ['ControlLeft', 'AltRight']);
    press(us.kb, AZ.euro(), ['ControlLeft', 'AltRight']);
    expect(us.take()).toEqual([...tap(scancodes.Digit3, [SC_SHIFT]), typed('€')]);

    const uk = setup(UK);
    press(uk.kb, AZ.hash(), ['ControlLeft', 'AltRight']);
    press(uk.kb, AZ.euro(), ['ControlLeft', 'AltRight']);
    expect(uk.take()).toEqual([...tap(scancodes.Backslash), ...tap(scancodes.Digit4, [SC_ALTGR])]);

    const de = setup(DE);
    press(de.kb, AZ.euro(), ['ControlLeft', 'AltRight']);
    expect(de.take()).toEqual(tap(scancodes.KeyE, [SC_ALTGR]));
  });

  it('types é directly, via AltGr, via a dead accent or as a Unicode event depending on the layout', () => {
    const cases: [number, Msg[]][] = [
      [FR, tap(scancodes.Digit2)],
      [BE, tap(scancodes.Digit2)],
      [CH_FR, tap(scancodes.Semicolon)],
      [CH_DE, tap(scancodes.Semicolon, [SC_SHIFT])],
      [IT, tap(scancodes.BracketLeft, [SC_SHIFT])],
      [UK, tap(scancodes.KeyE, [SC_ALTGR])],
      [DE, [...tap(scancodes.Equal), ...tap(scancodes.KeyE)]], // ´ dead key then e
      [ES, [...tap(scancodes.Quote), ...tap(scancodes.KeyE)]], // ´ dead key then e
      [US, [typed('é')]],
    ];
    for (const [id, expected] of cases) {
      const { kb, take } = setup(id);
      press(kb, AZ.eAcute());
      expect(take(), `layout ${id.toString(16)}`).toEqual(expected);
    }
  });

  it('ignores the local dead key and composes ê with the server dead key', () => {
    const cases: [number, Msg[]][] = [
      // FR: ^ is both a dead key (key right of P) and AltGr+9: the dead key composes.
      [FR, [...tap(scancodes.BracketLeft), ...tap(scancodes.KeyE)]],
      [BE, [...tap(scancodes.BracketLeft), ...tap(scancodes.KeyE)]],
      [DE, [...tap(scancodes.Backquote), ...tap(scancodes.KeyE)]],
      [CH_FR, [...tap(scancodes.Equal), ...tap(scancodes.KeyE)]],
      [CH_DE, [...tap(scancodes.Equal), ...tap(scancodes.KeyE)]],
      [ES, [...tap(scancodes.BracketLeft, [SC_SHIFT]), ...tap(scancodes.KeyE)]],
      [US, [typed('ê')]],
      [UK, [typed('ê')]],
      [IT, [typed('ê')]],
    ];
    for (const [id, expected] of cases) {
      const { kb, take } = setup(id);
      expect(kb.handle(AZ.circumflexDead(), true, 'unicode')).toBe(true);
      expect(kb.handle(AZ.circumflexDead(), false, 'unicode')).toBe(true);
      expect(take()).toEqual([]);
      press(kb, AZ.eCirc());
      expect(take(), `layout ${id.toString(16)}`).toEqual(expected);
    }
  });

  it('composes upper-case and diaeresis letters with Shift where needed', () => {
    const fr = setup(FR);
    fr.kb.handle(ev('ShiftLeft', 'Shift'), true, 'unicode');
    fr.kb.handle(AZ.circumflexDead(), true, 'unicode');
    fr.kb.handle(AZ.circumflexDead(), false, 'unicode');
    fr.kb.handle(AZ.ECirc(), true, 'unicode');
    fr.kb.handle(AZ.ECirc(), false, 'unicode');
    fr.kb.handle(ev('ShiftLeft', 'Shift'), false, 'unicode');
    expect(fr.take()).toEqual([...tap(scancodes.BracketLeft), ...tap(scancodes.KeyE, [SC_SHIFT])]);

    press(fr.kb, AZ.eDiaer()); // ¨ = Shift+dead key right of P on AZERTY
    expect(fr.take()).toEqual([...tap(scancodes.BracketLeft, [SC_SHIFT]), ...tap(scancodes.KeyE)]);

    const de = setup(DE);
    press(de.kb, ev('KeyE', 'ë'));
    // DE has no diaeresis dead key: Unicode fallback.
    expect(de.take()).toEqual([typed('ë')]);
    press(de.kb, ev('Quote', 'ä'));
    expect(de.take()).toEqual(tap(scancodes.Quote));
  });

  it('falls back to Unicode events for characters no key produces', () => {
    for (const id of [US, UK, FR, BE, CH_FR, CH_DE, DE, ES, IT]) {
      const { kb, take } = setup(id);
      press(kb, ev('KeyX', 'Ω'));
      press(kb, ev('KeyX', '日'));
      expect(take()).toEqual([typed('Ω'), typed('日')]);
    }
  });

  it('sends Unicode events for every character when the server layout is unknown', () => {
    for (const id of [0, 0x411 /* no table */]) {
      const { kb, take } = setup(id);
      press(kb, AZ.a());
      press(kb, AZ.one(), ['ShiftLeft']);
      expect(take()).toEqual([typed('a'), typed('1')]);
    }
  });

  it('types the space bar as a space on every layout', () => {
    const { kb, take } = setup(DE);
    press(kb, ev('Space', ' '));
    expect(take()).toEqual(tap(SC_SPACE));
  });

  it('sends nothing on keyup of a typed character, even after the layout changes', () => {
    const { kb, take } = setup(US);
    kb.handle(AZ.a(), true, 'unicode');
    take();
    kb.setLayout(FR);
    kb.handle(AZ.a(), false, 'unicode');
    expect(take()).toEqual([]);
  });

  it('retypes a character on auto-repeat', () => {
    const { kb, take } = setup(US);
    kb.handle(AZ.a(), true, 'unicode');
    kb.handle(ev('KeyQ', 'a', { repeat: true }), true, 'unicode');
    kb.handle(AZ.a(), false, 'unicode');
    expect(take()).toEqual([...tap(scancodes.KeyA), ...tap(scancodes.KeyA)]);
  });

  it('does not forward lock keys', () => {
    const { kb, take } = setup(US);
    expect(kb.handle(ev('CapsLock', 'CapsLock'), true, 'unicode')).toBe(true);
    expect(kb.handle(ev('CapsLock', 'CapsLock'), false, 'unicode')).toBe(true);
    expect(kb.handle(ev('NumLock', 'NumLock'), true, 'unicode')).toBe(true);
    expect(take()).toEqual([]);
  });
});

describe('KeyboardSender — characters mode, shortcuts and special keys', () => {
  it('forwards Ctrl+C as physical keys with Ctrl', () => {
    const { kb, take } = setup(FR);
    kb.handle(ev('ControlLeft', 'Control'), true, 'unicode');
    expect(take()).toEqual([]); // modifiers wait for the next key
    kb.handle(ev('KeyC', 'c', { ctrl: true }), true, 'unicode');
    kb.handle(ev('KeyC', 'c', { ctrl: true }), false, 'unicode');
    kb.handle(ev('ControlLeft', 'Control'), false, 'unicode');
    expect(take()).toEqual(tap(scancodes.KeyC, [SC_CTRL]));
  });

  it('forwards Alt+Tab, Tab repeated while Alt is held', () => {
    const { kb, take } = setup(US);
    kb.handle(ev('AltLeft', 'Alt'), true, 'unicode');
    kb.handle(ev('Tab', 'Tab', { alt: true }), true, 'unicode');
    kb.handle(ev('Tab', 'Tab', { alt: true }), false, 'unicode');
    kb.handle(ev('Tab', 'Tab', { alt: true }), true, 'unicode');
    kb.handle(ev('Tab', 'Tab', { alt: true }), false, 'unicode');
    kb.handle(ev('AltLeft', 'Alt'), false, 'unicode');
    expect(take()).toEqual([k(SC_ALT, true), ...tap(SC_TAB), ...tap(SC_TAB), k(SC_ALT, false)]);
  });

  it('treats Alt+letter as a shortcut outside macOS', () => {
    const { kb, take } = setup(US);
    kb.handle(ev('AltLeft', 'Alt'), true, 'unicode');
    kb.handle(ev('KeyF', 'f', { alt: true }), true, 'unicode');
    kb.handle(ev('KeyF', 'f', { alt: true }), false, 'unicode');
    kb.handle(ev('AltLeft', 'Alt'), false, 'unicode');
    expect(take()).toEqual(tap(scancodes.KeyF, [SC_ALT]));
  });

  it('forwards Meta+E and taps the Windows key alone on release', () => {
    const { kb, take } = setup(US);
    kb.handle(ev('MetaLeft', 'Meta'), true, 'unicode');
    kb.handle(ev('KeyE', 'e', { meta: true }), true, 'unicode');
    kb.handle(ev('KeyE', 'e', { meta: true }), false, 'unicode');
    kb.handle(ev('MetaLeft', 'Meta'), false, 'unicode');
    expect(take()).toEqual(tap(scancodes.KeyE, [SC_META]));

    kb.handle(ev('MetaLeft', 'Meta'), true, 'unicode');
    expect(take()).toEqual([]);
    kb.handle(ev('MetaLeft', 'Meta'), false, 'unicode');
    expect(take()).toEqual(tap(SC_META));
  });

  it('does not tap a modifier alone when it was used to type a character', () => {
    const { kb, take } = setup(US);
    kb.handle(ev('ShiftLeft', 'Shift'), true, 'unicode');
    kb.handle(ev('ShiftLeft', 'Shift', { repeat: true }), true, 'unicode'); // auto-repeat of the modifier
    kb.handle(AZ.one(), true, 'unicode');
    kb.handle(AZ.one(), false, 'unicode');
    kb.handle(ev('ShiftLeft', 'Shift'), false, 'unicode');
    expect(take()).toEqual(tap(scancodes.Digit1));
  });

  it('forwards Shift+arrows, then releases Shift on the server before typing a character', () => {
    const { kb, take } = setup(US);
    kb.handle(ev('ShiftLeft', 'Shift'), true, 'unicode');
    kb.handle(ev('ArrowRight', 'ArrowRight', { shift: true }), true, 'unicode');
    kb.handle(ev('ArrowRight', 'ArrowRight', { shift: true }), false, 'unicode');
    expect(take()).toEqual([k(SC_SHIFT, true), ...tap(scancodes.ArrowRight)]);

    // Shift still held locally: "A" is typed with the server's own Shift.
    kb.handle(ev('KeyQ', 'A', { shift: true }), true, 'unicode');
    kb.handle(ev('KeyQ', 'A', { shift: true }), false, 'unicode');
    expect(take()).toEqual([k(SC_SHIFT, false), ...tap(scancodes.KeyA, [SC_SHIFT])]);

    // Next shortcut: Shift goes down again on the server.
    kb.handle(ev('ArrowRight', 'ArrowRight', { shift: true }), true, 'unicode');
    kb.handle(ev('ArrowRight', 'ArrowRight', { shift: true }), false, 'unicode');
    kb.handle(ev('ShiftLeft', 'Shift'), false, 'unicode');
    expect(take()).toEqual([k(SC_SHIFT, true), ...tap(scancodes.ArrowRight), k(SC_SHIFT, false)]);
  });

  it('releases server modifiers no longer held locally before a shortcut', () => {
    const { kb, take } = setup(US);
    kb.handle(ev('ControlLeft', 'Control'), true, 'unicode');
    kb.handle(ev('ShiftLeft', 'Shift'), true, 'unicode');
    kb.handle(ev('KeyT', 'T', { ctrl: true, shift: true }), true, 'unicode');
    kb.handle(ev('KeyT', 'T', { ctrl: true, shift: true }), false, 'unicode');
    kb.handle(ev('ShiftLeft', 'Shift'), false, 'unicode');
    kb.handle(ev('KeyT', 't', { ctrl: true }), true, 'unicode');
    kb.handle(ev('KeyT', 't', { ctrl: true }), false, 'unicode');
    kb.handle(ev('ControlLeft', 'Control'), false, 'unicode');
    expect(take()).toEqual([
      k(SC_CTRL, true),
      k(SC_SHIFT, true),
      ...tap(scancodes.KeyT),
      k(SC_SHIFT, false),
      ...tap(scancodes.KeyT),
      k(SC_CTRL, false),
    ]);
  });

  it('forwards non-character keys with their repeat flag', () => {
    const { kb, take } = setup(US);
    kb.handle(ev('Enter', 'Enter'), true, 'unicode');
    kb.handle(ev('Enter', 'Enter'), false, 'unicode');
    kb.handle(ev('Backspace', 'Backspace'), true, 'unicode');
    kb.handle(ev('Backspace', 'Backspace', { repeat: true }), true, 'unicode');
    kb.handle(ev('Backspace', 'Backspace'), false, 'unicode');
    kb.handle(ev('F5', 'F5'), true, 'unicode');
    kb.handle(ev('F5', 'F5'), false, 'unicode');
    const bs = scancodes.Backspace;
    expect(take()).toEqual([
      ...tap(SC_ENTER),
      k(bs, true),
      k(bs, true, true),
      k(bs, false),
      ...tap(scancodes.F5),
    ]);
  });

  it('does not handle non-character keys without a scancode', () => {
    const { kb, take } = setup(US);
    expect(kb.handle(ev('Fn', 'Fn'), true, 'unicode')).toBe(false);
    expect(kb.handle(ev('', 'Unidentified'), true, 'unicode')).toBe(false);
    expect(take()).toEqual([]);
  });

  it('ignores a keyup of a key the server never saw', () => {
    const { kb, take } = setup(US);
    expect(kb.handle(ev('ArrowUp', 'ArrowUp'), false, 'unicode')).toBe(true);
    expect(take()).toEqual([]);
  });

  it('releaseAll releases the keys and modifiers down on the server and forgets local state', () => {
    const { kb, take } = setup(US);
    kb.handle(ev('ControlLeft', 'Control'), true, 'unicode');
    kb.handle(ev('KeyC', 'c', { ctrl: true }), true, 'unicode');
    take();
    kb.releaseAll();
    expect(take()).toEqual([k(SC_CTRL, false), k(scancodes.KeyC, false)]);
    // The keyups that follow (focus back) send nothing more.
    kb.handle(ev('KeyC', 'c', { ctrl: true }), false, 'unicode');
    kb.handle(ev('ControlLeft', 'Control'), false, 'unicode');
    expect(take()).toEqual([]);
  });

  it('releaseAll forgets a modifier held alone: no Start menu on its keyup', () => {
    const { kb, take } = setup(US);
    kb.handle(ev('MetaLeft', 'Meta'), true, 'unicode');
    kb.releaseAll();
    kb.handle(ev('MetaLeft', 'Meta'), false, 'unicode');
    expect(take()).toEqual([]);
  });
});

describe('KeyboardSender — macOS Option key', () => {
  // The platform comes from the backend (AppState.os), not from navigator.platform.
  afterEach(() => setPlatform('linux'));
  async function macSender(layout: number) {
    vi.spyOn(navigator, 'platform', 'get').mockReturnValue('Win32');
    setPlatform('darwin');
    const sent: Msg[] = [];
    const kb = new KeyboardSender((m) => sent.push(m as Msg));
    kb.setLayout(layout);
    return { kb, sent };
  }

  it('composes characters with Option (Option+Shift+L = |) instead of sending Alt', async () => {
    const { kb, sent } = await macSender(FR);
    kb.handle(ev('AltLeft', 'Alt'), true, 'unicode');
    kb.handle(ev('ShiftLeft', 'Shift'), true, 'unicode');
    kb.handle(ev('KeyL', '|', { alt: true, shift: true }), true, 'unicode');
    kb.handle(ev('KeyL', '|', { alt: true, shift: true }), false, 'unicode');
    kb.handle(ev('ShiftLeft', 'Shift'), false, 'unicode');
    kb.handle(ev('AltLeft', 'Alt'), false, 'unicode');
    expect(sent).toEqual(tap(scancodes.Digit6, [SC_ALTGR])); // | = AltGr+- on AZERTY
  });

  it('still sends Cmd shortcuts as physical keys', async () => {
    const { kb, sent } = await macSender(US);
    kb.handle(ev('MetaLeft', 'Meta'), true, 'unicode');
    kb.handle(ev('KeyC', 'c', { meta: true }), true, 'unicode');
    kb.handle(ev('KeyC', 'c', { meta: true }), false, 'unicode');
    kb.handle(ev('MetaLeft', 'Meta'), false, 'unicode');
    expect(sent).toEqual(tap(scancodes.KeyC, [SC_META]));
  });
});

describe('KeyboardSender — typeText (clipboard)', () => {
  let ctx: ReturnType<typeof setup>;
  beforeEach(() => {
    ctx = setup(US);
  });

  it('types text with Enter for line breaks and Tab for tabs, ignoring CR', () => {
    ctx.kb.typeText('a\r\nB\tc');
    expect(ctx.take()).toEqual([
      ...tap(scancodes.KeyA),
      ...tap(SC_ENTER),
      ...tap(scancodes.KeyB, [SC_SHIFT]),
      ...tap(SC_TAB),
      ...tap(scancodes.KeyC),
    ]);
  });

  it('releases modifiers held on the server first (paste shortcut)', () => {
    ctx.kb.handle(ev('ControlLeft', 'Control'), true, 'unicode');
    ctx.kb.handle(ev('KeyV', 'v', { ctrl: true }), true, 'unicode');
    ctx.take();
    ctx.kb.typeText('x');
    expect(ctx.take()).toEqual([k(SC_CTRL, false), ...tap(scancodes.KeyX)]);
  });

  it('types accents with dead keys and spaces after lone dead keys', () => {
    const { kb, take } = setup(FR);
    kb.typeText('^~ê ');
    expect(take()).toEqual([
      ...tap(scancodes.Digit9, [SC_ALTGR]), // ^ typed directly with AltGr+9, not the dead key
      ...tap(scancodes.Digit2, [SC_ALTGR]), // ~ = AltGr+é is a dead key: followed by a space
      ...tap(SC_SPACE),
      ...tap(scancodes.BracketLeft), // ê = dead ^ then e
      ...tap(scancodes.KeyE),
      ...tap(SC_SPACE),
    ]);
  });

  it('mixes Unicode events and keys when the server cannot type everything', () => {
    ctx.kb.typeText('é1\n');
    expect(ctx.take()).toEqual([typed('é'), ...tap(scancodes.Digit1), ...tap(SC_ENTER)]);
  });

  it('types code points outside the BMP as one Unicode event', () => {
    ctx.kb.typeText('😀');
    expect(ctx.take()).toEqual([typed('😀')]);
  });

  it('still uses Enter and Tab keys when the layout is unknown', () => {
    const { kb, take } = setup(0);
    kb.typeText('a\tb\n');
    expect(take()).toEqual([typed('a'), ...tap(SC_TAB), typed('b'), ...tap(SC_ENTER)]);
  });
});
