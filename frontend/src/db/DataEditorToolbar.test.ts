import { describe, expect, it } from 'vitest';
import { pagingInfo } from './DataEditorToolbar';

describe('pagingInfo', () => {
  it('pages through a counted table', () => {
    expect(pagingInfo({ offset: 0, limit: 100 }, 250, 100)).toEqual({ hasNext: true, lastOffset: 200, from: 1, to: 100 });
    expect(pagingInfo({ offset: 200, limit: 100 }, 250, 50)).toEqual({ hasNext: false, lastOffset: 200, from: 201, to: 250 });
    expect(pagingInfo({ offset: 0, limit: 100 }, 100, 100).lastOffset).toBe(0);
    expect(pagingInfo({ offset: 0, limit: 100 }, 0, 0)).toEqual({ hasNext: false, lastOffset: 0, from: 1, to: 0 });
  });

  it('guesses a next page from a full page when the rows are not counted', () => {
    expect(pagingInfo({ offset: 0, limit: 100 }, -1, 100)).toMatchObject({ hasNext: true, lastOffset: 0 });
    expect(pagingInfo({ offset: 100, limit: 100 }, -1, 40)).toMatchObject({ hasNext: false, from: 101, to: 140 });
  });
});
