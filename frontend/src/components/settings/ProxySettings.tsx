import { useEffect, useRef, useState } from 'react';
import { CheckCircle2, Loader2, XCircle } from 'lucide-react';
import { api, errorMessage, ProxyCheck, ProxyMode, Settings } from '../../api';
import { t } from '../../i18n';
import { Modal } from '../Modal';
import { useToast } from '../Toasts';
import { SettingsTabProps } from './common';

/** What decided the route of a proxy test, as shown to the user. */
function sourceLabel(source: ProxyCheck['source']): string {
  switch (source) {
    case 'manual':
      return t('proxy.source_manual');
    case 'system':
      return t('proxy.source_system');
    case 'pac':
      return t('proxy.source_pac');
    case 'environment':
      return t('proxy.source_environment');
    case 'bypass':
      return t('proxy.source_bypass');
    case 'local':
      return t('proxy.source_local');
    default:
      return t('proxy.source_none');
  }
}

/** One-line summary of the proxy settings (login page). */
export function proxySummary(s: Pick<Settings, 'proxyMode' | 'proxyUrl'>): string {
  if (s.proxyMode === 'manual') return t('proxy.summary_manual', { url: s.proxyUrl });
  if (s.proxyMode === 'none') return t('proxy.summary_none');
  return t('proxy.summary_system');
}

/** Settings → Proxy: the network proxy of every connection, and a test of the edited (unsaved) values. */
export default function ProxySettings({ s, set }: SettingsTabProps) {
  const mode: ProxyMode = s.proxyMode || 'system';
  const [target, setTarget] = useState('');
  const [placeholder, setPlaceholder] = useState('');
  const [testing, setTesting] = useState(false);
  const [result, setResult] = useState<ProxyCheck | { error: string } | null>(null);

  useEffect(() => {
    let alive = true;
    api
      .proxyTarget()
      .then((h) => alive && setPlaceholder(h))
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, []);

  // A result describes the values it was run with: a test still running
  // when they change is ignored (generation of the request).
  const gen = useRef(0);
  useEffect(() => {
    gen.current += 1;
    setResult(null);
    setTesting(false);
  }, [mode, s.proxyUrl, s.proxyBypass]);

  const test = async () => {
    const g = ++gen.current;
    setTesting(true);
    setResult(null);
    let r: ProxyCheck | { error: string };
    try {
      r = await api.checkProxy(mode, s.proxyUrl || '', s.proxyBypass || '', target);
    } catch (e) {
      r = { error: errorMessage(e) };
    }
    if (g !== gen.current) return;
    setResult(r);
    setTesting(false);
  };

  const modes: [ProxyMode, string][] = [
    ['system', t('proxy.mode_system')],
    ['manual', t('proxy.mode_manual')],
    ['none', t('proxy.mode_none')],
  ];

  return (
    <>
      <h4>{t('proxy.title')}</h4>
      <div className="field">
        <span>{t('proxy.mode')}</span>
        <div className="segmented">
          {modes.map(([m, label]) => (
            <button key={m} className={mode === m ? 'on' : ''} onClick={() => set('proxyMode', m)}>
              {label}
            </button>
          ))}
        </div>
      </div>
      {mode === 'system' && <p className="hint">{t('proxy.system_hint')}</p>}
      {mode === 'none' && <p className="hint">{t('proxy.none_hint')}</p>}
      {mode === 'manual' && (
        <>
          <label className="field">
            <span>{t('proxy.url')}</span>
            <input
              className="mono"
              value={s.proxyUrl || ''}
              onChange={(e) => set('proxyUrl', e.target.value)}
              placeholder="http://proxy.example:3128"
              spellCheck={false}
            />
          </label>
          <p className="hint">{t('proxy.url_hint')}</p>
          <label className="field">
            <span>{t('proxy.bypass')}</span>
            <input
              className="mono"
              value={s.proxyBypass || ''}
              onChange={(e) => set('proxyBypass', e.target.value)}
              placeholder="*.corp.example, 10.0.0.0/8"
              spellCheck={false}
            />
          </label>
          <p className="hint">{t('proxy.bypass_hint')}</p>
        </>
      )}
      <p className="hint">{t('proxy.ports_hint')}</p>

      <h4>{t('proxy.test')}</h4>
      <div className="proxy-test">
        <label className="field">
          <span>{t('proxy.test_target')}</span>
          <input
            className="mono"
            value={target}
            onChange={(e) => setTarget(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && !testing && test()}
            placeholder={placeholder || 'acme.example.cloud'}
            spellCheck={false}
          />
        </label>
        <button className="btn" onClick={test} disabled={testing}>
          {testing && <Loader2 className="spin" size={14} />}
          {t('proxy.test_button')}
        </button>
      </div>
      <p className="hint">{t('proxy.test_hint')}</p>
      {result && 'error' in result && !('ok' in result) && <div className="alert error">{result.error}</div>}
      {result && 'ok' in result && (
        <div className={`alert ${result.ok ? 'success' : 'error'}`} role="status">
          <div className="proxy-result-title">
            {result.ok ? <CheckCircle2 size={14} aria-hidden="true" /> : <XCircle size={14} aria-hidden="true" />}
            {result.ok
              ? result.proxy
                ? t('proxy.test_ok_proxy', { target: result.target, proxy: result.proxy, ms: result.millis })
                : t('proxy.test_ok_direct', { target: result.target, ms: result.millis })
              : result.error}
          </div>
          <div className="muted">
            {t('proxy.route', { route: result.proxy || t('proxy.direct'), source: sourceLabel(result.source) })}
          </div>
        </div>
      )}
    </>
  );
}

/**
 * The proxy settings alone, in a dialog: from the login page, since signing in
 * already goes through the proxy.
 */
export function ProxyDialog({ onClose, onSaved }: { onClose: () => void; onSaved?: (s: Settings) => void }) {
  const [s, setS] = useState<Settings | null>(null);
  const [saving, setSaving] = useState(false);
  const toast = useToast();

  useEffect(() => {
    let alive = true;
    api
      .settings()
      .then((x) => alive && setS(x))
      .catch((e) => toast('error', t('proxy.title'), errorMessage(e)));
    return () => {
      alive = false;
    };
  }, []);

  const set = <K extends keyof Settings>(k: K, v: Settings[K]) => setS((prev) => (prev ? { ...prev, [k]: v } : prev));

  const save = async () => {
    if (!s || saving) return;
    setSaving(true);
    try {
      // Only the proxy fields, on the settings as saved now.
      const cur = await api.settings();
      const next = { ...cur, proxyMode: s.proxyMode, proxyUrl: s.proxyUrl, proxyBypass: s.proxyBypass };
      await api.saveSettings(next);
      onSaved?.(next);
      onClose();
    } catch (e) {
      toast('error', t('proxy.title'), errorMessage(e));
      setSaving(false);
    }
  };

  return (
    <Modal
      size="md"
      title={t('proxy.title')}
      onClose={onClose}
      footer={
        <>
          <span className="spacer" />
          <button className="btn" onClick={onClose}>{t('common.cancel')}</button>
          <button className="btn primary" onClick={save} disabled={!s || saving}>{t('dialogs.save')}</button>
        </>
      }
    >
      {s && (
        <div className="settings-body">
          <ProxySettings s={s} set={set} setS={setS as SettingsTabProps['setS']} />
        </div>
      )}
    </Modal>
  );
}
