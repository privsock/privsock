import { useEffect, useState } from 'react';
import { api, Settings } from '../api';

/**
 * Settings of a detached window (remote desktop, terminal, database): read
 * once, then again on each settings:changed (every settings change, made in
 * any window); the window follows the theme. null until read.
 */
export function useWindowSettings(): Settings | null {
  const [settings, setSettings] = useState<Settings | null>(null);
  useEffect(() => {
    const load = () => api.settings().then(setSettings).catch(() => {});
    load();
    return api.on('settings:changed', load);
  }, []);
  useEffect(() => {
    document.documentElement.dataset.theme = settings?.theme || 'dark';
  }, [settings?.theme]);
  return settings;
}
