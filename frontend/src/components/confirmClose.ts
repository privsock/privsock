// Confirmation before closing (or disconnecting) a connected session, with
// "Don't ask again" (Settings → General turns it back on).
import { api, Settings } from '../api';
import { t } from '../i18n';
import type { Ask } from './Ask';

/**
 * Asks before closing a connected session, unless turned off in the
 * settings; the checkbox turns it off (saved, every window told).
 */
export async function confirmCloseSession(ask: Ask, settings: Pick<Settings, 'confirmCloseSession'> | null, name: string): Promise<boolean> {
  if (settings && !settings.confirmCloseSession) return true;
  const r = await ask.confirmWithCheckbox({
    title: t('app.close_session'),
    message: t('app.close_session_message', { name }),
    confirmLabel: t('common.close'),
    danger: true,
    checkbox: t('app.dont_ask_again'),
  });
  if (r.ok && r.checked) await api.setConfirmCloseSession(false).catch(() => {});
  return r.ok;
}
