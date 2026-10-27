// Keyboard layouts of the remote Windows session: which physical key (and
// modifiers) produces each character. In "characters" mode a character typed
// with the local layout is sent as the keys that produce it on the server,
// whatever both layouts are (as Apache Guacamole does). Unicode keyboard
// events would be simpler, but the PAM gateway does not forward them.

const EXT = 0x100;
export const SC_SHIFT = 0x2a;
export const SC_ALTGR = EXT | 0x38; // right Alt: AltGr on layouts that have one
export const SC_SPACE = 0x39;

/** Printable keys, in the order of the layout strings below. */
const KEYS = [
  0x29, // ` (left of 1)
  0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, // 1 … =
  0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, // Q … ]
  0x1e, 0x1f, 0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, // A … '
  0x2b, // \ (ANSI) / # (ISO)
  0x56, // ISO key left of Z (< >)
  0x2c, 0x2d, 0x2e, 0x2f, 0x30, 0x31, 0x32, 0x33, 0x34, 0x35, // Z … /
];

type Level = 'n' | 's' | 'a' | 'as'; // normal, Shift, AltGr, AltGr+Shift

interface LayoutDef {
  /** Characters of each key (KEYS order), "∅" for none. */
  normal: string;
  shift: string;
  /** AltGr characters, by the normal character of the key. */
  altgr?: Record<string, string>;
  altgrShift?: Record<string, string>;
  /** Dead keys, by level: the character waits for the next one. */
  dead?: Partial<Record<Level, string>>;
}

const DEFS: Record<number, LayoutDef> = {
  // English (United States)
  0x00000409: {
    normal: "`1234567890-=" + 'qwertyuiop[]' + "asdfghjkl;'" + '\\' + '\\' + 'zxcvbnm,./',
    shift: '~!@#$%^&*()_+' + 'QWERTYUIOP{}' + 'ASDFGHJKL:"' + '|' + '|' + 'ZXCVBNM<>?',
  },
  // English (United Kingdom)
  0x00000809: {
    normal: "`1234567890-=" + 'qwertyuiop[]' + "asdfghjkl;'" + '#' + '\\' + 'zxcvbnm,./',
    shift: '¬!"£$%^&*()_+' + 'QWERTYUIOP{}' + 'ASDFGHJKL:@' + '~' + '|' + 'ZXCVBNM<>?',
    altgr: { '`': '¦', '4': '€', e: 'é', u: 'ú', i: 'í', o: 'ó', a: 'á' },
  },
  // French (France) — AZERTY
  0x0000040c: {
    normal: '²&é"\'(-è_çà)=' + 'azertyuiop^$' + 'qsdfghjklmù' + '*' + '<' + 'wxcvbn,;:!',
    shift: '∅1234567890°+' + 'AZERTYUIOP¨£' + 'QSDFGHJKLM%' + 'µ' + '>' + 'WXCVBN?./§',
    altgr: { é: '~', '"': '#', "'": '{', '(': '[', '-': '|', è: '`', _: '\\', ç: '^', à: '@', ')': ']', '=': '}', e: '€', $: '¤' },
    dead: { n: '^', s: '¨', a: '~`' },
  },
  // French (Belgium)
  0x0000080c: {
    normal: '²&é"\'(§è!çà)-' + 'azertyuiop^$' + 'qsdfghjklmù' + 'µ' + '<' + 'wxcvbn,;:=',
    shift: '³1234567890°_' + 'AZERTYUIOP¨*' + 'QSDFGHJKLM%' + '£' + '>' + 'WXCVBN?./+',
    altgr: { '&': '|', é: '@', '"': '#', ç: '{', à: '}', '^': '[', $: ']', ù: '´', µ: '`', '<': '\\', '=': '~', e: '€' },
    dead: { n: '^', s: '¨', a: '´`~' },
  },
  // French (Switzerland)
  0x0000100c: {
    normal: "§1234567890'^" + 'qwertzuiopè¨' + 'asdfghjkléà' + '$' + '<' + 'yxcvbnm,.-',
    shift: '°+"*ç%&/()=?`' + 'QWERTZUIOPü!' + 'ASDFGHJKLöä' + '£' + '>' + 'YXCVBNM;:_',
    altgr: { '1': '¦', '2': '@', '3': '#', '4': '°', '5': '§', '6': '¬', '7': '|', '8': '¢', "'": '´', '^': '~', e: '€', è: '[', '¨': ']', à: '{', $: '}', '<': '\\' },
    dead: { n: '^¨', s: '`', a: '´~' },
  },
  // German (Switzerland)
  0x00000807: {
    normal: "§1234567890'^" + 'qwertzuiopü¨' + 'asdfghjklöä' + '$' + '<' + 'yxcvbnm,.-',
    shift: '°+"*ç%&/()=?`' + 'QWERTZUIOPè!' + 'ASDFGHJKLéà' + '£' + '>' + 'YXCVBNM;:_',
    altgr: { '1': '¦', '2': '@', '3': '#', '4': '°', '5': '§', '6': '¬', '7': '|', '8': '¢', "'": '´', '^': '~', e: '€', ü: '[', '¨': ']', ä: '{', $: '}', '<': '\\' },
    dead: { n: '^¨', s: '`', a: '´~' },
  },
  // German (Germany) — QWERTZ
  0x00000407: {
    normal: '^1234567890ß´' + 'qwertzuiopü+' + 'asdfghjklöä' + '#' + '<' + 'yxcvbnm,.-',
    shift: '°!"§$%&/()=?`' + 'QWERTZUIOPÜ*' + 'ASDFGHJKLÖÄ' + "'" + '>' + 'YXCVBNM;:_',
    altgr: { '2': '²', '3': '³', '7': '{', '8': '[', '9': ']', '0': '}', ß: '\\', q: '@', e: '€', '+': '~', '<': '|', m: 'µ' },
    dead: { n: '^´', s: '`' },
  },
  // Spanish (Spain)
  0x0000040a: {
    normal: "º1234567890'¡" + 'qwertyuiop`+' + 'asdfghjklñ´' + 'ç' + '<' + 'zxcvbnm,.-',
    shift: 'ª!"·$%&/()=?¿' + 'QWERTYUIOP^*' + 'ASDFGHJKLÑ¨' + 'Ç' + '>' + 'ZXCVBNM;:_',
    altgr: { º: '\\', '1': '|', '2': '@', '3': '#', '4': '~', '5': '€', '6': '¬', e: '€', '`': '[', '+': ']', '´': '{', ç: '}' },
    dead: { n: '`´', s: '^¨', a: '~' },
  },
  // Italian
  0x00000410: {
    normal: "\\1234567890'ì" + 'qwertyuiopè+' + 'asdfghjklòà' + 'ù' + '<' + 'zxcvbnm,.-',
    shift: '|!"£$%&/()=?^' + 'QWERTYUIOPé*' + 'ASDFGHJKLç°' + '§' + '>' + 'ZXCVBNM;:_',
    altgr: { e: '€', è: '[', '+': ']', ò: '@', à: '#' },
    altgrShift: { è: '{', '+': '}' },
  },
};

/** One key press: scancode and the modifiers held around it. */
export interface Stroke {
  sc: number;
  mods: number[];
}

interface Entry {
  sc: number;
  level: Level;
  dead: boolean;
}

const MODS: Record<Level, number[]> = { n: [], s: [SC_SHIFT], a: [SC_ALTGR], as: [SC_SHIFT, SC_ALTGR] };

/** Combining accents (NFD) → dead key character. */
const ACCENTS: Record<string, string> = { '̂': '^', '̈': '¨', '̀': '`', '́': '´', '̃': '~' };

export class Layout {
  private map = new Map<string, Entry>();
  private deadKeys = new Map<string, Entry>(); // accents to compose with (^ ¨ ` ´ ~)

  constructor(def: LayoutDef) {
    const normal = [...def.normal];
    const shift = [...def.shift];
    const add = (ch: string | undefined, sc: number, level: Level) => {
      if (!ch || ch === '∅') return;
      const dead = !!def.dead?.[level]?.includes(ch);
      if (dead && !this.deadKeys.has(ch)) this.deadKeys.set(ch, { sc, level, dead });
      const cur = this.map.get(ch);
      // Prefer a key that types the character directly over a dead key.
      if (!cur || (cur.dead && !dead)) this.map.set(ch, { sc, level, dead });
    };
    KEYS.forEach((sc, i) => {
      add(normal[i], sc, 'n');
      add(shift[i], sc, 's');
      add(def.altgr?.[normal[i]], sc, 'a');
      add(def.altgrShift?.[normal[i]], sc, 'as');
    });
    this.map.set(' ', { sc: SC_SPACE, level: 'n', dead: false });
  }

  private stroke(e: Entry): Stroke {
    return { sc: e.sc, mods: MODS[e.level] };
  }

  /** Keys typing ch on this layout, or null when it cannot be typed. */
  strokes(ch: string): Stroke[] | null {
    const direct = this.map.get(ch);
    if (direct) {
      // A dead key alone: dead key then space gives the character itself.
      return direct.dead ? [this.stroke(direct), { sc: SC_SPACE, mods: [] }] : [this.stroke(direct)];
    }
    // Accented letter absent from the layout: dead accent then the letter (ê = ^ e).
    const [base, accent, ...rest] = [...ch.normalize('NFD')];
    const deadChar = accent && !rest.length ? ACCENTS[accent] : undefined;
    const dead = deadChar ? this.deadKeys.get(deadChar) : undefined;
    const letter = base ? this.map.get(base) : undefined;
    if (dead && letter && !letter.dead) return [this.stroke(dead), this.stroke(letter)];
    return null;
  }
}

const cache = new Map<number, Layout>();

/** Layout of a Windows KLID, or null when no table exists for it. */
export function layoutFor(id: number): Layout | null {
  const def = DEFS[id];
  if (!def) return null;
  if (!cache.has(id)) cache.set(id, new Layout(def));
  return cache.get(id)!;
}

/** KLIDs with a table (offered in "characters" mode). */
export const supportedLayouts = Object.keys(DEFS).map(Number);

// Sanity check of the tables (development aid, cheap).
for (const [id, def] of Object.entries(DEFS)) {
  if ([...def.normal].length !== KEYS.length || [...def.shift].length !== KEYS.length) {
    console.error(`keyboard layout ${id}: ${[...def.normal].length}/${[...def.shift].length} keys, ${KEYS.length} expected`);
  }
}
