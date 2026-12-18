import { FormEvent, useEffect, useRef, useState } from 'react';
import {
  ArrowLeft,
  ChevronDown,
  ChevronRight,
  ExternalLink,
  KeyRound,
  Loader2,
  Lock,
  Mail,
  MessageSquareText,
  Phone,
  ShieldCheck,
  Smartphone,
  User,
  HelpCircle,
  X,
} from 'lucide-react';
import { Browser } from '@wailsio/runtime';
import { api, AuthStep, errorMessage, Settings } from '../api';
import { ProxyDialog, proxySummary } from './settings/ProxySettings';
import { t } from '../i18n';
import logo from '../assets/logo.png';
import { ModalFrame } from './Modal';

const mechanismIcons: Record<string, typeof Mail> = {
  up: Lock,
  otp: Smartphone,
  oath: KeyRound,
  sms: MessageSquareText,
  email: Mail,
  pf: Phone,
  sq: HelpCircle,
};

interface Props {
  settings: Settings | null;
  onLoggedIn: () => void;
  /** Version of the application (git commit), shown at the bottom. */
  version?: string;
  /** Sign-in to an additional tenant, in a dialog over the application. */
  onClose?: () => void;
}

export default function Login({ settings, onLoggedIn, version, onClose }: Props) {
  const dialog = !!onClose;
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [subdomain, setSubdomain] = useState('');
  const [identityUrl, setIdentityUrl] = useState('');
  const [advanced, setAdvanced] = useState(false);
  const [proxyOpen, setProxyOpen] = useState(false);
  const [proxy, setProxy] = useState<Pick<Settings, 'proxyMode' | 'proxyUrl'> | null>(null);
  const [step, setStep] = useState<AuthStep | null>(null);
  const [answer, setAnswer] = useState('');
  const [confirmAnswer, setConfirmAnswer] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const answerRef = useRef<HTMLInputElement>(null);

  // The fields are prefilled once from the settings: settings saved later
  // (proxy, settings:changed) must not replace what the user typed.
  const prefilled = useRef(false);
  useEffect(() => {
    if (settings) setProxy({ proxyMode: settings.proxyMode, proxyUrl: settings.proxyUrl });
    // Another tenant: usually another account, on another subdomain.
    if (!settings || dialog || prefilled.current) return;
    prefilled.current = true;
    setUsername(settings.lastUsername || '');
    setSubdomain(settings.tenantSubdomain || '');
    setIdentityUrl(settings.identityUrl || '');
    if (settings.tenantSubdomain || settings.identityUrl) setAdvanced(true);
  }, [settings]);

  // Asynchronous transitions (push approved, IdP done, timeout...) come as
  // events; applied with the latest callbacks.
  const applyRef = useRef<(s: AuthStep) => void>(() => {});
  useEffect(() => {
    return api.on('auth:step', (s: AuthStep) => applyRef.current(s));
  }, []);

  useEffect(() => {
    setAnswer('');
    setConfirmAnswer('');
    setTimeout(() => answerRef.current?.focus(), 50);
  }, [step?.kind, step?.mechanism?.id]);

  const apply = (s: AuthStep) => {
    if (s.kind === 'done') {
      setStep(null);
      onLoggedIn();
      return;
    }
    if (s.kind === 'error') {
      setError(s.message || t('login.unknown_error'));
      setStep(null);
      return;
    }
    setError('');
    setStep(s);
  };
  applyRef.current = apply;

  // Each request and each cancel is a generation: the answer of a request
  // canceled meanwhile (Back, closed) is dropped, error included, and does
  // not end the busy state of a newer one.
  const generation = useRef(0);
  const run = async (fn: () => Promise<AuthStep>) => {
    const gen = ++generation.current;
    setBusy(true);
    setError('');
    try {
      const s = await fn();
      if (gen === generation.current) apply(s);
    } catch (e) {
      if (gen !== generation.current) return;
      setError(errorMessage(e));
      setStep(null);
    } finally {
      if (gen === generation.current) setBusy(false);
    }
  };

  const submitLogin = (e: FormEvent) => {
    e.preventDefault();
    run(() => api.authStart(username, password, advanced ? subdomain : '', advanced ? identityUrl : ''));
  };

  const submitAnswer = (e: FormEvent) => {
    e.preventDefault();
    if (!answer.trim()) return;
    run(() => api.authAnswer(answer));
  };

  // Canceling cannot fail in a way the user can act on: the dialog is reset anyway.
  const authCancel = () => void api.authCancel().catch(() => {});

  const cancel = () => {
    generation.current++;
    authCancel();
    setStep(null);
    setBusy(false);
  };

  const close = () => {
    generation.current++;
    authCancel();
    onClose?.();
  };

  const card = (
    <div className="login-card">
      {!step && (
        <form onSubmit={submitLogin}>
          {dialog ? (
            <>
              <div className="step-header">
                <h2>{t('login.add_tenant')}</h2>
                <span className="spacer" />
                <button type="button" className="icon-btn" onClick={close} title={t('common.cancel')} aria-label={t('common.cancel')}>
                  <X size={16} />
                </button>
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
                value={username}
                onChange={(e) => setUsername(e.target.value)}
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
              <input
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                autoComplete="current-password"
              />
            </div>
          </label>

          <button type="button" className="link-btn" onClick={() => setAdvanced(!advanced)}>
            {advanced ? <ChevronDown size={14} /> : <ChevronRight size={14} />} {t('login.advanced_options')}
          </button>
          {advanced && (
            <div className="advanced-box">
              <label className="field">
                <span>{t('login.tenant_subdomain')}</span>
                <input value={subdomain} onChange={(e) => setSubdomain(e.target.value)} placeholder={t('login.subdomain_placeholder')} spellCheck={false} />
              </label>
              <label className="field">
                <span>{t("common.identity_service_url_optional")}</span>
                <input value={identityUrl} onChange={(e) => setIdentityUrl(e.target.value)} placeholder={t('common.identity_url_placeholder')} spellCheck={false} />
              </label>
              <div className="field">
                <span>{t('proxy.title')}</span>
                <div className="proxy-summary">
                  <span className="muted">{proxySummary(proxy ?? { proxyMode: 'system', proxyUrl: '' })}</span>
                  <button type="button" className="link-btn" onClick={() => setProxyOpen(true)}>
                    {t('proxy.change')}
                  </button>
                </div>
              </div>
            </div>
          )}

          {error && <div className="alert error">{error}</div>}

          <button className="btn primary block" disabled={busy || !username.trim()}>
            {busy ? <Loader2 className="spin" size={16} /> : <ShieldCheck size={16} />}
            {t('login.sign_in_2')}
          </button>
        </form>
      )}

      {step?.kind === 'mechanisms' && (
        <div>
          <StepHeader title={t('login.mfa_verification')} onBack={cancel} />
          <p className="muted">{step.prompt}</p>
          <div className="mech-list">
            {step.mechanisms?.map((m) => {
              const Icon = mechanismIcons[m.name] || KeyRound;
              return (
                <button key={m.id} className="mech-btn" disabled={busy} onClick={() => run(() => api.authSelect(m.id))}>
                  <span className="mech-icon"><Icon size={16} /></span>
                  <span>{m.label}</span>
                  <ChevronRight size={16} className="mech-chevron" />
                </button>
              );
            })}
          </div>
          {error && <div className="alert error">{error}</div>}
        </div>
      )}

      {(step?.kind === 'answer' || step?.kind === 'password') && (
        <form onSubmit={submitAnswer}>
          <StepHeader title={step.mechanism?.label || t('common.verification')} onBack={cancel} />
          <p className="muted">{step.prompt}</p>
          <label className="field">
            <input
              ref={answerRef}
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
          {error && <div className="alert error">{error}</div>}
          <button className="btn primary block" disabled={busy || !answer.trim()}>
            {busy && <Loader2 className="spin" size={16} />} {t('common.submit')}
          </button>
        </form>
      )}

      {step?.kind === 'new_password' && (
        <form onSubmit={submitAnswer}>
          <StepHeader title={step.mechanism?.label || t('login.new_password')} onBack={cancel} />
          <p className="muted">{step.prompt}</p>
          <label className="field">
            <span>{t('login.new_password')}</span>
            <input ref={answerRef} type="password" value={answer} onChange={(e) => setAnswer(e.target.value)} autoComplete="new-password" />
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
          {error && <div className="alert error">{error}</div>}
          <button className="btn primary block" disabled={busy || !answer || answer !== confirmAnswer}>
            {busy && <Loader2 className="spin" size={16} />} {t('login.change_password')}
          </button>
        </form>
      )}

      {step?.kind === 'waiting' && (
        <form onSubmit={submitAnswer}>
          <StepHeader title={step.mechanism?.label || t('common.pending')} onBack={cancel} />
          <div className="waiting">
            <div className="pulse-ring">
              {(() => {
                const Icon = mechanismIcons[step.mechanism?.name || ''] || Smartphone;
                return <Icon size={20} />;
              })()}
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
                <input
                  ref={answerRef}
                  className="code-input"
                  value={answer}
                  onChange={(e) => setAnswer(e.target.value)}
                  autoComplete="one-time-code"
                  spellCheck={false}
                />
              </label>
              <button className="btn primary block" disabled={busy || !answer.trim()}>
                {busy && <Loader2 className="spin" size={16} />} {t('login.verify_code')}
              </button>
            </>
          )}
          {error && <div className="alert error">{error}</div>}
        </form>
      )}

      {step?.kind === 'idp' && (
        <div>
          <StepHeader title={t("login.identity_provider")} onBack={cancel} />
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
      )}
    </div>
  );

  const proxyDialog = proxyOpen && (
    <ProxyDialog onClose={() => setProxyOpen(false)} onSaved={(n) => setProxy({ proxyMode: n.proxyMode, proxyUrl: n.proxyUrl })} />
  );

  if (dialog) {
    // No closing on a click outside: it would lose the input, or cancel a
    // pending authentication (push). Escape goes back from a step, and closes
    // the dialog from the form (not while a request runs).
    const escape = () => {
      if (step) cancel();
      else if (!busy) close();
    };
    return (
      <>
        <ModalFrame onClose={escape} className="sm login-modal" label={t('login.add_tenant')}>
          {card}
        </ModalFrame>
        {proxyDialog}
      </>
    );
  }

  return (
    <div className="login-screen">
      <div className="login-drag" />
      <div className="login-center">
        <div className="login-brand">
          <img className="brand-mark" src={logo} alt="" />
          <span>Privilege Socket</span>
        </div>
        <div className="login-box">{card}</div>
        {version && <div className="login-footer muted">{version}</div>}
      </div>
      {proxyDialog}
    </div>
  );
}

function StepHeader({ title, onBack }: { title: string; onBack: () => void }) {
  return (
    <div className="step-header">
      <button type="button" className="icon-btn" onClick={onBack} title={t('common.cancel')} aria-label={t('common.cancel')}>
        <ArrowLeft size={16} />
      </button>
      <h2>{title}</h2>
    </div>
  );
}
