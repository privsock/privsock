import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Connection } from '../api';
import type { FolderNode, TreeNode } from '../tree';
import NavTree from './NavTree';

// jsdom has no layout.
beforeEach(() => {
  Element.prototype.scrollIntoView = () => {};
});
afterEach(cleanup);

const conn = (id: string, name: string): Connection =>
  ({ id, name, source: 'pam', protocol: 'ssh', address: `${name}.corp`, targetUser: '', favorite: false }) as Connection;

const leaf = (c: Connection): TreeNode => ({ kind: 'conn', id: c.id, conn: c });
const folder = (id: string, name: string, children: TreeNode[]): FolderNode => ({ kind: 'folder', id, name, icon: 'folder', children, count: children.length });

// PAM ▸ linux ▸ srv1, srv2 ; windows ▸ win1
const nodes: FolderNode[] = [
  folder('pam', 'PAM', [folder('linux', 'linux', [leaf(conn('c1', 'srv1')), leaf(conn('c2', 'srv2'))]), folder('win', 'windows', [leaf(conn('c3', 'win1'))])]),
];

function Host({ onOpen = vi.fn(), onContextMenu = vi.fn(), initial = 'linux', connecting = new Set<string>(), forceOpen = false }) {
  const [selected, setSelected] = useState<string | null>(initial);
  const [expanded, setExpanded] = useState(new Set(['pam', 'linux']));
  return (
    <NavTree
      nodes={nodes}
      expanded={expanded}
      forceOpen={forceOpen}
      selectedId={selected}
      activeSessions={new Set()}
      connecting={connecting}
      onToggle={(id) =>
        setExpanded((s) => {
          const n = new Set(s);
          if (n.has(id)) n.delete(id);
          else n.add(id);
          return n;
        })
      }
      onSelect={(n) => setSelected(n.id)}
      onOpen={onOpen}
      onContextMenu={onContextMenu}
    />
  );
}

const tree = () => screen.getByRole('tree');
const press = (key: string, init: Partial<KeyboardEventInit> = {}) => fireEvent.keyDown(tree(), { key, ...init });
const selectedName = () => screen.getAllByRole('treeitem').find((r) => r.getAttribute('aria-selected') === 'true')?.textContent;

describe('NavTree', () => {
  it('exposes a tree with levels, selection and expansion', () => {
    render(<Host />);
    const items = screen.getAllByRole('treeitem');
    expect(items.map((x) => x.getAttribute('aria-level'))).toEqual(['1', '2', '3', '3', '2']);
    expect(items[0].getAttribute('aria-expanded')).toBe('true');
    expect(items[4].getAttribute('aria-expanded')).toBe('false');
    expect(items[2].hasAttribute('aria-expanded')).toBe(false); // a connection
    expect(selectedName()).toContain('linux');
    expect(tree().getAttribute('aria-activedescendant')).toBe(items[1].id);
  });

  it('moves with Home, End, the arrows, and Left to the parent', () => {
    render(<Host />);
    press('End');
    expect(selectedName()).toContain('windows');
    press('Home');
    expect(selectedName()).toContain('PAM');
    press('ArrowDown');
    press('ArrowDown');
    expect(selectedName()).toContain('srv1');
    press('ArrowLeft'); // a connection: to its folder
    expect(selectedName()).toContain('linux');
    press('ArrowLeft'); // an open folder: closed
    expect(screen.getAllByRole('treeitem')).toHaveLength(3);
    press('ArrowRight');
    press('ArrowRight'); // open: into the first child
    expect(selectedName()).toContain('srv1');
    press('PageDown');
    expect(selectedName()).toContain('windows');
  });

  it('opens a connection with Enter and its menu with Shift+F10', () => {
    const onOpen = vi.fn();
    const onContextMenu = vi.fn();
    render(<Host onOpen={onOpen} onContextMenu={onContextMenu} initial="c2" />);
    press('Enter');
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ id: 'c2' }));
    press('F10');
    expect(onContextMenu).not.toHaveBeenCalled();
    press('F10', { shiftKey: true });
    expect(onContextMenu).toHaveBeenCalledWith(expect.objectContaining({ clientX: expect.any(Number) }), expect.objectContaining({ id: 'c2' }));
  });

  it('marks a connection being opened as busy, with a spinner', () => {
    render(<Host connecting={new Set(['c2'])} />);
    const rows = screen.getAllByRole('treeitem');
    const busy = rows.filter((r) => r.getAttribute('aria-busy') === 'true');
    expect(busy.map((r) => r.textContent)).toEqual(['srv2']);
    expect(busy[0].querySelector('.spin')).toBeTruthy();
  });

  it('collapses folders during a search, until it ends', () => {
    const { rerender } = render(<Host forceOpen initial="win" />);
    const names = () => screen.getAllByRole('treeitem').map((x) => x.textContent);
    expect(names().some((n) => n?.includes('win1'))).toBe(true);
    // Chevron, then the keyboard (ArrowLeft on the selected folder).
    fireEvent.click(
      screen
        .getAllByRole('treeitem')
        .find((x) => x.textContent?.startsWith('linux'))!
        .querySelector('.chevron')!,
    );
    expect(names().some((n) => n?.includes('srv1'))).toBe(false);
    press('ArrowLeft');
    expect(names().some((n) => n?.includes('win1'))).toBe(false);
    press('ArrowRight');
    expect(names().some((n) => n?.includes('win1'))).toBe(true);
    // The search ends, then starts again: everything open.
    rerender(<Host initial="win" />);
    rerender(<Host forceOpen initial="win" />);
    expect(names().some((n) => n?.includes('srv1'))).toBe(true);
  });

  it('renders only the rows in view of a large tree, and the selected one when moving to it', () => {
    // jsdom has no layout: a 600 px tree, the rows' position following its scroll.
    const height = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'clientHeight');
    const rect = HTMLElement.prototype.getBoundingClientRect;
    Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
      configurable: true,
      get(this: HTMLElement) {
        return this.classList.contains('tree') ? 600 : 0;
      },
    });
    HTMLElement.prototype.getBoundingClientRect = function (this: HTMLElement) {
      const top = this.classList.contains('tree-rows') ? -(this.parentElement?.scrollTop ?? 0) : 0;
      return { top, bottom: top, left: 0, right: 0, width: 0, height: 0, x: 0, y: top, toJSON: () => ({}) } as DOMRect;
    };
    try {
      const many = Array.from({ length: 10000 }, (_, i) => leaf(conn(`m${i}`, `host${i}`)));
      const big: FolderNode[] = [folder('pam', 'PAM', many)];
      const { rerender } = render(
        <NavTree
          nodes={big}
          expanded={new Set(['pam'])}
          forceOpen={false}
          selectedId={null}
          activeSessions={new Set()}
          onToggle={() => {}}
          onSelect={() => {}}
          onOpen={() => {}}
          onContextMenu={() => {}}
        />,
      );
      const shown = screen.getAllByRole('treeitem');
      expect(shown.length).toBeGreaterThan(10);
      expect(shown.length).toBeLessThan(100);
      expect(screen.queryByText('host9999')).toBeNull();
      // Selecting the last row (keyboard End, a search…) scrolls to it: it is rendered.
      rerender(
        <NavTree
          nodes={big}
          expanded={new Set(['pam'])}
          forceOpen={false}
          selectedId="m9999"
          activeSessions={new Set()}
          onToggle={() => {}}
          onSelect={() => {}}
          onOpen={() => {}}
          onContextMenu={() => {}}
        />,
      );
      expect(tree().scrollTop).toBeGreaterThan(0);
      // (no style sheet in jsdom: the window is the scrolling ancestor found)
      fireEvent.scroll(window);
      expect(screen.getByText('host9999')).toBeTruthy();
      expect(screen.queryByText('host0')).toBeNull();
      expect(screen.getAllByRole('treeitem').length).toBeLessThan(100);
    } finally {
      if (height) Object.defineProperty(HTMLElement.prototype, 'clientHeight', height);
      HTMLElement.prototype.getBoundingClientRect = rect;
    }
  });

  it('opens the menu of the selected row with Shift+F10 when it is scrolled out of view', () => {
    const many = Array.from({ length: 2000 }, (_, i) => leaf(conn(`m${i}`, `host${i}`)));
    const big: FolderNode[] = [folder('pam', 'PAM', many)];
    const onContextMenu = vi.fn();
    render(
      <NavTree
        nodes={big}
        expanded={new Set(['pam'])}
        forceOpen={false}
        selectedId="m1999"
        activeSessions={new Set()}
        onToggle={() => {}}
        onSelect={() => {}}
        onOpen={() => {}}
        onContextMenu={onContextMenu}
      />,
    );
    // jsdom has no layout: the selected row is not rendered.
    expect(screen.queryByText('host1999')).toBeNull();
    press('F10', { shiftKey: true });
    expect(onContextMenu).toHaveBeenCalledWith(expect.objectContaining({ clientX: expect.any(Number) }), expect.objectContaining({ id: 'm1999' }));
  });
});
