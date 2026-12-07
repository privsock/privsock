import { ReactNode, useId, useRef } from 'react';
import { X } from 'lucide-react';
import { t } from '../i18n';
import { useFocusTrap, useLayer } from './layers';

/** Dialog widths, defined once in styles.css: 440, 560 and 840 px. */
export type ModalSize = 'sm' | 'md' | 'lg';

interface FrameProps {
  onClose: () => void;
  /** Closes on a click outside the dialog: only for read-only dialogs (a form would lose its input). */
  closeOnBackdrop?: boolean;
  className?: string;
  /** Accessible name: the ID of the title element, or a label. */
  labelledBy?: string;
  label?: string;
  children: ReactNode;
}

/**
 * Backdrop and dialog box: modal semantics, Escape (top dialog only), focus
 * kept inside. Modal adds the usual header and footer.
 */
export function ModalFrame({ onClose, closeOnBackdrop, className, labelledBy, label, children }: FrameProps) {
  const ref = useRef<HTMLDivElement>(null);
  const layer = useLayer(onClose);
  useFocusTrap(ref, layer);
  return (
    <div className="modal-backdrop" onMouseDown={(e) => closeOnBackdrop && e.target === e.currentTarget && onClose()}>
      <div className={`modal ${className || ''}`} ref={ref} role="dialog" aria-modal="true" aria-labelledby={labelledBy} aria-label={label} tabIndex={-1}>
        {children}
      </div>
    </div>
  );
}

export function Modal({
  title,
  onClose,
  children,
  footer,
  size = 'md',
  closeOnBackdrop,
  className,
}: {
  title: string;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
  /** Width (see .modal.sm / .modal.lg): the height follows the content, within the window. */
  size?: ModalSize;
  closeOnBackdrop?: boolean;
  className?: string;
}) {
  const titleId = useId();
  return (
    <ModalFrame onClose={onClose} closeOnBackdrop={closeOnBackdrop} className={`${size} ${className || ''}`} labelledBy={titleId}>
      <div className="modal-header">
        <h2 id={titleId}>{title}</h2>
        <button type="button" className="icon-btn" onClick={onClose} aria-label={t('common.close')} title={t('common.close')}>
          <X size={16} />
        </button>
      </div>
      <div className="modal-body">{children}</div>
      {footer && <div className="modal-footer">{footer}</div>}
    </ModalFrame>
  );
}
