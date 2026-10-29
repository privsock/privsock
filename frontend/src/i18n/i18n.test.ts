import { afterEach, describe, expect, it } from 'vitest';
import de from './de.json';
import en from './en.json';
import es from './es.json';
import it_ from './it.json';
import { language, LANGUAGES, locale, setLanguage, t } from './index';

const catalogs: Record<string, Record<string, string>> = { en, de, es, it: it_ };

afterEach(() => setLanguage('fr'));

describe('t', () => {
  it('returns the French source text by default', () => {
    expect(language()).toBe('fr');
    expect(t('Actualiser')).toBe('Actualiser');
  });

  it('translates into the selected language', () => {
    setLanguage('en');
    expect(t('Actualiser')).toBe('Refresh');
    setLanguage('de');
    expect(t('Actualiser')).toBe(de['Actualiser']);
  });

  it('falls back to the French key for texts missing from the catalog', () => {
    setLanguage('en');
    expect(t('Texte absent du catalogue')).toBe('Texte absent du catalogue');
    expect(t('Texte {n} absent', { n: 3 })).toBe('Texte 3 absent');
  });

  it('replaces {params} in the source and in translations, numbers included', () => {
    expect(t('~{count} lignes', { count: 12 })).toBe('~12 lignes');
    setLanguage('en');
    expect(t('~{count} lignes', { count: '1,200' })).toBe('~1,200 rows');
  });

  it('replaces every occurrence and leaves unknown placeholders as they are', () => {
    expect(t('{a} et {a} mais pas {b}', { a: 'x' })).toBe('x et x mais pas {b}');
    expect(t('{a} reste', {})).toBe('{a} reste');
    expect(t('sans paramètres {a}')).toBe('sans paramètres {a}');
  });

  it('does not interpret replacement patterns in parameter values', () => {
    expect(t('Valeur : {v}', { v: '$& $1 {v}' })).toBe('Valeur : $& $1 {v}');
  });
});

describe('setLanguage', () => {
  it('switches the language, the locale and the document language', () => {
    for (const { code } of LANGUAGES) {
      setLanguage(code);
      expect(language()).toBe(code);
      expect(document.documentElement.lang).toBe(code);
      expect(locale()).toMatch(new RegExp(`^${code}-[A-Z]{2}$`));
    }
  });

  it('ignores unsupported languages', () => {
    setLanguage('en');
    setLanguage('pt');
    expect(language()).toBe('en');
    setLanguage('');
    expect(language()).toBe('en');
    setLanguage('toString'); // not an own supported code
    expect(language()).toBe('en');
  });
});

describe('catalogs', () => {
  const placeholders = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
  const langs = Object.keys(catalogs);

  it('offer every language listed in the settings', () => {
    expect(LANGUAGES.map((l) => l.code).sort()).toEqual(['fr', ...langs].sort());
  });

  it('all have the same keys', () => {
    const ref = Object.keys(en).sort();
    for (const lang of langs) {
      const keys = Object.keys(catalogs[lang]).sort();
      expect(keys.filter((k) => !(k in en)), `${lang}: keys not in en`).toEqual([]);
      expect(ref.filter((k) => !(k in catalogs[lang])), `${lang}: keys missing`).toEqual([]);
    }
  });

  it('have no empty translation', () => {
    for (const lang of langs) {
      const empty = Object.entries(catalogs[lang]).filter(([, v]) => typeof v !== 'string' || !v.trim());
      expect(empty.map(([k]) => k), lang).toEqual([]);
    }
  });

  it('keep exactly the {param} placeholders of each key', () => {
    for (const lang of langs) {
      const bad = Object.entries(catalogs[lang])
        .filter(([k, v]) => placeholders(k).join() !== placeholders(v).join())
        .map(([k, v]) => `${k} => ${v}`);
      expect(bad, lang).toEqual([]);
    }
  });
});
