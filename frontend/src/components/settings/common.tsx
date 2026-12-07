import type { Dispatch, ReactNode, SetStateAction } from 'react';
import { ChevronRight } from 'lucide-react';
import type { Settings } from '../../api';
import { t } from '../../i18n';

/** Props of a settings tab: the edited copy of the settings. */
export interface SettingsTabProps {
  s: Settings;
  set: <K extends keyof Settings>(k: K, v: Settings[K]) => void;
  setS: Dispatch<SetStateAction<Settings>>;
}

/** Inserts elements into a translated sentence in place of its {name} placeholders. */
export function markup(text: string, nodes: Record<string, ReactNode>): ReactNode {
  return text.split(/(\{\w+\})/).map((part, i) => {
    const m = /^\{(\w+)\}$/.exec(part);
    return m && m[1] in nodes ? <span key={i}>{nodes[m[1]]}</span> : part;
  });
}

/** Folded section of rarely used options, at the end of a settings tab. */
export function Advanced({ children }: { children: ReactNode }) {
  return (
    <details className="advanced">
      <summary>
        <ChevronRight size={14} aria-hidden="true" /> {t('login.advanced_options')}
      </summary>
      <div className="advanced-body">{children}</div>
    </details>
  );
}
