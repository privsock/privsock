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
  Monitor,
  SquareTerminal,
} from 'lucide-react';
import { BrowserOpenURL } from '../../wailsjs/runtime/runtime';
import { api, AuthStep, errorMessage, Settings } from '../api';
import { t } from '../i18n';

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
}

export default function Login({ settings, onLoggedIn, version }: Props) {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [subdomain, setSubdomain] = useState('');
  const [identityUrl, setIdentityUrl] = useState('');
  const [advanced, setAdvanced] = useState(false);
  const [step, setStep] = useState<AuthStep | null>(null);
  const [answer, setAnswer] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const answerRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!settings) return;
    setUsername(settings.lastUsername || '');
    setSubdomain(settings.tenantSubdomain || '');
    setIdentityUrl(settings.identityUrl || '');
    if (settings.tenantSubdomain || settings.identityUrl) setAdvanced(true);
  }, [settings]);

  // Asynchronous transitions (push approved, IdP done, timeout...) come as events.
  useEffect(() => {
    return api.on('auth:step', (s: AuthStep) => apply(s));
  }, []);

  useEffect(() => {
    setAnswer('');
    setTimeout(() => answerRef.current?.focus(), 50);
  }, [step?.kind, step?.mechanism?.id]);

  const apply = (s: AuthStep) => {
    if (s.kind === 'done') {
      setStep(null);
      onLoggedIn();
      return;
    }
    if (s.kind === 'error') {
      setError(s.message || t('Erreur inconnue'));
      setStep(null);
      return;
    }
    setError('');
    setStep(s);
  };

  const run = async (fn: () => Promise<AuthStep>) => {
    setBusy(true);
    setError('');
    try {
      apply(await fn());
    } catch (e) {
      setError(errorMessage(e));
      setStep(null);
    } finally {
      setBusy(false);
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

  const cancel = () => {
    api.authCancel();
    setStep(null);
    setBusy(false);
  };

  return (
    <div className="login-screen">
      <div className="login-drag" />
      <div className="login-hero">
        <div className="hero-glow" />
        <div className="hero-content">
          <div className="brand-mark large">
            <ShieldCheck size={34} />
          </div>
          <h1>PAM Desktop Manager</h1>
          <p className="hero-sub">
            {t('Vos connexions RDP et SSH, sécurisées par la passerelle PAM.')}
          </p>
          <ul className="hero-features">
            <li>
              <span className="feat-icon rdp"><Monitor size={16} /></span>
              {t('Bureau à distance via FreeRDP avec mot de passe MFA caching')}
            </li>
            <li>
              <span className="feat-icon ssh"><SquareTerminal size={16} /></span>
              {t('Terminaux SSH intégrés avec clé SSH MFA caching')}
            </li>
            <li>
              <span className="feat-icon pam"><ShieldCheck size={16} /></span>
              {t('Liste des machines synchronisée depuis le portail PAM')}
            </li>
          </ul>
        </div>
      </div>

      <div className="login-panel">
        <div className="login-card">
          {!step && (
            <form onSubmit={submitLogin}>
              <h2>{t('Connexion')}</h2>
              <p className="muted">{t('Authentifiez-vous sur votre tenant PAM.')}</p>

              <label className="field">
                <span>{t("Nom d'utilisateur")}</span>
                <div className="input-icon">
                  <User size={16} />
                  <input
                    autoFocus
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    placeholder="prenom.nom@domaine.12345"
                    autoComplete="username"
                    spellCheck={false}
                  />
                </div>
              </label>

              <label className="field">
                <span>{t('Mot de passe')} <em className="muted">{t('(laisser vide pour une authentification fédérée)')}</em></span>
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
                {advanced ? <ChevronDown size={14} /> : <ChevronRight size={14} />} {t('Options avancées')}
              </button>
              {advanced && (
                <div className="advanced-box">
                  <label className="field">
                    <span>{t('Sous-domaine du tenant')}</span>
                    <input value={subdomain} onChange={(e) => setSubdomain(e.target.value)} placeholder="moncompte" spellCheck={false} />
                  </label>
                  <label className="field">
                    <span>{t("URL du service d'identité (optionnel)")}</span>
                    <input value={identityUrl} onChange={(e) => setIdentityUrl(e.target.value)} placeholder="https://abc1234.id.domaine" spellCheck={false} />
                  </label>
                </div>
              )}

              {error && <div className="alert error">{error}</div>}

              <button className="btn primary block" disabled={busy || !username.trim()}>
                {busy ? <Loader2 className="spin" size={16} /> : <ShieldCheck size={16} />}
                {t('Se connecter')}
              </button>
            </form>
          )}

          {step?.kind === 'mechanisms' && (
            <div>
              <StepHeader title={t('Vérification MFA')} onBack={cancel} />
              <p className="muted">{step.prompt}</p>
              <div className="mech-list">
                {step.mechanisms?.map((m) => {
                  const Icon = mechanismIcons[m.name] || KeyRound;
                  return (
                    <button key={m.id} className="mech-btn" disabled={busy} onClick={() => run(() => api.authSelect(m.id))}>
                      <span className="mech-icon"><Icon size={18} /></span>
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
              <StepHeader title={step.mechanism?.label || t('Vérification')} onBack={cancel} />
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
                <button type="button" className="link-btn" onClick={() => BrowserOpenURL(step.url!)}>
                  <ExternalLink size={14} /> {t("Rouvrir la page du fournisseur d'identité")}
                </button>
              )}
              {error && <div className="alert error">{error}</div>}
              <button className="btn primary block" disabled={busy || !answer.trim()}>
                {busy && <Loader2 className="spin" size={16} />} {t('Valider')}
              </button>
            </form>
          )}

          {step?.kind === 'waiting' && (
            <form onSubmit={submitAnswer}>
              <StepHeader title={step.mechanism?.label || t('En attente')} onBack={cancel} />
              <div className="waiting">
                <div className="pulse-ring">
                  {(() => {
                    const Icon = mechanismIcons[step.mechanism?.name || ''] || Smartphone;
                    return <Icon size={28} />;
                  })()}
                </div>
                {step.generatedValue && (
                  <div className="generated-value">
                    <span>{t('Valeur à confirmer')}</span>
                    <strong>{step.generatedValue}</strong>
                  </div>
                )}
                <p className="muted center">{step.prompt || t('Validez la demande sur votre appareil.')}</p>
              </div>
              {step.canAnswer && (
                <>
                  <label className="field">
                    <span>{t('… ou saisissez le code reçu')}</span>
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
                    {busy && <Loader2 className="spin" size={16} />} {t('Valider le code')}
                  </button>
                </>
              )}
              {error && <div className="alert error">{error}</div>}
            </form>
          )}

          {step?.kind === 'idp' && (
            <div>
              <StepHeader title={t("Fournisseur d'identité")} onBack={cancel} />
              <div className="waiting">
                <div className="pulse-ring">
                  <ExternalLink size={28} />
                </div>
                <p className="muted center">{step.prompt}</p>
              </div>
              <button className="btn block" onClick={() => BrowserOpenURL(step.url!)}>
                <ExternalLink size={16} /> {t('Rouvrir le navigateur')}
              </button>
            </div>
          )}
        </div>
        {version && <div className="login-footer muted">{version}</div>}
      </div>
    </div>
  );
}

function StepHeader({ title, onBack }: { title: string; onBack: () => void }) {
  return (
    <div className="step-header">
      <button type="button" className="icon-btn" onClick={onBack} title={t('Annuler')}>
        <ArrowLeft size={18} />
      </button>
      <h2>{title}</h2>
    </div>
  );
}
