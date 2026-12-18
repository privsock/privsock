// Translations of the interface. The code uses text keys ("namespace.name"),
// translated by the catalogs <lang>.json (French is the reference language,
// kept in sync by scripts/i18n.py):
//
//   t('rdp.open_session')
//   t('app.cannot_connect_to', { name: c.name })
//
// The argument must be a string literal (no concatenation, no template
// literal) so that scripts/i18n.py can find it.
import de from './de.json';
import en from './en.json';
import es from './es.json';
import fr from './fr.json';
import it from './it.json';

export type Language = 'fr' | 'en' | 'de' | 'es' | 'it';

/** Languages offered in the settings, with their own name. */
export const LANGUAGES: { code: Language; label: string }[] = [
  { code: 'fr', label: 'Français' },
  { code: 'en', label: 'English' },
  { code: 'de', label: 'Deutsch' },
  { code: 'es', label: 'Español' },
  { code: 'it', label: 'Italiano' },
];

const catalogs: Record<string, Record<string, string>> = { fr, en, de, es, it };
const locales: Record<Language, string> = { fr: 'fr-FR', en: 'en-GB', de: 'de-DE', es: 'es-ES', it: 'it-IT' };

// English until the backend gives the language (its fallback too, see AGENTS.md).
let current: Language = 'en';

/** Selects the language (resolved by the Go side from the settings or the system). */
export function setLanguage(lang: string) {
  if (Object.hasOwn(locales, lang)) {
    current = lang as Language;
    document.documentElement.lang = lang;
  }
}

export const language = () => current;

/** BCP 47 tag for dates and numbers (Intl, toLocaleString). */
export const locale = () => locales[current];

/** Translates a text key (English, then the key itself, when missing); {name}
 *  placeholders are replaced by params. */
export function t(key: string, params?: Record<string, string | number>): string {
  const text = catalogs[current][key] || catalogs.en[key] || key;
  if (!params) return text;
  return text.replace(/\{(\w+)\}/g, (m, k: string) => (Object.hasOwn(params, k) ? String(params[k]) : m));
}
