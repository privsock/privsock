// Formatting of the file panes and the transfer queue.
import { locale, t } from '../i18n';

/** Last element of a local or remote path. */
export function baseName(p: string): string {
  const parts = p.split(/[\\/]/).filter(Boolean);
  return parts[parts.length - 1] || p;
}

export function formatSize(n: number): string {
  if (n < 1024) return `${n.toLocaleString(locale())} ${t('common.b')}`;
  const units = [t('common.kb'), t('common.mb'), t('common.gb'), t('common.tb')];
  let v = n / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  const digits = v < 10 ? 1 : 0;
  return `${v.toLocaleString(locale(), { minimumFractionDigits: digits, maximumFractionDigits: digits })} ${units[i]}`;
}

export function formatDate(ms: number): string {
  if (!ms) return '';
  return new Date(ms).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' });
}
