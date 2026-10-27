import { scancodes } from './keymap';
import { Layout, layoutFor } from './layouts';

/**
 * Keyboard modes of an RDP session:
 *  - "scancode": physical keys are sent, the layout of the remote session
 *    decides the characters (needs the same layout on both sides);
 *  - "unicode" ("characters" in the UI): characters are sent as typed with the
 *    local layout, whatever the remote layout: each one is converted into the
 *    keys producing it on the server layout (layouts.ts), Unicode keyboard
 *    events being the fallback for characters the layout cannot type (the PAM
 *    gateway drops them). Shortcuts and non-character keys (Ctrl+C, Alt+Tab,
 *    arrows, F1…) are still sent as physical keys.
 */
export type KeyboardMode = 'scancode' | 'unicode';

type Send = (msg: object) => void;

const SHIFT = [scancodes.ShiftLeft, scancodes.ShiftRight];
const CTRL = [scancodes.ControlLeft, scancodes.ControlRight];
const ALT = [scancodes.AltLeft, scancodes.AltRight];
const META = [scancodes.MetaLeft, scancodes.MetaRight];
const MODIFIERS = new Set([...SHIFT, ...CTRL, ...ALT, ...META]);
const isMac = navigator.platform.toUpperCase().startsWith('MAC');

/** Translates DOM keyboard events into RDP input messages. */
export class KeyboardSender {
  private pressed = new Set<number>(); // keys down on the server
  private local = new Set<number>(); // modifiers held locally (unicode mode)
  private alone = new Set<number>(); // modifiers pressed without another key
  private chars = new Set<string>(); // keys sent as characters (keyup ignored)
  private layout: Layout | null = null; // layout of the remote session

  constructor(private send: Send) {}

  /** Layout of the remote session (Windows KLID, 0 = unknown). */
  setLayout(id: number) {
    this.layout = id ? layoutFor(id) : null;
  }

  /** Types one character with the server layout (Unicode event if it has no key for it). */
  private typeChar(ch: string) {
    const strokes = this.layout?.strokes(ch);
    if (!strokes) {
      this.send({ t: 'type', s: ch });
      return;
    }
    for (const { sc, mods } of strokes) {
      for (const m of mods) this.key(m, true);
      this.key(sc, true);
      this.key(sc, false);
      for (const m of [...mods].reverse()) this.key(m, false);
    }
  }

  /** Types a text (clipboard), Enter for line breaks. */
  typeText(text: string) {
    for (const m of [...this.pressed]) if (MODIFIERS.has(m)) this.key(m, false);
    for (const ch of text) {
      if (ch === '\r') continue;
      if (ch === '\n' || ch === '\t') {
        const sc = ch === '\n' ? scancodes.Enter : scancodes.Tab;
        this.key(sc, true);
        this.key(sc, false);
      } else this.typeChar(ch);
    }
  }

  private key(sc: number, down: boolean, repeat = false) {
    if (down) this.pressed.add(sc);
    else this.pressed.delete(sc);
    this.send({ t: 'k', c: sc, d: down, r: repeat });
  }

  /** Handles a keydown / keyup; returns false when the key is not handled. */
  handle(e: KeyboardEvent, down: boolean, mode: KeyboardMode): boolean {
    const sc = scancodes[e.code];
    if (mode === 'scancode') {
      if (sc === undefined) return false;
      this.key(sc, down, down && e.repeat);
      return true;
    }
    return this.unicode(e, sc, down);
  }

  private unicode(e: KeyboardEvent, sc: number | undefined, down: boolean): boolean {
    // Modifiers are only sent with a shortcut (or alone, e.g. the Windows
    // key): held while typing a character, they would alter it on the server.
    if (sc !== undefined && MODIFIERS.has(sc)) {
      if (down) {
        if (!this.local.has(sc)) this.alone.add(sc);
        this.local.add(sc);
      } else {
        this.local.delete(sc);
        if (this.pressed.has(sc)) this.key(sc, false);
        else if (this.alone.has(sc)) {
          this.key(sc, true); // tapped alone: Start menu, Alt menu…
          this.key(sc, false);
        }
        this.alone.delete(sc);
      }
      return true;
    }
    this.alone.clear();
    // Lock keys only change local characters: not forwarded.
    if (e.code === 'CapsLock' || e.code === 'NumLock') return true;
    // Dead key (^, ¨ on AZERTY): the composed character comes with the next key.
    if (e.key === 'Dead') return true;

    if (!down) {
      if (this.chars.delete(e.code)) return true;
      if (sc !== undefined && this.pressed.has(sc)) this.key(sc, false);
      return true;
    }

    if (this.isCharacter(e)) {
      // Release the modifiers the server may still see (Shift, Alt…).
      for (const m of [...this.pressed]) if (MODIFIERS.has(m)) this.key(m, false);
      this.chars.add(e.code);
      this.typeChar(e.key);
      return true;
    }
    if (sc === undefined) return false;
    // Shortcut or non-character key: the server gets the same modifiers.
    for (const m of this.local) if (!this.pressed.has(m)) this.key(m, true);
    for (const m of [...this.pressed]) if (MODIFIERS.has(m) && !this.local.has(m)) this.key(m, false);
    this.key(sc, true, e.repeat);
    return true;
  }

  /** A printable character typed with the local layout (not a shortcut). */
  private isCharacter(e: KeyboardEvent): boolean {
    if ([...e.key].length !== 1 || e.key < ' ') return false;
    if (e.getModifierState('AltGraph')) return true; // AltGr on Windows / Linux: Ctrl+Alt
    if (e.ctrlKey || e.metaKey) return false;
    // macOS: Option composes characters (Option+Shift+L = |); elsewhere Alt is a shortcut.
    return !e.altKey || isMac;
  }

  /** Releases everything (focus lost, mode change): no key stays stuck on the server. */
  releaseAll() {
    for (const sc of [...this.pressed]) this.key(sc, false);
    this.local.clear();
    this.alone.clear();
    this.chars.clear();
  }
}
