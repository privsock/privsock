// Stack of the overlays (dialogs, menus) shown over the application. Only the
// top one handles Escape, so that one key press closes one overlay: a
// confirmation over the settings, a menu over a dialog…
import { useEffect, useRef } from 'react';

interface Layer {
  /** Render order: a layer rendered inside or after another one is above it. */
  order: number;
  escape: () => void;
}

const stack: Layer[] = [];
let order = 0;
let listening = false;

function onKeyDown(e: KeyboardEvent) {
  if (e.key !== 'Escape' || e.defaultPrevented || !stack.length) return;
  e.preventDefault();
  stack[stack.length - 1].escape();
}

/** True when a dialog or a menu is open (global shortcuts stay quiet then). */
export const hasOpenLayer = () => stack.length > 0;

/** True when the layer is the top one. */
export const isTopLayer = (layer: object) => stack[stack.length - 1] === layer;

/**
 * Registers an overlay for as long as the component is mounted; onEscape is
 * called when Escape is pressed while it is the top one. Returns the layer
 * (for isTopLayer).
 */
export function useLayer(onEscape: () => void): object {
  const escape = useRef(onEscape);
  escape.current = onEscape;
  const layer = useRef<Layer | null>(null);
  // Ordered at the first render, not at mount: effects run children first,
  // which would put a dialog above the menu it contains.
  if (!layer.current) layer.current = { order: ++order, escape: () => escape.current() };
  useEffect(() => {
    const l = layer.current!;
    if (!listening) {
      // Bubbling phase: a field handling Escape itself (and stopping it) wins.
      window.addEventListener('keydown', onKeyDown);
      listening = true;
    }
    stack.push(l);
    stack.sort((a, b) => a.order - b.order);
    return () => {
      const i = stack.lastIndexOf(l);
      if (i >= 0) stack.splice(i, 1);
    };
  }, []);
  return layer.current;
}

const FOCUSABLE = 'button:not([disabled]), [href], input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

/** Focusable elements of a container, in tab order (visible ones only). */
export function focusables(root: HTMLElement): HTMLElement[] {
  return Array.from(root.querySelectorAll<HTMLElement>(FOCUSABLE)).filter((el) => !el.closest('[inert]') && el.getAttribute('aria-hidden') !== 'true');
}

/**
 * Keeps the keyboard focus inside a dialog: initial focus (an autoFocus
 * element, else the first field, else the dialog), Tab cycling, focus given
 * back to the previous element when the dialog closes.
 */
export function useFocusTrap(ref: React.RefObject<HTMLElement | null>, layer: object) {
  // The element focused before the dialog, read at its first render: an
  // autoFocus button of the dialog already has the focus when effects run.
  const before = useRef<HTMLElement | null | undefined>(undefined);
  if (before.current === undefined) before.current = document.activeElement as HTMLElement | null;
  useEffect(() => {
    const root = ref.current;
    if (!root) return;
    const previous = before.current;
    if (!root.contains(document.activeElement)) {
      // The content first: the header only holds the close button.
      const body = root.querySelector<HTMLElement>('.modal-body');
      (focusables(body || root)[0] || focusables(root)[0] || root).focus();
    }
    const key = (e: KeyboardEvent) => {
      if (e.key !== 'Tab' || !isTopLayer(layer)) return;
      const list = focusables(root);
      if (!list.length) {
        e.preventDefault();
        root.focus();
        return;
      }
      const first = list[0];
      const last = list[list.length - 1];
      const inside = root.contains(document.activeElement);
      if (e.shiftKey && (document.activeElement === first || !inside)) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && (document.activeElement === last || !inside)) {
        e.preventDefault();
        first.focus();
      }
    };
    document.addEventListener('keydown', key);
    return () => {
      document.removeEventListener('keydown', key);
      const lost = !document.activeElement || document.activeElement === document.body || root.contains(document.activeElement);
      if (lost && previous?.isConnected) previous.focus();
    };
  }, []);
}
