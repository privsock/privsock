import { useEffect, useRef, useState } from 'react';
import { api, errorMessage, Settings } from '../../api';
import { useLoad } from '../../db/useLoad';
import { t } from '../../i18n';
import { Modal } from '../Modal';
import { useToast } from '../Toasts';
import AboutSettings from './AboutSettings';
import DbSettings from './DbSettings';
import GeneralSettings from './GeneralSettings';
import RdpSettings, { KeyboardLayouts } from './RdpSettings';
import SshSettings from './SshSettings';
import PamSettings from './PamSettings';
import ProxySettings from './ProxySettings';

type Tab = 'general' | 'rdp' | 'ssh' | 'db' | 'pam' | 'proxy' | 'about';

export default function SettingsDialog({
  settings,
  version,
  rdpEmbedded,
  onClose,
  onSaved,
}: {
  settings: Settings;
  version: string;
  rdpEmbedded: boolean;
  onClose: () => void;
  onSaved: (s: Settings) => void;
}) {
  // The settings as they were when the dialog opened: what differs from them was edited here.
  const opened = useRef(settings).current;
  const [s, setS] = useState<Settings>(opened);
  const [tab, setTab] = useState<Tab>('general');
  const [detect, setDetect] = useState<{ ok: boolean; text: string } | null>(null);
  const [kbd, setKbd] = useState<KeyboardLayouts>({ layouts: [], detected: 0 });
  const [saving, setSaving] = useState(false);
  const set = <K extends keyof Settings>(k: K, v: Settings[K]) => setS((prev) => ({ ...prev, [k]: v }));
  const toast = useToast();

  useLoad(() => api.keyboardInfo(), [], setKbd, () => {});

  const alive = useRef(true);
  useEffect(() => {
    alive.current = true;
    runDetect(opened.freerdpPath);
    return () => {
      alive.current = false;
    };
  }, []);

  // Only the latest detection is shown, while the dialog is open.
  const detectGen = useRef(0);
  const runDetect = async (path: string) => {
    const g = ++detectGen.current;
    let r: { ok: boolean; text: string };
    try {
      r = { ok: true, text: await api.detectFreeRDP(path) };
    } catch (e) {
      r = { ok: false, text: errorMessage(e) };
    }
    if (alive.current && g === detectGen.current) setDetect(r);
  };

  const save = async () => {
    if (saving) return;
    setSaving(true);
    try {
      // The fields edited here, over the settings as saved now: a choice made
      // elsewhere meanwhile ("Don't ask again", the tray notice) is kept.
      const next = { ...(await api.settings()) };
      for (const k of Object.keys(s) as (keyof Settings)[]) {
        if (JSON.stringify(s[k]) !== JSON.stringify(opened[k])) (next as Record<keyof Settings, unknown>)[k] = s[k];
      }
      await api.saveSettings(next);
      onSaved(next);
    } catch (e) {
      toast('error', t('common.settings'), errorMessage(e));
      if (alive.current) setSaving(false);
    }
  };

  const reset = async () => {
    let d: Settings;
    try {
      d = await api.defaultSettings();
    } catch (e) {
      toast('error', t('dialogs.defaults'), errorMessage(e));
      return;
    }
    // Custom terminal themes and default networks are user content, the proxy is what the network needs: kept (only the theme selection is reset).
    setS((cur) => ({
      ...d,
      lastUsername: cur.lastUsername,
      tenantSubdomain: cur.tenantSubdomain,
      identityUrl: cur.identityUrl,
      terminalThemes: cur.terminalThemes,
      defaultNetworks: cur.defaultNetworks,
      proxyMode: cur.proxyMode,
      proxyUrl: cur.proxyUrl,
      proxyBypass: cur.proxyBypass,
    }));
  };

  const tabs: [Tab, string][] = [
    ['general', t('common.general')],
    ['rdp', t('dialogs.tab_rdp')],
    ['ssh', t('dialogs.ssh_terminal')],
    ['db', t('common.databases')],
    ['pam', t('network.settings_tab')],
    ['proxy', t('proxy.settings_tab')],
    ['about', t('dialogs.about')],
  ];
  const props = { s, set, setS };

  return (
    <Modal
      size="lg"
      title={t('common.settings')}
      onClose={onClose}
      footer={
        <>
          <button className="btn ghost" onClick={reset}>{t('dialogs.defaults')}</button>
          <span className="spacer" />
          <button className="btn" onClick={onClose}>{t('common.cancel')}</button>
          <button className="btn primary" onClick={save} disabled={saving}>{t('dialogs.save')}</button>
        </>
      }
    >
      <div className="settings">
        <nav className="settings-nav" role="tablist" aria-orientation="vertical">
          {tabs.map(([k, l]) => (
            <button key={k} role="tab" aria-selected={tab === k} className={tab === k ? 'on' : ''} onClick={() => setTab(k)}>
              {l}
            </button>
          ))}
        </nav>
        <div className="settings-body" role="tabpanel">
          {tab === 'general' && <GeneralSettings {...props} />}
          {tab === 'rdp' && <RdpSettings {...props} rdpEmbedded={rdpEmbedded} detect={detect} runDetect={runDetect} kbd={kbd} />}
          {tab === 'db' && <DbSettings {...props} />}
          {tab === 'pam' && <PamSettings {...props} />}
          {tab === 'proxy' && <ProxySettings {...props} />}
          {tab === 'ssh' && <SshSettings {...props} />}
          {tab === 'about' && <AboutSettings version={version} />}
        </div>
      </div>
    </Modal>
  );
}
