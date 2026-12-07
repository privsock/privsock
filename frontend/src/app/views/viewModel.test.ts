import { describe, expect, it } from 'vitest';
import type { Connection, CustomView } from '../../api';
import {
  addItem,
  addSection,
  canMoveItem,
  dropItem,
  dropSection,
  duplicateView,
  emptyView,
  findItem,
  hasHeader,
  missingItems,
  missingLabel,
  moveItem,
  moveItemTo,
  moveSection,
  removeItem,
  removeMissing,
  removeSection,
  renameSection,
  sectionRowId,
  toggleSection,
  viewRows,
} from './viewModel';

// "" (a, b, c) ; DB (d, e) ; Empty ()
const view = (): CustomView => ({
  id: 'v',
  name: 'Prod',
  sections: [
    { id: 's1', name: '', collapsed: false, items: ['a', 'b', 'c'] },
    { id: 's2', name: 'DB', collapsed: false, items: ['d', 'e'] },
    { id: 's3', name: 'Empty', collapsed: true, items: [] },
  ],
});

const layout = (v: CustomView) => v.sections.map((s) => `${s.id}:${s.items.join(',')}`).join(' ');

const conn = (id: string, name: string): Connection =>
  ({ id, name, source: 'pam', protocol: 'ssh', address: `${name}.corp`, targetUser: '', domain: '', platformId: '', networkName: '', folder: '' }) as Connection;

describe('moving connections', () => {
  it('moves up and down inside a section', () => {
    expect(layout(moveItem(view(), 'b', -1))).toBe('s1:b,a,c s2:d,e s3:');
    expect(layout(moveItem(view(), 'b', 1))).toBe('s1:a,c,b s2:d,e s3:');
    expect(layout(moveItem(view(), 'd', 1))).toBe('s1:a,b,c s2:e,d s3:');
  });

  it('crosses section boundaries', () => {
    // Last of a section, down: first of the next one.
    expect(layout(moveItem(view(), 'c', 1))).toBe('s1:a,b s2:c,d,e s3:');
    // First of a section, up: last of the previous one.
    expect(layout(moveItem(view(), 'd', -1))).toBe('s1:a,b,c,d s2:e s3:');
    // Into a collapsed section: it opens.
    const v = moveItem(view(), 'e', 1);
    expect(layout(v)).toBe('s1:a,b,c s2:d s3:e');
    expect(v.sections[2].collapsed).toBe(false);
  });

  it('leaves the view unchanged at the ends', () => {
    const v = view();
    expect(moveItem(v, 'a', -1)).toBe(v);
    expect(moveItem(v, 'unknown', 1)).toBe(v);
    expect(canMoveItem(v, 'a', -1)).toBe(false);
    expect(canMoveItem(v, 'a', 1)).toBe(true);
    const last = moveItem(v, 'e', 1);
    expect(moveItem(last, 'e', 1)).toBe(last);
    expect(canMoveItem(last, 'e', 1)).toBe(false);
  });

  it('moves to a position of any section', () => {
    expect(layout(moveItemTo(view(), 'a', 's2', 1))).toBe('s1:b,c s2:d,a,e s3:');
    expect(layout(moveItemTo(view(), 'a', 's2', 99))).toBe('s1:b,c s2:d,e,a s3:');
    expect(layout(moveItemTo(view(), 'a', 's1', 2))).toBe('s1:b,c,a s2:d,e s3:');
    const v = view();
    expect(moveItemTo(v, 'a', 's1', 0)).toBe(v);
    expect(moveItemTo(v, 'a', 'nope', 0)).toBe(v);
    // An unknown connection is added.
    expect(layout(moveItemTo(v, 'z', 's2', 0))).toBe('s1:a,b,c s2:z,d,e s3:');
  });

  it('drops before a connection or at the end of a section', () => {
    expect(layout(dropItem(view(), 'a', 's1', 'c'))).toBe('s1:b,a,c s2:d,e s3:');
    expect(layout(dropItem(view(), 'c', 's1', 'a'))).toBe('s1:c,a,b s2:d,e s3:');
    expect(layout(dropItem(view(), 'a', 's1'))).toBe('s1:b,c,a s2:d,e s3:');
    expect(layout(dropItem(view(), 'b', 's2', 'e'))).toBe('s1:a,c s2:d,b,e s3:');
    expect(layout(dropItem(view(), 'b', 's3'))).toBe('s1:a,c s2:d,e s3:b');
    const v = view();
    expect(dropItem(v, 'a', 's1', 'a')).toBe(v);
    expect(dropItem(v, 'a', 's1', 'b')).toBe(v);
  });

  it('removes and adds connections', () => {
    expect(layout(removeItem(view(), 'd'))).toBe('s1:a,b,c s2:e s3:');
    const v = view();
    expect(removeItem(v, 'zz')).toBe(v);
    expect(addItem(v, 'a')).toBe(v);
    expect(layout(addItem(v, 'z'))).toBe('s1:a,b,c,z s2:d,e s3:');
    expect(layout(addItem(v, 'z', 's2'))).toBe('s1:a,b,c s2:d,e,z s3:');
    // A view without sections gets one.
    expect(addItem({ ...v, sections: [] }, 'z').sections.map((s) => s.items)).toEqual([['z']]);
    expect(findItem(v, 'e')).toEqual({ section: 1, index: 1 });
    expect(findItem(v, 'zz')).toBeNull();
  });

  it('never changes its argument', () => {
    const v = view();
    const before = JSON.stringify(v);
    moveItem(v, 'c', 1);
    dropItem(v, 'a', 's2', 'e');
    removeItem(v, 'a');
    addItem(v, 'z');
    moveSection(v, 's1', 1);
    removeSection(v, 's2');
    toggleSection(v, 's1');
    renameSection(v, 's1', 'x');
    expect(JSON.stringify(v)).toBe(before);
  });
});

describe('sections', () => {
  it('moves sections', () => {
    expect(layout(moveSection(view(), 's1', 1))).toBe('s2:d,e s1:a,b,c s3:');
    expect(layout(moveSection(view(), 's3', -1))).toBe('s1:a,b,c s3: s2:d,e');
    const v = view();
    expect(moveSection(v, 's1', -1)).toBe(v);
    expect(moveSection(v, 's3', 1)).toBe(v);
    expect(layout(dropSection(v, 's3', 's1'))).toBe('s3: s1:a,b,c s2:d,e');
    expect(layout(dropSection(v, 's1'))).toBe('s2:d,e s3: s1:a,b,c');
    expect(dropSection(v, 's1', 's2')).toBe(v);
    expect(dropSection(v, 's2', 's2')).toBe(v);
  });

  it('adds, renames, collapses and removes sections', () => {
    const { view: v, id } = addSection(view(), 'New', 's1');
    expect(v.sections.map((s) => s.name)).toEqual(['', 'New', 'DB', 'Empty']);
    expect(v.sections[1]).toMatchObject({ id, items: [], collapsed: false });
    expect(addSection(view(), 'Last').view.sections[3].name).toBe('Last');
    expect(renameSection(view(), 's2', 'Databases').sections[1].name).toBe('Databases');
    expect(toggleSection(view(), 's2').sections[1].collapsed).toBe(true);
    expect(toggleSection(view(), 's3', false).sections[2].collapsed).toBe(false);
    const w = view();
    expect(toggleSection(w, 's3', true)).toBe(w);
    // Removed: its connections join the previous section (the next one for the first).
    expect(layout(removeSection(view(), 's2'))).toBe('s1:a,b,c,d,e s3:');
    expect(layout(removeSection(view(), 's1'))).toBe('s2:a,b,c,d,e s3:');
    const single: CustomView = { ...view(), sections: [view().sections[0]] };
    expect(removeSection(single, 's1')).toBe(single);
  });

  it('duplicates a view without its IDs', () => {
    const d = duplicateView(view(), 'Copy');
    expect(d.id).toBe('');
    expect(d.name).toBe('Copy');
    expect(d.sections.map((s) => s.items)).toEqual(view().sections.map((s) => s.items));
    expect(d.sections.some((s, i) => s.id === view().sections[i].id)).toBe(false);
    const e = emptyView('New');
    expect(e).toMatchObject({ id: '', name: 'New' });
    expect(e.sections).toHaveLength(1);
    expect(e.sections[0]).toMatchObject({ name: '', items: [] });
  });
});

describe('missing connections', () => {
  const known = new Set(['a', 'c', 'd']);

  it('lists and removes the connections that no longer exist', () => {
    expect(missingItems(view(), known)).toEqual(['b', 'e']);
    expect(layout(removeMissing(view(), known))).toBe('s1:a,c s2:d s3:');
    const v = view();
    const all = new Set(['a', 'b', 'c', 'd', 'e']);
    expect(removeMissing(v, all)).toBe(v);
    expect(missingItems(v, all)).toEqual([]);
  });

  it('labels a missing connection with its asset ID', () => {
    expect(missingLabel('pam:acme:123_45')).toBe('123_45');
    expect(missingLabel('pam:acme:a:b')).toBe('a:b');
    expect(missingLabel('local-0123')).toBe('local-0123');
  });
});

describe('viewRows', () => {
  const byId = new Map(['a', 'b', 'c', 'd'].map((id) => [id, conn(id, `srv-${id}`)]));

  it('lists the headers and the connections in their order', () => {
    const rows = viewRows(view(), byId, '');
    expect(rows.map((r) => r.id)).toEqual(['a', 'b', 'c', sectionRowId('s2'), 'd', 'e', sectionRowId('s3')]);
    // The unnamed first section has no header, its rows are at depth 0.
    expect(rows[0]).toMatchObject({ kind: 'item', depth: 0, sectionId: 's1' });
    expect(rows[4]).toMatchObject({ kind: 'item', depth: 1, sectionId: 's2' });
    // A missing connection is a row without connection.
    expect(rows[5]).toMatchObject({ kind: 'item', id: 'e', conn: null });
    expect(rows[3]).toMatchObject({ kind: 'section', open: true, count: 2 });
    expect(rows[6]).toMatchObject({ kind: 'section', open: false, count: 0 });
  });

  it('hides the connections of collapsed sections', () => {
    const rows = viewRows(toggleSection(view(), 's2', true), byId, '');
    expect(rows.map((r) => r.id)).toEqual(['a', 'b', 'c', sectionRowId('s2'), sectionRowId('s3')]);
  });

  it('filters with the search, sections opened, missing connections hidden', () => {
    const v = toggleSection(view(), 's2', true);
    expect(viewRows(v, byId, 'srv-d').map((r) => r.id)).toEqual([sectionRowId('s2'), 'd']);
    expect(viewRows(v, byId, 'srv').map((r) => r.id)).toEqual(['a', 'b', 'c', sectionRowId('s2'), 'd']);
    expect(viewRows(v, byId, 'nothing')).toEqual([]);
  });

  it('shows the header of the first section when it has a name or must stay a drop target', () => {
    const named = renameSection(view(), 's1', 'Web');
    expect(hasHeader(named, 0)).toBe(true);
    expect(viewRows(named, byId, '')[0]).toMatchObject({ kind: 'section', id: sectionRowId('s1') });
    const emptied = { ...view(), sections: [{ ...view().sections[0], items: [] }, view().sections[1]] };
    expect(hasHeader(emptied, 0)).toBe(true);
    const alone = { ...view(), sections: [{ ...view().sections[0], items: [] }] };
    expect(hasHeader(alone, 0)).toBe(false);
    expect(viewRows(alone, byId, '')).toEqual([]);
  });
});
