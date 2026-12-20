import { ReactNode } from 'react';
import { Check, RotateCw, X } from 'lucide-react';
import { t } from '../i18n';
import { Progress, stageIndex } from './connectStages';

/** What the session step opens. */
export type StepperKind = 'rdp' | 'ssh' | 'sftp' | 'db' | 'psm';

function sessionLabel(kind: StepperKind) {
  switch (kind) {
    case 'rdp':
      return t('connect.step_desktop');
    case 'sftp':
      return t('connect.step_files');
    case 'db':
      return t('connect.step_database');
    case 'psm':
      return t('connect.step_psm_session');
    default:
      return t('connect.step_shell');
  }
}

type StepState = 'done' | 'current' | 'failed' | 'todo';

/**
 * Connection steps from left to right: credentials from the PAM platform, the
 * PAM gateway, the target session. Passed steps are checked, the current one
 * is animated (with the line towards the next one), a failed one is red.
 * Without progress yet, the first step is the current one; "done" checks them
 * all. error marks the current step failed when the progress has no failure
 * of its own (the call failed on the interface side).
 */
export function ConnectStepper({ progress, kind, error }: { progress?: Progress; kind: StepperKind; error?: string }) {
  // PSM: the PSM connection asked to the platform, its HTML5 gateway page loading, the session shown.
  const labels = [t('connect.step_credentials'), kind === 'psm' ? t('connect.step_html5_gateway') : t('connect.step_gateway'), sessionLabel(kind)];
  const current = progress ? stageIndex(progress.stage) : 0;
  const failed = !!(progress?.error || error);
  const stateOf = (i: number): StepState => (i < current ? 'done' : i > current ? 'todo' : failed ? 'failed' : 'current');
  const stateText: Record<StepState, string> = {
    done: t('connect.state_done'),
    current: t('connect.state_current'),
    failed: t('connect.state_failed'),
    todo: t('connect.state_todo'),
  };
  return (
    <ol className={`stepper ${failed ? 'failed' : ''}`} aria-label={t('connect.progress')}>
      {labels.map((label, i) => {
        const state = stateOf(i);
        const line = i < current ? 'done' : i === current && !failed ? 'active' : '';
        return (
          <li key={i} className={`step ${state}`} aria-current={state === 'current' || state === 'failed' ? 'step' : undefined}>
            <span className="step-dot" aria-hidden="true">
              {state === 'done' ? <Check size={12} strokeWidth={3} /> : state === 'failed' ? <X size={12} strokeWidth={3} /> : i + 1}
            </span>
            <span className="step-label">
              {label}
              <span className="sr-only"> — {stateText[state]}</span>
            </span>
            {i < labels.length - 1 && <span className={`step-line ${line}`} aria-hidden="true" />}
          </li>
        );
      })}
    </ol>
  );
}

/**
 * Card shown over a tab while it connects: its title, the steps and, once
 * failed, the message with Retry (and extra actions).
 */
export function ConnectCard({
  title,
  kind,
  progress,
  error,
  onRetry,
  retryLabel,
  children,
}: {
  /** Name of the target. */
  title: string;
  kind: StepperKind;
  progress?: Progress;
  /** Failure seen by the tab (its message wins over the backend's). */
  error?: string;
  onRetry?: () => void;
  retryLabel?: string;
  children?: ReactNode;
}) {
  const message = error || progress?.error;
  return (
    <div className="terminal-overlay">
      <div className={`overlay-card connect-card ${message ? 'failed' : ''}`} role={message ? 'alert' : 'status'}>
        <strong className="connect-title">{message ? t('connect.failed_to', { name: title }) : t('connect.connecting_to', { name: title })}</strong>
        <ConnectStepper progress={progress} kind={kind} error={error} />
        {message && (
          <div className="connect-error">
            <span className="connect-message">{message}</span>
            <span className="connect-actions">
              {children}
              {onRetry && (
                <button type="button" className="btn small" onClick={onRetry}>
                  <RotateCw size={14} /> {retryLabel || t('common.retry')}
                </button>
              )}
            </span>
          </div>
        )}
      </div>
    </div>
  );
}

/**
 * Connect card of a session tab by phase: the steps while connecting, the
 * failed step with its message and Retry once failed, nothing otherwise.
 */
export function SessionConnectOverlay({
  phase,
  ...card
}: {
  phase: 'connecting' | 'failed' | null;
  title: string;
  kind: StepperKind;
  progress?: Progress;
  error?: string;
  onRetry?: () => void;
  retryLabel?: string;
  children?: ReactNode;
}) {
  if (phase === 'connecting') return <ConnectCard title={card.title} kind={card.kind} progress={card.progress} />;
  if (phase === 'failed') return <ConnectCard {...card} />;
  return null;
}
