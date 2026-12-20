import { useState } from 'react';
import { api } from '../../api';
import type { TenantInfo } from '../../api';
import { useLoad } from '../../db/useLoad';
import { t } from '../../i18n';
import { tenantLabel } from '../tenants';
import { NetworkField } from '../NetworkDialog';
import { SettingsTabProps } from './common';

/** Settings → PAM networks: default network of each signed-in tenant (local only). */
export default function PamSettings({ s, set }: SettingsTabProps) {
  const [tenants, setTenants] = useState<TenantInfo[] | null>(null);
  useLoad(
    () => api.state(),
    [],
    (st) => setTenants(st.tenants),
    () => setTenants([]),
  );

  const defaults = s.defaultNetworks ?? {};
  const setDefault = (tenant: string, network: string) => {
    const next = { ...defaults };
    if (network) next[tenant] = network;
    else delete next[tenant];
    set('defaultNetworks', next);
  };

  return (
    <>
      <h4>{t('network.default_networks')}</h4>
      <p className="hint">{t('network.default_networks_hint')}</p>
      {tenants?.length === 0 && <p className="muted">{t('network.no_tenant')}</p>}
      {tenants?.map((x) => (
        <NetworkField key={x.key} tenant={x.key} label={tenantLabel(x)} value={defaults[x.key] ?? ''} onChange={(v) => setDefault(x.key, v)} />
      ))}
    </>
  );
}
