import { forwardRef, ReactNode } from 'react';

export interface IconButtonProps {
  icon: ReactNode;
  /** Accessible name, also the tooltip. */
  label: string;
  /** Shortcut added to the tooltip, e.g. "⌘↵". */
  shortcut?: string;
  onClick?: () => void;
  disabled?: boolean;
  danger?: boolean;
  /** Toggle buttons: their state. */
  pressed?: boolean;
  small?: boolean;
  className?: string;
}

/** Icon-only button: always an accessible name and a tooltip. */
export const IconButton = forwardRef<HTMLButtonElement, IconButtonProps>(function IconButton(
  { icon, label, shortcut, onClick, disabled, danger, pressed, small, className },
  ref,
) {
  return (
    <button
      ref={ref}
      type="button"
      className={`icon-btn ${small ? 'small' : ''} ${danger ? 'danger' : ''} ${pressed ? 'on' : ''} ${className || ''}`}
      aria-label={label}
      title={shortcut ? `${label} (${shortcut})` : label}
      aria-pressed={pressed}
      disabled={disabled}
      onClick={onClick}
    >
      {icon}
    </button>
  );
});
