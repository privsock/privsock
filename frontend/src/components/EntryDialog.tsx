// Editor of a local entry (a known target missing from the portal).
import { useState } from 'react';
import { api, Entry, TenantInfo } from '../api';
import { t } from '../i18n';
import { PROTOCOLS } from '../protocols';
import { FormModal, useSubmit } from './FormModal';
import { defaultPort } from './icons';
import { Segmented } from './Segmented';
import { tenantLabel } from './tenants';

const ENTRY_PROTOCOLS = (Object.keys(PROTOCOLS) as Entry['protocol'][]).filter((p) => PROTOCOLS[p].entry);

export default function EntryDialog({ entry, folders, tenants, onClose, onSaved }: { entry: Entry; folders: string[]; tenants: TenantInfo[]; onClose: () => void; onSaved: (e: Entry) => void }) {
  const [e, setE] = useState<Entry>(entry);
  const set = <K extends keyof Entry>(k: K, v: Entry[K]) => setE({ ...e, [k]: v });
  // Enter in a field submits; a second submission waits for the first (no duplicate entry).
  const { submit, busy, error } = useSubmit(async () => onSaved(await api.saveEntry(e)));

  return (
    <FormModal title={entry.id ? t('dialogs.edit_entry') : t('dialogs.new_entry')} onClose={onClose} onSubmit={submit} submitLabel={t('dialogs.save')} busy={busy} submitOnEnter>
      <Segmented
        big
        value={e.protocol}
        onChange={(p) => set('protocol', p)}
        options={ENTRY_PROTOCOLS.map((p) => {
          const Glyph = PROTOCOLS[p].glyph;
          return { value: p, icon: <Glyph size={16} />, label: PROTOCOLS[p].name };
        })}
      />
      <div className="form-grid">
        <label className="field span2">
          <span>{t('common.name')}</span>
          <input autoFocus value={e.name} onChange={(x) => set('name', x.target.value)} placeholder={t('dialogs.file_server')} />
        </label>
        <label className="field">
          <span>{t('dialogs.target_address')}</span>
          <input value={e.address} onChange={(x) => set('address', x.target.value)} placeholder={t('dialogs.srv01_corp_local_or')} spellCheck={false} />
        </label>
        <label className="field">
          <span>{t('common.port')}</span>
          <input type="number" value={e.port || ''} onChange={(x) => set('port', parseInt(x.target.value) || 0)} placeholder={String(defaultPort(e.protocol))} />
        </label>
        <label className="field">
          <span>{t('common.target_account')} <em className="muted">{t('dialogs.empty_zsp')}</em></span>
          <input value={e.targetUser} onChange={(x) => set('targetUser', x.target.value)} spellCheck={false} />
        </label>
        <label className="field">
          <span>{t('common.domain')}</span>
          <input value={e.domain} onChange={(x) => set('domain', x.target.value)} spellCheck={false} />
        </label>
        <label className="field">
          <span>{t('dialogs.pam_network_name')}</span>
          <input value={e.networkName} onChange={(x) => set('networkName', x.target.value)} spellCheck={false} />
        </label>
        {e.protocol === 'oracle' && (
          <label className="field">
            <span>{t('dialogs.oracle_service')}</span>
            <input value={e.service || ''} onChange={(x) => set('service', x.target.value)} placeholder="FREEPDB1" spellCheck={false} />
          </label>
        )}
        {(tenants.length > 1 || e.tenant) && (
          <label className="field">
            <span>{t('dialogs.pam_tenant')}</span>
            <select value={e.tenant || ''} onChange={(x) => set('tenant', x.target.value)}>
              <option value="">{t('dialogs.tenant_automatic')}</option>
              {tenants.map((x) => <option key={x.key} value={x.key}>{tenantLabel(x)}</option>)}
              {e.tenant && !tenants.some((x) => x.key === e.tenant) && <option value={e.tenant}>{e.tenant}</option>}
            </select>
          </label>
        )}
        <label className="field">
          <span>{t('dialogs.folder')} <em className="muted">{t('dialogs.e_g_prod_linux')}</em></span>
          <input list="folders" value={e.folder} onChange={(x) => set('folder', x.target.value)} />
          <datalist id="folders">{folders.map((f) => <option key={f} value={f} />)}</datalist>
        </label>
        <label className="field span2">
          <span>{t('common.description')}</span>
          <textarea rows={3} value={e.description} onChange={(x) => set('description', x.target.value)} />
        </label>
      </div>
      {error && <div className="alert error">{error}</div>}
    </FormModal>
  );
}
