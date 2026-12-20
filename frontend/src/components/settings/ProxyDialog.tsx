import { useState } from 'react';
import { api, errorMessage, Settings } from '../../api';
import { useLoad } from '../../db/useLoad';
import { t } from '../../i18n';
import { Modal } from '../Modal';
import { useToast } from '../Toasts';
import { SettingsTabProps } from './common';
import ProxySettings from './ProxySettings';

/**
 * The proxy settings alone, in a dialog: from the login page, since signing in
 * already goes through the proxy.
 */
export function ProxyDialog({ onClose, onSaved }: { onClose: () => void; onSaved?: (s: Settings) => void }) {
  const [s, setS] = useState<Settings | null>(null);
  const [saving, setSaving] = useState(false);
  const toast = useToast();

  useLoad(() => api.settings(), [], setS, (e) => toast('error', t('proxy.title'), errorMessage(e)));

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
