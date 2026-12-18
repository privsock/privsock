// KeyboardEvent.code → RDP scancode (FreeRDP RDP_SCANCODE: low byte = PC/AT
// set 1 code, 0x100 = extended key). Physical keys are sent, so the layout
// configured on the remote Windows session applies (AZERTY works as is).
const EXT = 0x100;

export const scancodes: Record<string, number> = {
  Escape: 0x01,
  Digit1: 0x02, Digit2: 0x03, Digit3: 0x04, Digit4: 0x05, Digit5: 0x06,
  Digit6: 0x07, Digit7: 0x08, Digit8: 0x09, Digit9: 0x0a, Digit0: 0x0b,
  Minus: 0x0c, Equal: 0x0d, Backspace: 0x0e, Tab: 0x0f,
  KeyQ: 0x10, KeyW: 0x11, KeyE: 0x12, KeyR: 0x13, KeyT: 0x14, KeyY: 0x15,
  KeyU: 0x16, KeyI: 0x17, KeyO: 0x18, KeyP: 0x19, BracketLeft: 0x1a, BracketRight: 0x1b,
  Enter: 0x1c, ControlLeft: 0x1d,
  KeyA: 0x1e, KeyS: 0x1f, KeyD: 0x20, KeyF: 0x21, KeyG: 0x22, KeyH: 0x23,
  KeyJ: 0x24, KeyK: 0x25, KeyL: 0x26, Semicolon: 0x27, Quote: 0x28, Backquote: 0x29,
  ShiftLeft: 0x2a, Backslash: 0x2b,
  KeyZ: 0x2c, KeyX: 0x2d, KeyC: 0x2e, KeyV: 0x2f, KeyB: 0x30, KeyN: 0x31, KeyM: 0x32,
  Comma: 0x33, Period: 0x34, Slash: 0x35, ShiftRight: 0x36,
  NumpadMultiply: 0x37, AltLeft: 0x38, Space: 0x39, CapsLock: 0x3a,
  F1: 0x3b, F2: 0x3c, F3: 0x3d, F4: 0x3e, F5: 0x3f, F6: 0x40,
  F7: 0x41, F8: 0x42, F9: 0x43, F10: 0x44, F11: 0x57, F12: 0x58,
  NumLock: 0x45, ScrollLock: 0x46,
  Numpad7: 0x47, Numpad8: 0x48, Numpad9: 0x49, NumpadSubtract: 0x4a,
  Numpad4: 0x4b, Numpad5: 0x4c, Numpad6: 0x4d, NumpadAdd: 0x4e,
  Numpad1: 0x4f, Numpad2: 0x50, Numpad3: 0x51, Numpad0: 0x52, NumpadDecimal: 0x53,
  IntlBackslash: 0x56, // '<' key of ISO keyboards (AZERTY)
  IntlRo: 0x73, IntlYen: 0x7d,
  NumpadEnter: EXT | 0x1c, ControlRight: EXT | 0x1d, NumpadDivide: EXT | 0x35,
  PrintScreen: EXT | 0x37, AltRight: EXT | 0x38, Pause: EXT | 0x46,
  Home: EXT | 0x47, ArrowUp: EXT | 0x48, PageUp: EXT | 0x49,
  ArrowLeft: EXT | 0x4b, ArrowRight: EXT | 0x4d,
  End: EXT | 0x4f, ArrowDown: EXT | 0x50, PageDown: EXT | 0x51,
  Insert: EXT | 0x52, Delete: EXT | 0x53,
  MetaLeft: EXT | 0x5b, MetaRight: EXT | 0x5c, ContextMenu: EXT | 0x5d,
  AudioVolumeMute: EXT | 0x20, AudioVolumeDown: EXT | 0x2e, AudioVolumeUp: EXT | 0x30,
};

// Mouse flags (MS-RDPBCGR TS_POINTER_EVENT).
export const PTR_FLAGS_HWHEEL = 0x0400;
export const PTR_FLAGS_WHEEL = 0x0200;
export const PTR_FLAGS_MOVE = 0x0800;
export const PTR_FLAGS_DOWN = 0x8000;
export const PTR_FLAGS_BUTTON1 = 0x1000; // left
export const PTR_FLAGS_BUTTON2 = 0x2000; // right
export const PTR_FLAGS_BUTTON3 = 0x4000; // middle

// DOM MouseEvent.button → RDP button flag.
export const buttonFlags: Record<number, number> = {
  0: PTR_FLAGS_BUTTON1,
  1: PTR_FLAGS_BUTTON3,
  2: PTR_FLAGS_BUTTON2,
};

/** Wheel flags of a rotation: 9-bit two's complement, 120 per notch (at most 2 notches: 255). */
export function rotationFlags(notches: number, horizontal: boolean): number {
  const rotation = Math.max(-2, Math.min(2, notches)) * 120;
  return (horizontal ? PTR_FLAGS_HWHEEL : PTR_FLAGS_WHEEL) | (rotation & 0x1ff);
}

/** Scrolled pixels per notch sent (a mouse wheel notch of 100 px is two notches). */
export const WHEEL_STEP_PX = 50;
/** WheelEvent.deltaMode lines and pages, in pixels (3 lines = one 100 px wheel notch). */
export const WHEEL_LINE_PX = 100 / 3;
export const WHEEL_PAGE_PX = 800;
/** Pause after which a wheel event starts a new gesture. */
export const WHEEL_IDLE_MS = 200;
/** Most notches sent for one event (a page or a huge delta). */
const MAX_NOTCHES = 10;

/**
 * Turns wheel events into notches. A trackpad sends many events of a few
 * pixels: the deltas are added up and a notch goes out each time the sum
 * crosses WHEEL_STEP_PX. The first event of a gesture always moves at least
 * one notch (a slow mouse wheel gives small deltas too), taken in advance
 * from the sum. Vertical and horizontal wheels are counted apart; a change
 * of direction starts over.
 */
export class WheelAccumulator {
  private axes = {
    v: { sum: 0, dir: 0, last: -Infinity },
    h: { sum: 0, dir: 0, last: -Infinity },
  };

  /**
   * Flags to send for one event (none, or one per 2 notches). delta: the
   * scroll amount (positive = down / right), mode: WheelEvent.deltaMode.
   */
  push(delta: number, mode: number, horizontal: boolean, now: number): number[] {
    const px = delta * (mode === 1 ? WHEEL_LINE_PX : mode === 2 ? WHEEL_PAGE_PX : 1);
    if (!px) return [];
    const a = horizontal ? this.axes.h : this.axes.v;
    const dir = Math.sign(px);
    const fresh = now - a.last > WHEEL_IDLE_MS || dir !== a.dir;
    if (fresh) a.sum = 0;
    a.last = now;
    a.dir = dir;
    a.sum += px;
    let steps = Math.trunc(a.sum / WHEEL_STEP_PX);
    if (!steps && fresh) steps = dir;
    a.sum -= steps * WHEEL_STEP_PX;
    // Scrolling down / right is a negative rotation.
    let notches = -Math.max(-MAX_NOTCHES, Math.min(MAX_NOTCHES, steps));
    const out: number[] = [];
    while (notches) {
      const n = Math.max(-2, Math.min(2, notches));
      out.push(rotationFlags(n, horizontal));
      notches -= n;
    }
    return out;
  }
}
