import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Connection, CustomView } from '../../api';
import { Menu } from '../../components/ContextMenu';
import { t } from '../../i18n';
import { addToViewItem } from './menus';
import { ViewList } from './ViewList';
import { ViewSelector, ViewSelectorProps } from './ViewSelector';
import { sectionRowId } from './viewModel';

beforeEach(() => {
  Element.prototype.scrollIntoView = () => {};
});
afterEach(cleanup);

const views: CustomView[] = [
  { id: 'v1', name: 'Prod', sections: [{ id: 's1', name: '', collapsed: false, items: ['a', 'b'] }] },
  { id: 'v2', name: 'Lab', sections: [{ id: 's2', name: '', collapsed: false, items: [] }] },
];

function selector(extra: Partial<ViewSelectorProps> = {}) {
  const props: ViewSelectorProps = {
    views,
    currentId: '',
    missing: 0,
    onSelect: vi.fn(),
    onNew: vi.fn(),
    onRename: vi.fn(),
    onDuplicate: vi.fn(),
    onDelete: vi.fn(),
    onAddSection: vi.fn(),
    onRemoveMissing: vi.fn(),
    ...extra,
  };
  render(<ViewSelector {...props} />);
  return props;
}

const button = (name: string) => screen.getByRole('button', { name: t('views.current_view', { name }) });
const item = (name: string) => screen.getByRole('menuitem', { name });

describe('ViewSelector', () => {
  it('shows every target by default and lists the views', async () => {
    const p = selector();
    await userEvent.click(button(t('views.all_targets')));
    const names = screen.getAllByRole('menuitem').map((x) => x.textContent);
    expect(names).toEqual([t('views.all_targets'), 'Prod', 'Lab', t('views.new_view_ellipsis')]);
    await userEvent.click(item('Lab'));
    expect(p.onSelect).toHaveBeenCalledWith('v2');
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('offers the actions of the current view', async () => {
    const p = selector({ currentId: 'v1', missing: 2 });
    await userEvent.click(button('Prod'));
    await userEvent.click(item(t('views.rename_view_ellipsis')));
    expect(p.onRename).toHaveBeenCalledWith('v1');
    await userEvent.click(button('Prod'));
    await userEvent.click(item(t('views.duplicate_view_ellipsis')));
    expect(p.onDuplicate).toHaveBeenCalledWith('v1');
    await userEvent.click(button('Prod'));
    await userEvent.click(item(t('views.remove_unavailable', { n: 2 })));
    expect(p.onRemoveMissing).toHaveBeenCalledWith('v1');
    await userEvent.click(button('Prod'));
    await userEvent.click(item(t('views.add_section')));
    expect(p.onAddSection).toHaveBeenCalledWith('v1');
    await userEvent.click(button('Prod'));
    await userEvent.click(item(t('views.delete_view_ellipsis')));
    expect(p.onDelete).toHaveBeenCalledWith('v1');
    await userEvent.click(button('Prod'));
    await userEvent.click(item(t('views.all_targets')));
    expect(p.onSelect).toHaveBeenCalledWith('');
    await userEvent.click(button('Prod'));
    await userEvent.click(item(t('views.new_view_ellipsis')));
    expect(p.onNew).toHaveBeenCalledOnce();
  });

  it('has no view actions on every target, nor removal without unavailable targets', async () => {
    selector();
    await userEvent.click(button(t('views.all_targets')));
    expect(screen.queryByRole('menuitem', { name: t('views.delete_view_ellipsis') })).toBeNull();
    cleanup();
    selector({ currentId: 'v2' });
    await userEvent.click(button('Lab'));
    expect(screen.queryByRole('menuitem', { name: t('views.remove_unavailable', { n: 0 }) })).toBeNull();
    expect(item(t('views.delete_view_ellipsis'))).toBeTruthy();
  });
});

const conn = (id: string, name: string): Connection =>
  ({ id, name, source: 'pam', protocol: 'ssh', address: `${name}.corp`, targetUser: '', favorite: false, domain: '', platformId: '', networkName: '', folder: '' }) as Connection;

describe('Add to view submenu', () => {
  it('lists the views in a submenu, the ones holding the connection disabled', async () => {
    const add = vi.fn();
    const create = vi.fn();
    const onClose = vi.fn();
    render(<Menu items={[addToViewItem(conn('a', 'srv-a'), views, { add, create })]} onClose={onClose} at={{ x: 0, y: 0 }} />);
    const parent = item(t('views.add_to_view'));
    expect(parent.getAttribute('aria-haspopup')).toBe('menu');
    await userEvent.click(parent);
    expect(parent.getAttribute('aria-expanded')).toBe('true');
    expect((item('Prod') as HTMLButtonElement).disabled).toBe(true);
    await userEvent.click(item('Lab'));
    expect(add).toHaveBeenCalledWith('v2', 'a');
    expect(onClose).toHaveBeenCalled();
  });

  it('opens with the arrow keys and offers a new view', async () => {
    const create = vi.fn();
    render(<Menu items={[addToViewItem(conn('z', 'srv-z'), views, { add: vi.fn(), create })]} onClose={vi.fn()} at={{ x: 0, y: 0 }} />);
    const parent = item(t('views.add_to_view'));
    expect(document.activeElement).toBe(parent);
    fireEvent.keyDown(parent, { key: 'ArrowRight' });
    expect(document.activeElement).toBe(item('Prod'));
    fireEvent.keyDown(document.activeElement!, { key: 'ArrowLeft' });
    expect(screen.queryByRole('menuitem', { name: 'Prod' })).toBeNull();
    fireEvent.keyDown(parent, { key: 'ArrowRight' });
    await userEvent.click(item(t('views.new_view_ellipsis')));
    expect(create).toHaveBeenCalledWith(['z']);
  });
});

describe('ViewList', () => {
  const view: CustomView = {
    id: 'v',
    name: 'Prod',
    sections: [
      { id: 's1', name: '', collapsed: false, items: ['a', 'b'] },
      { id: 's2', name: 'DB', collapsed: false, items: ['c', 'gone'] },
    ],
  };
  const connections = [conn('a', 'srv-a'), conn('b', 'srv-b'), conn('c', 'srv-c')];

  function Host({ onOpen = vi.fn(), onChange = vi.fn(), initial = 'a', query = '' }) {
    const [selected, setSelected] = useState<string | null>(initial);
    return (
      <ViewList
        view={view}
        connections={connections}
        loading={false}
        query={query}
        selectedId={selected}
        activeSessions={new Set(['c'])}
        connecting={new Set(['b'])}
        alt="Alt+"
        onSelect={setSelected}
        onOpen={onOpen}
        onChange={onChange}
        connectionMenu={() => []}
        openMenu={vi.fn()}
      />
    );
  }
  const tree = () => screen.getByRole('tree');
  const press = (key: string, init: Partial<KeyboardEventInit> = {}) => fireEvent.keyDown(tree(), { key, ...init });
  const layout = (v: CustomView) => v.sections.map((s) => `${s.id}:${s.items.join(',')}`).join(' ');

  it('lists the connections in their manual order, unavailable ones greyed', () => {
    render(<Host />);
    const rows = screen.getAllByRole('treeitem');
    expect(rows.map((r) => r.textContent)).toEqual(['srv-a', 'srv-b', 'DB2', 'srv-c', 'gone' + t('views.unavailable')]);
    expect(rows[4].className).toContain('missing');
    expect(rows[1].getAttribute('aria-busy')).toBe('true');
    expect(rows[3].querySelector('.live-dot')).not.toBeNull();
  });

  it('opens with Enter and moves with Alt+arrows', () => {
    const onOpen = vi.fn();
    const onChange = vi.fn();
    render(<Host onOpen={onOpen} onChange={onChange} />);
    press('Enter');
    expect(onOpen).toHaveBeenCalledWith(connections[0]);
    press('ArrowDown');
    press('ArrowDown', { altKey: true });
    expect(layout(onChange.mock.lastCall![0])).toBe('s1:a s2:b,c,gone');
    press('ArrowUp', { altKey: true, shiftKey: true });
    expect(onChange).toHaveBeenCalledTimes(1); // first section: cannot move up
    press('ArrowDown', { altKey: true, shiftKey: true });
    expect(layout(onChange.mock.lastCall![0])).toBe('s2:c,gone s1:a,b');
    // A section header: Enter collapses it.
    press('ArrowDown');
    press('Enter');
    expect(onChange.mock.lastCall![0].sections[1].collapsed).toBe(true);
  });

  it('reorders by drag and drop', () => {
    const onChange = vi.fn();
    render(<Host onChange={onChange} />);
    const rows = screen.getAllByRole('treeitem');
    const data = new Map<string, string>();
    const dataTransfer = {
      setData: (k: string, v: string) => data.set(k, v),
      getData: (k: string) => data.get(k) ?? '',
      get types() {
        return [...data.keys()];
      },
      effectAllowed: '',
      dropEffect: '',
    };
    // srv-a dropped on the DB header: first of that section.
    fireEvent.dragStart(rows[0], { dataTransfer });
    fireEvent.dragOver(rows[2], { dataTransfer });
    expect(rows[2].className).toContain('drop-into');
    fireEvent.drop(rows[2], { dataTransfer });
    expect(layout(onChange.mock.lastCall![0])).toBe('s1:b s2:a,c,gone');
  });

  it('filters with the search', () => {
    render(<Host query="srv-c" initial={sectionRowId('s2')} />);
    expect(screen.getAllByRole('treeitem').map((r) => r.textContent)).toEqual(['DB1', 'srv-c']);
  });
});
