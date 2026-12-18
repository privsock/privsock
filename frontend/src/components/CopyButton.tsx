import { useEffect, useRef, useState } from 'react';
import { Check, Copy } from 'lucide-react';
import { api } from '../api';
import { t } from '../i18n';
import { useRunAction } from './runAction';

/**
 * Copies a text to the clipboard; `copied` stays true for a moment (timer
 * cleared on unmount). A failure is shown as an error toast.
 */
export function useCopied(ms = 1500): [boolean, (text: string) => Promise<void>] {
  const [copied, setCopied] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const run = useRunAction();
  useEffect(() => () => clearTimeout(timer.current), []);
  const copy = (text: string) =>
    run(t('common.copy_failed'), async () => {
      await api.copy(text);
      setCopied(true);
      clearTimeout(timer.current);
      timer.current = setTimeout(() => setCopied(false), ms);
    });
  return [copied, copy];
}

/** Copy button showing a check mark once copied: icon only, or icon and label. */
export function CopyButton({
  text,
  label,
  title,
  className = 'icon-btn',
  size = 16,
  disabled,
}: {
  text: string;
  label?: string;
  title?: string;
  className?: string;
  size?: number;
  disabled?: boolean;
}) {
  const [copied, copy] = useCopied();
  return (
    <button type="button" className={className} onClick={() => copy(text)} title={title} aria-label={label ? undefined : title} disabled={disabled}>
      {copied ? <Check size={size} className="ok" /> : <Copy size={size} />}
      {label && <> {label}</>}
    </button>
  );
}
