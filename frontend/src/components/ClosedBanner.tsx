import { ReactNode } from 'react';
import { RotateCw, Unplug } from 'lucide-react';

/** Banner of a session tab whose connection failed or closed, with its reconnect button. */
export function ClosedBanner({
  className,
  message,
  retryLabel,
  onRetry,
  children,
}: {
  /** Variant classes added to "terminal-banner" (error, closed, sftp-banner…). */
  className: string;
  message: string;
  retryLabel: string;
  onRetry: () => void;
  /** Extra actions, before the reconnect button. */
  children?: ReactNode;
}) {
  return (
    <div className={`terminal-banner ${className}`} role="alert">
      <Unplug size={16} />
      <span>{message}</span>
      {children}
      <button className="btn small" onClick={onRetry}>
        <RotateCw size={14} /> {retryLabel}
      </button>
    </div>
  );
}
