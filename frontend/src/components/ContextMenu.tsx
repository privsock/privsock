import { KeyboardEvent as ReactKeyboardEvent, ReactNode, useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Check, ChevronRight, MoreHorizontal } from 'lucide-react';
import { useLayer } from './layers';
import { runAction } from './runAction';
import { useToast } from './Toasts';

export interface MenuItem {
  label: string;
  icon?: ReactNode;
  /** An action returning a promise: its failure is shown as an error toast titled with the label. */
  onClick?: () => unknown;
  danger?: boolean;
  disabled?: boolean;
  separator?: boolean;
  shortcut?: string;
  /** Tooltip. */
  title?: string;
  /** Shown as a sub-item (e.g. the choices of an option). */
  indent?: boolean;
  /** Second line, muted (e.g. a token expiry). */
  hint?: string;
  /** Hint shown as a warning. */
  hintWarn?: boolean;
  /** Items of a submenu, opened on the right (hover, click, → / Enter). */
  submenu?: MenuItem[];
  /** One choice among several (radio item): checked or not, shown with a check mark. */
  checked?: boolean;
}

interface MenuProps {
  items: MenuItem[];
  onClose: () => void;
  /** Fixed position (context menus); without it, the menu is placed by its CSS class. */
  at?: { x: number; y: number };
  className?: string;
  /** Elements whose clicks do not close the menu (e.g. the button that toggles it). */
  keepOpenOn?: React.RefObject<HTMLElement | null>;
  /** "end": at.x is the right edge of the menu (menus opened from a button on the right). */
  align?: 'start' | 'end';
  /** Non-interactive block above the items (e.g. the signed-in user). */
  header?: ReactNode;
  /** Accessible name of the menu. */
  label?: string;
  /** Submenus: closes every menu after an item is chosen (onClose only closes this one). */
  onDone?: () => void;
  /** Submenus: left edge of the parent item, where the menu goes when there is no room on the right. */
  flipX?: number;
  /** Focus the first item when opened (false for a submenu opened by hovering). */
  autoFocus?: boolean;
}

/**
 * Menu with the keyboard behaviour of a menu: the first item is focused,
 * arrows / Home / End move between the items, Enter or Space activate,
 * Escape and Tab close (focus given back). A click outside closes it.
 */
export function Menu({ items, onClose, at, className, keepOpenOn, align, header, label, onDone, flipX, autoFocus = true }: MenuProps) {
  const ref = useRef<HTMLDivElement>(null);
  const toast = useToast();
  const [pos, setPos] = useState(at);
  // Open submenu: index of its item, and whether it takes the focus.
  const [sub, setSub] = useState<{ index: number; focus: boolean } | null>(null);
  const closeSub = useCallback(() => setSub(null), []);
  useLayer(onClose);

  // Keep a positioned menu inside the window.
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || !at) return;
    const r = el.getBoundingClientRect();
    let x = align === 'end' ? at.x - r.width : at.x;
    if (flipX !== undefined && x + r.width > window.innerWidth - 8) x = flipX - r.width;
    setPos({ x: Math.max(4, Math.min(x, window.innerWidth - r.width - 8)), y: Math.max(4, Math.min(at.y, window.innerHeight - r.height - 8)) });
  }, [at?.x, at?.y, align]);

  // Initial focus on the first item; the focus goes back where it was on close.
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    if (autoFocus) enabledItems(ref.current)[0]?.focus();
    return () => {
      const lost = !document.activeElement || document.activeElement === document.body;
      if (lost && previous?.isConnected) previous.focus();
    };
  }, []);

  useEffect(() => {
    const down = (e: MouseEvent) => {
      const target = e.target as Node;
      if (ref.current?.contains(target) || keepOpenOn?.current?.contains(target)) return;
      onClose();
    };
    window.addEventListener('mousedown', down);
    window.addEventListener('blur', onClose);
    return () => {
      window.removeEventListener('mousedown', down);
      window.removeEventListener('blur', onClose);
    };
  }, [onClose, keepOpenOn]);

  const onKeyDown = (e: ReactKeyboardEvent) => {
    const list = enabledItems(ref.current);
    const i = list.indexOf(document.activeElement as HTMLElement);
    const go = (n: number) => list[(n + list.length) % list.length]?.focus();
    switch (e.key) {
      case 'ArrowDown':
        go(i + 1);
        break;
      case 'ArrowUp':
        go(i < 0 ? list.length - 1 : i - 1);
        break;
      case 'Home':
        go(0);
        break;
      case 'End':
        go(list.length - 1);
        break;
      case 'Tab':
        onClose();
        break;
      case 'ArrowRight': {
        const k = i < 0 ? -1 : Number(list[i].dataset.index);
        if (k < 0 || !items[k]?.submenu) return;
        setSub({ index: k, focus: true });
        break;
      }
      case 'ArrowLeft':
        // In a submenu: back to its item.
        if (!onDone) return;
        onClose();
        break;
      default: {
        // Type-ahead: the next item starting with the typed letter.
        if (e.key.length !== 1 || e.metaKey || e.ctrlKey || e.altKey || e.key === ' ') return;
        const k = e.key.toLowerCase();
        const order = [...list.slice(i + 1), ...list.slice(0, i + 1)];
        order.find((el) => el.textContent?.trim().toLowerCase().startsWith(k))?.focus();
      }
    }
    e.preventDefault();
    e.stopPropagation();
  };

  return (
    <div
      className={`context-menu ${className || ''}`}
      ref={ref}
      role="menu"
      aria-label={label}
      style={pos ? { left: pos.x, top: pos.y } : undefined}
      onKeyDown={onKeyDown}
      onContextMenu={(e) => e.preventDefault()}
    >
      {header && <div className="menu-header">{header}</div>}
      {items.map((it, i) =>
        it.separator ? (
          <div key={i} className="menu-sep" role="separator" />
        ) : (
          <button
            key={i}
            type="button"
            role={it.checked === undefined ? 'menuitem' : 'menuitemradio'}
            aria-checked={it.checked}
            tabIndex={-1}
            data-index={i}
            className={`menu-item ${it.danger ? 'danger' : ''} ${it.indent ? 'indent' : ''} ${sub?.index === i ? 'on' : ''}`}
            title={it.title}
            disabled={it.disabled}
            aria-haspopup={it.submenu ? 'menu' : undefined}
            aria-expanded={it.submenu ? sub?.index === i : undefined}
            onMouseEnter={() => setSub(it.submenu ? (s) => (s?.index === i ? s : { index: i, focus: false }) : null)}
            onClick={() => {
              if (it.submenu) return setSub({ index: i, focus: true });
              (onDone ?? onClose)();
              if (it.onClick) void runAction(toast, it.label, it.onClick);
            }}
          >
            <span className="menu-icon">{it.checked === undefined ? it.icon : it.checked ? <Check size={14} /> : null}</span>
            {it.hint ? (
              <span className="menu-label">
                {it.label}
                <span className={`menu-hint ${it.hintWarn ? 'warn' : ''}`}>{it.hint}</span>
              </span>
            ) : (
              <span className="menu-label">{it.label}</span>
            )}
            {it.shortcut && <span className="menu-shortcut">{it.shortcut}</span>}
            {it.submenu && <ChevronRight size={14} className="menu-shortcut" aria-hidden="true" />}
          </button>
        ),
      )}
      {sub && items[sub.index]?.submenu && (
        <SubMenu
          key={sub.index}
          parent={ref.current?.querySelector<HTMLElement>(`[data-index="${sub.index}"]`) ?? null}
          items={items[sub.index].submenu!}
          focus={sub.focus}
          onClose={closeSub}
          onDone={onDone ?? onClose}
        />
      )}
    </div>
  );
}

/** Submenu of an item, inside its menu's element (a click in it is not outside the menu). */
function SubMenu({ parent, items, focus, onClose, onDone }: { parent: HTMLElement | null; items: MenuItem[]; focus: boolean; onClose: () => void; onDone: () => void }) {
  const r = parent?.getBoundingClientRect();
  if (!r) return null;
  return <Menu items={items} onClose={onClose} onDone={onDone} at={{ x: r.right + 2, y: r.top - 5 }} flipX={r.left - 2} autoFocus={focus} />;
}

// Own items only (not those of an open submenu, rendered inside the menu).
const enabledItems = (root: HTMLElement | null) => Array.from(root?.querySelectorAll<HTMLElement>(':scope > [role="menuitem"]:not([disabled]), :scope > [role="menuitemradio"]:not([disabled])') ?? []);

/** Context menu at the pointer (or under a row, from the keyboard). */
export default function ContextMenu({ x, y, items, onClose }: { x: number; y: number; items: MenuItem[]; onClose: () => void }) {
  return <Menu items={items} onClose={onClose} at={{ x, y }} />;
}

/**
 * Button opening a menu under it (a "⋯" button by default): the menu is
 * rendered in the body (not clipped by a toolbar, nor moved by a transformed
 * parent), aligned on the button's right edge unless align is "start".
 */
export function MenuButton({
  items,
  label,
  icon,
  className = 'icon-btn',
  children,
  align = 'end',
  header,
  disabled,
}: {
  items: MenuItem[] | (() => MenuItem[]);
  /** Accessible name and tooltip of the button. */
  label: string;
  icon?: ReactNode;
  className?: string;
  /** Visible content of the button (default: the icon). */
  children?: ReactNode;
  align?: 'start' | 'end';
  header?: ReactNode;
  disabled?: boolean;
}) {
  const button = useRef<HTMLButtonElement>(null);
  const [at, setAt] = useState<{ x: number; y: number } | null>(null);
  const close = useCallback(() => setAt(null), []);
  const toggle = () => {
    if (at) return close();
    const r = button.current!.getBoundingClientRect();
    setAt({ x: align === 'end' ? r.right : r.left, y: r.bottom + 4 });
  };
  return (
    <>
      <button
        ref={button}
        type="button"
        className={`${className} ${at ? 'on' : ''}`}
        title={label}
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={!!at}
        disabled={disabled}
        onClick={toggle}
      >
        {children ?? icon ?? <MoreHorizontal size={16} />}
      </button>
      {at &&
        createPortal(
          <Menu items={typeof items === 'function' ? items() : items} onClose={close} at={at} align={align} keepOpenOn={button} header={header} label={label} />,
          document.body,
        )}
    </>
  );
}
