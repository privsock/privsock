import { useEffect, useRef, useState } from 'react';
import type { Settings } from '../../api';

/** Fields of the credentials form, kept across the authentication steps. */
export function useLoginFields(settings: Settings | null, dialog: boolean) {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [subdomain, setSubdomain] = useState('');
  const [identityUrl, setIdentityUrl] = useState('');
  const [advanced, setAdvanced] = useState(false);
  const [proxy, setProxy] = useState<Pick<Settings, 'proxyMode' | 'proxyUrl'> | null>(null);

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

  return { username, setUsername, password, setPassword, subdomain, setSubdomain, identityUrl, setIdentityUrl, advanced, setAdvanced, proxy, setProxy };
}

export type LoginFields = ReturnType<typeof useLoginFields>;
