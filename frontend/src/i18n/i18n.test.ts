import { afterEach, describe, expect, it } from 'vitest';
import de from './de.json';
import en from './en.json';
import es from './es.json';
import fr from './fr.json';
import it_ from './it.json';
import { language, LANGUAGES, locale, setLanguage, t } from './index';

const catalogs: Record<string, Record<string, string>> = { fr, en, de, es, it: it_ };

afterEach(() => setLanguage('fr'));

describe('t', () => {
  it('falls back to English until the backend gives the language', () => {
    expect(language()).toBe('en');
    expect(t('common.refresh')).toBe('Refresh');
    setLanguage('fr');
    expect(t('common.refresh')).toBe('Actualiser');
  });

  it('translates into the selected language', () => {
    setLanguage('en');
    expect(t('common.refresh')).toBe('Refresh');
    setLanguage('de');
    expect(t('common.refresh')).toBe(de['common.refresh']);
  });

  it('falls back to English, then to the key itself', () => {
    const saved = { ...de };
    try {
      delete (de as Record<string, string>)['common.refresh'];
      setLanguage('de');
      expect(t('common.refresh')).toBe('Refresh');
    } finally {
      Object.assign(de, saved);
    }
    expect(t('test.absent')).toBe('test.absent');
    expect(t('test.absent {n}', { n: 3 })).toBe('test.absent 3');
  });

  it('replaces {params} in translations, numbers included', () => {
    expect(t('db.rows_2', { count: 12 })).toBe('~12 lignes');
    setLanguage('en');
    expect(t('db.rows_2', { count: '1,200' })).toBe('~1,200 rows');
  });

  it('replaces every occurrence and leaves unknown placeholders as they are', () => {
    expect(t('{a} et {a} mais pas {b}', { a: 'x' })).toBe('x et x mais pas {b}');
    expect(t('{a} reste', {})).toBe('{a} reste');
    expect(t('{toString} reste', {})).toBe('{toString} reste');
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
    expect(LANGUAGES.map((l) => l.code).sort()).toEqual([...langs].sort());
  });

  it('use "namespace.name" keys', () => {
    expect(Object.keys(fr).filter((k) => !/^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$/.test(k))).toEqual([]);
  });

  it('all have the same keys', () => {
    const ref = Object.keys(fr).sort();
    for (const lang of langs) {
      const keys = Object.keys(catalogs[lang]).sort();
      expect(keys.filter((k) => !(k in fr)), `${lang}: keys not in fr`).toEqual([]);
      expect(ref.filter((k) => !(k in catalogs[lang])), `${lang}: keys missing`).toEqual([]);
    }
  });

  it('have no empty translation', () => {
    for (const lang of langs) {
      const empty = Object.entries(catalogs[lang]).filter(([, v]) => typeof v !== 'string' || !v.trim());
      expect(empty.map(([k]) => k), lang).toEqual([]);
    }
  });

  it('keep exactly the {param} placeholders of the French text', () => {
    for (const lang of langs) {
      const bad = Object.entries(catalogs[lang])
        .filter(([k, v]) => placeholders(fr[k as keyof typeof fr] ?? '').join() !== placeholders(v).join())
        .map(([k, v]) => `${k} => ${v}`);
      expect(bad, lang).toEqual([]);
    }
  });
});
