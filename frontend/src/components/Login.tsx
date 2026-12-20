import { useState } from 'react';
import { api, Settings } from '../api';
import { ProxyDialog } from './settings/ProxySettings';
import { t } from '../i18n';
import logo from '../assets/logo.png';
import { ModalFrame } from './Modal';
import { useAuthFlow } from './login/useAuthFlow';
import { useLoginFields } from './login/useLoginFields';
import { AnswerStep, CredentialsForm, IdpStep, MechanismsStep, NewPasswordStep, WaitingStep } from './login/steps';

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
  const f = useLoginFields(settings, dialog);
  const [proxyOpen, setProxyOpen] = useState(false);
  const { step, busy, error, run, cancel, abort } = useAuthFlow(onLoggedIn);

  const close = () => {
    abort();
    onClose?.();
  };

  const answer = (a: string) => run(() => api.authAnswer(a));
  const stepProps = { busy, error, onBack: cancel };
  // A new step (kind or mechanism) starts with an empty answer.
  const key = `${step?.kind}:${step?.mechanism?.id ?? ''}`;
  const card = (
    <div className="login-card">
      {!step && (
        <CredentialsForm
          f={f}
          dialog={dialog}
          busy={busy}
          error={error}
          onSubmit={() => run(() => api.authStart(f.username, f.password, f.advanced ? f.subdomain : '', f.advanced ? f.identityUrl : ''))}
          onClose={close}
          onProxy={() => setProxyOpen(true)}
        />
      )}
      {step?.kind === 'mechanisms' && <MechanismsStep key={key} step={step} {...stepProps} onSelect={(id) => run(() => api.authSelect(id))} />}
      {(step?.kind === 'answer' || step?.kind === 'password') && <AnswerStep key={key} step={step} {...stepProps} onAnswer={answer} />}
      {step?.kind === 'new_password' && <NewPasswordStep key={key} step={step} {...stepProps} onAnswer={answer} />}
      {step?.kind === 'waiting' && <WaitingStep key={key} step={step} {...stepProps} onAnswer={answer} />}
      {step?.kind === 'idp' && <IdpStep key={key} step={step} onBack={cancel} />}
    </div>
  );

  const proxyDialog = proxyOpen && (
    <ProxyDialog onClose={() => setProxyOpen(false)} onSaved={(n) => f.setProxy({ proxyMode: n.proxyMode, proxyUrl: n.proxyUrl })} />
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
