import { cleanup, render, screen } from '@testing-library/react';
import { createRef } from 'react';
import { afterEach, describe, expect, it } from 'vitest';
import { t } from '../i18n';
import { setPlatform } from '../shortcuts';
import { SearchBox } from './Sidebar';

afterEach(() => {
  cleanup();
  setPlatform('darwin');
});

describe('SearchBox', () => {
  it('names the field in words and gives its shortcut to assistive technologies', () => {
    for (const [os, keys] of [
      ['darwin', 'Meta+F'],
      ['windows', 'Control+F'],
    ]) {
      setPlatform(os);
      render(<SearchBox inputRef={createRef()} query="" onQuery={() => {}} view="all" onView={() => {}} />);
      const field = screen.getByRole('textbox', { name: t('app.search') });
      expect(field.getAttribute('aria-keyshortcuts')).toBe(keys);
      // No key symbol in the accessible name.
      expect(field.getAttribute('aria-label')).not.toMatch(/[⌘⌥⇧⌃]/);
      cleanup();
    }
  });
});
