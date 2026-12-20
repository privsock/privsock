// State and settings of the main window: read at start (with Retry), kept
// up to date by the backend's events.
import { useCallback, useEffect, useRef, useState } from 'react';
import { api, AppState, errorMessage, Settings, TenantInfo } from '../api';
import { setLanguage, t } from '../i18n';

export function useBootstrap() {
  const [state, setStateRaw] = useState<AppState | null>(null);
  const [settings, setSettings] = useState<Settings | null>(null);
  const [bootError, setBootError] = useState('');
  // Latest values, for callbacks that outlive a render (tray, connections).
  const stateRef = useRef<AppState | null>(null);
  stateRef.current = state;
  const settingsRef = useRef<Settings | null>(null);
  settingsRef.current = settings;

  /** A new state from the backend: its language applies before the texts are translated again. */
  const setState = useCallback((st: AppState) => {
    setLanguage(st.language);
    setStateRaw(st);
  }, []);
  /** Asks the backend for the state again. */
  const reloadState = useCallback(async () => setState(await api.state()), [setState]);

  const bootstrap = useCallback(() => {
    setBootError('');
    Promise.all([api.settings(), api.state()])
      .then(([s, st]) => {
        setSettings(s);
        setState(st);
      })
      .catch((e) => setBootError(errorMessage(e) || t('app.startup_failed')));
  }, [setState]);
  useEffect(bootstrap, [bootstrap]);

  useEffect(() => {
    document.documentElement.dataset.theme = settings?.theme || 'dark';
  }, [settings?.theme]);

  useEffect(() => {
    const offs = [
      // Settings changed outside the settings dialog (background notice).
      api.on('settings:changed', () => api.settings().then(setSettings).catch(() => {})),
      // Token refreshed by the platform SDK (or signed out): new expiries.
      api.on('auth:tenants', (tenants: TenantInfo[]) => {
        setStateRaw((st) => (st && st.loggedIn && tenants.length ? { ...st, tenants, expiresAt: tenants[0].expiresAt } : st));
      }),
    ];
    return () => offs.forEach((off) => off());
  }, []);

  // Tenant a connection opens through: its own, or the only one signed in.
  const tenantOf = useCallback(
    (c: { tenant: string }) => c.tenant || (stateRef.current?.tenants.length === 1 ? stateRef.current.tenants[0].key : ''),
    [],
  );

  return { state, setState, reloadState, settings, setSettings, settingsRef, stateRef, bootError, bootstrap, tenantOf };
}
