// Translations of the interface. French is the source language: texts are
// written in French in the code and are the keys of the catalogs
// (<lang>.json, kept in sync by scripts/i18n.py).
//
//   t('Ouvrir la session')
//   t('Connexion à « {name} » impossible', { name: c.name })
//
// The argument must be a string literal (no concatenation, no template
// literal) so that scripts/i18n.py can extract it.
import de from './de.json';
import en from './en.json';
import es from './es.json';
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

const catalogs: Record<string, Record<string, string>> = { en, de, es, it };
const locales: Record<Language, string> = { fr: 'fr-FR', en: 'en-GB', de: 'de-DE', es: 'es-ES', it: 'it-IT' };

let current: Language = 'fr';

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

/** Translates a French text; {name} placeholders are replaced by params. */
export function t(src: string, params?: Record<string, string | number>): string {
  const text = (current !== 'fr' && catalogs[current]?.[src]) || src;
  if (!params) return text;
  return text.replace(/\{(\w+)\}/g, (m, k: string) => (k in params ? String(params[k]) : m));
}
