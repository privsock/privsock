// Rendering helpers for the component tests: the providers of the main window
// (toasts, Ask), the language and the platform the texts and shortcut labels
// follow, and text matchers built from translated texts.
//
//   import { renderUI, eachLanguage, tr } from '../test/render';
//   eachLanguage(['fr', 'en'], () => {
//     it('signs in', async () => {
//       const { user } = renderUI(<Login … />);
//       await user.click(screen.getByRole('button', { name: tr('login.sign_in_2') }));
//     });
//   });
import type { ReactElement, ReactNode } from 'react';
import { render, type RenderOptions } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe } from 'vitest';
import { AskProvider } from '../components/Ask';
import { notices } from '../components/notifications';
import { ToastProvider } from '../components/Toasts';
import { language, setLanguage, t, type Language } from '../i18n';
import { isMacPlatform, setPlatform } from '../shortcuts';

export type Platform = 'darwin' | 'windows' | 'linux';

/** The providers main.tsx puts around every window. */
export function Providers({ children }: { children: ReactNode }) {
  return (
    <ToastProvider>
      <AskProvider>{children}</AskProvider>
    </ToastProvider>
  );
}

export interface UIOptions extends Omit<RenderOptions, 'wrapper'> {
  /** Language of the texts for this render (restored by eachLanguage / afterEach of the file). */
  lang?: Language;
  /** Platform of the shortcut labels and modifiers. */
  platform?: Platform;
}

/**
 * Renders inside the application's providers, with a user-event instance
 * (`user`) that does not wait between events (works with fake timers too
 * when the test passes `advanceTimers` itself through `userEvent.setup`).
 */
export function renderUI(ui: ReactElement, { lang, platform, ...opts }: UIOptions = {}) {
  if (lang) setLanguage(lang);
  if (platform) setPlatform(platform);
  const user = userEvent.setup({ delay: null });
  return { user, ...render(ui, { wrapper: Providers, ...opts }) };
}

/** Clears the notifications history shared by the toasts of a test file. */
export const resetNotices = () => notices.clear();

/**
 * Runs the suite once per language (describe "in fr", "in en"…), the
 * language set before each test and English restored after.
 */
export function eachLanguage(langs: Language[], suite: (lang: Language) => void) {
  for (const lang of langs) {
    describe(`in ${lang}`, () => {
      let before: Language = 'en';
      beforeEach(() => {
        before = language();
        setLanguage(lang);
      });
      afterEach(() => setLanguage(before));
      suite(lang);
    });
  }
}

/** Runs the suite once per platform (macOS / Windows shortcut labels and modifiers). */
export function eachPlatform(platforms: Platform[], suite: (platform: Platform) => void) {
  for (const platform of platforms) {
    describe(`on ${platform}`, () => {
      let wasMac = false;
      beforeEach(() => {
        wasMac = isMacPlatform();
        setPlatform(platform);
      });
      afterEach(() => setPlatform(wasMac ? 'darwin' : 'linux'));
      suite(platform);
    });
  }
}

/** The platform's command modifier for user-event key descriptors ("{Meta>}" / "{Control>}"). */
export const modKey = () => (isMacPlatform() ? 'Meta' : 'Control');

export const escapeRegExp = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

/**
 * A regular expression matching a text literally (parentheses, dots, "?"…
 * escaped), anywhere in the name or text unless `whole`; every blank of the
 * text matches any blanks (the French no-break spaces included: the page
 * collapses them to spaces, the catalogs keep them).
 */
export function textRe(text: string, { whole = false, flags = '' }: { whole?: boolean; flags?: string } = {}) {
  const body = escapeRegExp(text.trim()).replace(/\s+/g, '\\s+');
  return new RegExp(whole ? `^\\s*${body}\\s*$` : body, flags);
}

/** textRe of a translated text: tr('common.retry'), tr('app.sign_out_of_tenant', { tenant }). */
export const tr = (key: string, params?: Record<string, string | number>, opts?: { whole?: boolean; flags?: string }) => textRe(t(key, params), opts);
