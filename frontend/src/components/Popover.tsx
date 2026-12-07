import { ReactNode, useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { focusables, useLayer } from './layers';

/**
 * Small panel anchored under a button (information, a few fields): rendered
 * in the body, closed by Escape (top overlay only), a click outside or the
 * button again; the focus goes into it and back to the button.
 */
export function PopoverButton({
  label,
  className = 'icon-btn',
  children,
  content,
  align = 'start',
  disabled,
  title,
}: {
  /** Accessible name of the button and of the panel. */
  label: string;
  className?: string;
  /** Visible content of the button. */
  children: ReactNode;
  content: () => ReactNode;
  align?: 'start' | 'end';
  disabled?: boolean;
  /** Tooltip (default: the label). */
  title?: string;
}) {
  const button = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const close = useCallback(() => setOpen(false), []);
  return (
    <>
      <button
        ref={button}
        type="button"
        className={`${className} ${open ? 'on' : ''}`}
        title={title ?? label}
        aria-label={label}
        aria-haspopup="dialog"
        aria-expanded={open}
        disabled={disabled}
        onClick={() => setOpen((o) => !o)}
      >
        {children}
      </button>
      {open && (
        <PopoverPanel anchor={button} onClose={close} label={label} align={align}>
          {content()}
        </PopoverPanel>
      )}
    </>
  );
}

function PopoverPanel({ anchor, onClose, label, align, children }: { anchor: React.RefObject<HTMLElement | null>; onClose: () => void; label: string; align: 'start' | 'end'; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ x: number; y: number } | null>(null);
  useLayer(onClose);

  useLayoutEffect(() => {
    const a = anchor.current?.getBoundingClientRect();
    const el = ref.current;
    if (!a || !el) return;
    const r = el.getBoundingClientRect();
    const x = align === 'end' ? a.right - r.width : a.left;
    setPos({ x: Math.max(4, Math.min(x, window.innerWidth - r.width - 8)), y: Math.min(a.bottom + 4, window.innerHeight - r.height - 8) });
  }, []);

  useEffect(() => {
    const el = ref.current;
    if (el) (focusables(el)[0] || el).focus();
    const down = (e: MouseEvent) => {
      const target = e.target as Node;
      if (ref.current?.contains(target) || anchor.current?.contains(target)) return;
      onClose();
    };
    window.addEventListener('mousedown', down);
    return () => {
      window.removeEventListener('mousedown', down);
      const lost = !document.activeElement || document.activeElement === document.body || ref.current?.contains(document.activeElement);
      if (lost) anchor.current?.focus();
    };
  }, [onClose]);

  return createPortal(
    <div className="popover" ref={ref} role="dialog" aria-label={label} tabIndex={-1} style={pos ? { left: pos.x, top: pos.y } : { visibility: 'hidden' }}>
      {children}
    </div>,
    document.body,
  );
}
