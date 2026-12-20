import { ReactNode } from 'react';

export interface SegmentedOption<T extends string> {
  value: T;
  label: ReactNode;
  icon?: ReactNode;
  disabled?: boolean;
}

/** Row of toggle buttons choosing one value (the chosen one pressed). */
export function Segmented<T extends string>({
  value,
  options,
  onChange,
  big,
  label,
}: {
  value: T;
  options: SegmentedOption<T>[];
  onChange: (v: T) => void;
  big?: boolean;
  /** Accessible name of the group. */
  label?: string;
}) {
  return (
    <div className={`segmented ${big ? 'big' : ''}`} role="group" aria-label={label}>
      {options.map((o) => (
        <button key={o.value} type="button" className={o.value === value ? 'on' : ''} aria-pressed={o.value === value} disabled={o.disabled} onClick={() => onChange(o.value)}>
          {o.icon} {o.label}
        </button>
      ))}
    </div>
  );
}
