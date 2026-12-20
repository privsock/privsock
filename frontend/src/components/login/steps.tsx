// Steps of the sign-in card: the credentials form, then the steps of the
// identity service (MFA mechanisms, code or password, new password, push,
// federated identity provider).
import { FormEvent, ReactNode, useEffect, useRef, useState } from 'react';
import { ArrowLeft, ChevronDown, ChevronRight, ExternalLink, HelpCircle, KeyRound, Loader2, Lock, Mail, MessageSquareText, Phone, ShieldCheck, Smartphone, User, X } from 'lucide-react';
import { Browser } from '@wailsio/runtime';
import type { AuthStep } from '../../api';
import { t } from '../../i18n';
import { IconButton } from '../IconButton';
import { proxySummary } from '../settings/ProxySettings';
import type { LoginFields } from './useLoginFields';

const mechanismIcons: Record<string, typeof Mail> = {
  up: Lock,
  otp: Smartphone,
  oath: KeyRound,
  sms: MessageSquareText,
  email: Mail,
  pf: Phone,
  sq: HelpCircle,
};

function StepHeader({ title, onBack }: { title: string; onBack: () => void }) {
  return (
    <div className="step-header">
      <IconButton icon={<ArrowLeft size={16} />} label={t('common.cancel')} onClick={onBack} />
      <h2>{title}</h2>
    </div>
  );
}

const ErrorAlert = ({ error }: { error: string }) => (error ? <div className="alert error">{error}</div> : null);

interface StepProps {
  step: AuthStep;
  busy: boolean;
  error: string;
  onBack: () => void;
}

/** Answer typed in a step, focused when the step shows (each step mounts afresh). */
function useAnswer() {
  const [answer, setAnswer] = useState('');
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    setTimeout(() => ref.current?.focus(), 50);
  }, []);
  return [answer, setAnswer, ref] as const;
}

/** Form of a step sending an answer (empty answers are not sent). */
function AnswerForm({ answer, onAnswer, children }: { answer: string; onAnswer: (answer: string) => void; children: ReactNode }) {
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!answer.trim()) return;
    onAnswer(answer);
  };
  return <form onSubmit={submit}>{children}</form>;
}

export function CredentialsForm({
  f,
  dialog,
  busy,
  error,
  onSubmit,
  onClose,
  onProxy,
}: {
  f: LoginFields;
  dialog: boolean;
  busy: boolean;
  error: string;
  onSubmit: () => void;
  onClose: () => void;
  onProxy: () => void;
}) {
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit();
      }}
    >
      {dialog ? (
        <>
          <div className="step-header">
            <h2>{t('login.add_tenant')}</h2>
            <span className="spacer" />
            <IconButton icon={<X size={16} />} label={t('common.cancel')} onClick={onClose} />
          </div>
          <p className="muted">{t('login.add_tenant_hint')}</p>
        </>
      ) : (
        <>
          <h2>{t('login.sign_in')}</h2>
          <p className="muted">{t('login.sign_in_to_pam')}</p>
        </>
      )}

      <label className="field">
        <span>{t("login.username")}</span>
        <div className="input-icon">
          <User size={16} />
          <input
            autoFocus
            value={f.username}
            onChange={(e) => f.setUsername(e.target.value)}
            placeholder={t('login.username_placeholder')}
            autoComplete="username"
            spellCheck={false}
          />
        </div>
      </label>

      <label className="field">
        <span>{t('common.password')} <em className="muted">{t('login.leave_empty_for_federated')}</em></span>
        <div className="input-icon">
          <Lock size={16} />
          <input type="password" value={f.password} onChange={(e) => f.setPassword(e.target.value)} autoComplete="current-password" />
        </div>
      </label>

      <button type="button" className="link-btn" onClick={() => f.setAdvanced(!f.advanced)}>
        {f.advanced ? <ChevronDown size={14} /> : <ChevronRight size={14} />} {t('login.advanced_options')}
      </button>
      {f.advanced && (
        <div className="advanced-box">
          <label className="field">
            <span>{t('login.tenant_subdomain')}</span>
            <input value={f.subdomain} onChange={(e) => f.setSubdomain(e.target.value)} placeholder={t('login.subdomain_placeholder')} spellCheck={false} />
          </label>
          <label className="field">
            <span>{t("common.identity_service_url_optional")}</span>
            <input value={f.identityUrl} onChange={(e) => f.setIdentityUrl(e.target.value)} placeholder={t('common.identity_url_placeholder')} spellCheck={false} />
          </label>
          <div className="field">
            <span>{t('proxy.title')}</span>
            <div className="proxy-summary">
              <span className="muted">{proxySummary(f.proxy ?? { proxyMode: 'system', proxyUrl: '' })}</span>
              <button type="button" className="link-btn" onClick={onProxy}>
                {t('proxy.change')}
              </button>
            </div>
          </div>
        </div>
      )}

      <ErrorAlert error={error} />

      <button className="btn primary block" disabled={busy || !f.username.trim()}>
        {busy ? <Loader2 className="spin" size={16} /> : <ShieldCheck size={16} />}
        {t('login.sign_in_2')}
      </button>
    </form>
  );
}

export function MechanismsStep({ step, busy, error, onBack, onSelect }: StepProps & { onSelect: (id: string) => void }) {
  return (
    <div>
      <StepHeader title={t('login.mfa_verification')} onBack={onBack} />
      <p className="muted">{step.prompt}</p>
      <div className="mech-list">
        {step.mechanisms?.map((m) => {
          const Icon = mechanismIcons[m.name] || KeyRound;
          return (
            <button key={m.id} className="mech-btn" disabled={busy} onClick={() => onSelect(m.id)}>
              <span className="mech-icon"><Icon size={16} /></span>
              <span>{m.label}</span>
              <ChevronRight size={16} className="mech-chevron" />
            </button>
          );
        })}
      </div>
      <ErrorAlert error={error} />
    </div>
  );
}

/** A code (answer) or a password asked by the identity service. */
export function AnswerStep({ step, busy, error, onBack, onAnswer }: StepProps & { onAnswer: (answer: string) => void }) {
  const [answer, setAnswer, ref] = useAnswer();
  return (
    <AnswerForm answer={answer} onAnswer={onAnswer}>
      <StepHeader title={step.mechanism?.label || t('common.verification')} onBack={onBack} />
      <p className="muted">{step.prompt}</p>
      <label className="field">
        <input
          ref={ref}
          type={step.kind === 'password' ? 'password' : 'text'}
          className={step.kind === 'answer' ? 'code-input' : ''}
          value={answer}
          onChange={(e) => setAnswer(e.target.value)}
          autoComplete="one-time-code"
          spellCheck={false}
        />
      </label>
      {step.url && (
        <button type="button" className="link-btn" onClick={() => Browser.OpenURL(step.url!)}>
          <ExternalLink size={14} /> {t("login.reopen_identity_provider_page")}
        </button>
      )}
      <ErrorAlert error={error} />
      <button className="btn primary block" disabled={busy || !answer.trim()}>
        {busy && <Loader2 className="spin" size={16} />} {t('common.submit')}
      </button>
    </AnswerForm>
  );
}

/** Expired password: the new one and its confirmation, with the rules of the identity service. */
export function NewPasswordStep({ step, busy, error, onBack, onAnswer }: StepProps & { onAnswer: (answer: string) => void }) {
  const [answer, setAnswer, ref] = useAnswer();
  const [confirmAnswer, setConfirmAnswer] = useState('');
  return (
    <AnswerForm answer={answer} onAnswer={onAnswer}>
      <StepHeader title={step.mechanism?.label || t('login.new_password')} onBack={onBack} />
      <p className="muted">{step.prompt}</p>
      <label className="field">
        <span>{t('login.new_password')}</span>
        <input ref={ref} type="password" value={answer} onChange={(e) => setAnswer(e.target.value)} autoComplete="new-password" />
      </label>
      <label className="field">
        <span>{t('login.confirm_new_password')}</span>
        <input
          type="password"
          value={confirmAnswer}
          onChange={(e) => setConfirmAnswer(e.target.value)}
          autoComplete="new-password"
          className={confirmAnswer && confirmAnswer !== answer ? 'invalid' : ''}
        />
      </label>
      {step.message && <p className="hint">{step.message}</p>}
      {confirmAnswer && confirmAnswer !== answer && <p className="hint db-hint-error">{t('login.passwords_do_not_match')}</p>}
      <ErrorAlert error={error} />
      <button className="btn primary block" disabled={busy || !answer || answer !== confirmAnswer}>
        {busy && <Loader2 className="spin" size={16} />} {t('login.change_password')}
      </button>
    </AnswerForm>
  );
}

/** Waiting for an approval on a device (push), possibly with a code to type instead. */
export function WaitingStep({ step, busy, error, onBack, onAnswer }: StepProps & { onAnswer: (answer: string) => void }) {
  const [answer, setAnswer, ref] = useAnswer();
  const Icon = mechanismIcons[step.mechanism?.name || ''] || Smartphone;
  return (
    <AnswerForm answer={answer} onAnswer={onAnswer}>
      <StepHeader title={step.mechanism?.label || t('common.pending')} onBack={onBack} />
      <div className="waiting">
        <div className="pulse-ring">
          <Icon size={20} />
        </div>
        {step.generatedValue && (
          <div className="generated-value">
            <span>{t('login.value_to_confirm')}</span>
            <strong>{step.generatedValue}</strong>
          </div>
        )}
        <p className="muted center">{step.prompt || t('login.approve_request_on_device')}</p>
      </div>
      {step.canAnswer && (
        <>
          <label className="field">
            <span>{t('login.or_enter_code_you')}</span>
            <input ref={ref} className="code-input" value={answer} onChange={(e) => setAnswer(e.target.value)} autoComplete="one-time-code" spellCheck={false} />
          </label>
          <button className="btn primary block" disabled={busy || !answer.trim()}>
            {busy && <Loader2 className="spin" size={16} />} {t('login.verify_code')}
          </button>
        </>
      )}
      <ErrorAlert error={error} />
    </AnswerForm>
  );
}

/** Federated identity provider: signing in in the browser. */
export function IdpStep({ step, onBack }: Pick<StepProps, 'step' | 'onBack'>) {
  return (
    <div>
      <StepHeader title={t("login.identity_provider")} onBack={onBack} />
      <div className="waiting">
        <div className="pulse-ring">
          <ExternalLink size={20} />
        </div>
        <p className="muted center">{step.prompt}</p>
      </div>
      <button className="btn block" onClick={() => Browser.OpenURL(step.url!)}>
        <ExternalLink size={16} /> {t('login.reopen_browser')}
      </button>
    </div>
  );
}
