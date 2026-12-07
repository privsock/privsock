// Shortcut labels as each platform writes them: "⌘↵" on macOS, "Ctrl+Enter"
// elsewhere. The key handlers accept both modifiers (e.metaKey || e.ctrlKey).

let mac = typeof navigator !== 'undefined' && /^(Mac|iPhone|iPad)/.test(navigator.platform);

/** Sets the platform from the backend's OS ("darwin", "windows", "linux"). */
export function setPlatform(os: string) {
  if (os) mac = os === 'darwin';
}

export const isMacPlatform = () => mac;

const MAC: Record<string, string> = { Mod: '⌘', Shift: '⇧', Alt: '⌥', Ctrl: '⌃', Enter: '↵', Backspace: '⌫', Delete: '⌦', Escape: 'Esc' };
const OTHER: Record<string, string> = { Mod: 'Ctrl', Delete: 'Del', Escape: 'Esc' };

/**
 * Label of a shortcut written with "+" between the keys and "Mod" for the
 * platform's command modifier: "Mod+Enter" → "⌘↵" (macOS), "Ctrl+Enter".
 */
export function shortcutLabel(keys: string): string {
  const parts = keys.split('+').map((k) => (mac ? MAC[k] : OTHER[k]) ?? k);
  return mac ? parts.join('') : parts.join('+');
}

/** Modifier prefix in texts ("⌘" or "Ctrl+"), followed by a key. */
export const modPrefix = () => (mac ? '⌘' : 'Ctrl+');

/**
 * Label of the "delete" shortcut of lists and trees: macOS laptops have no
 * forward delete key, the handlers take ⌘⌫ there; "Del" elsewhere.
 */
export const deleteShortcut = () => (mac ? '⌘⌫' : 'Del');
