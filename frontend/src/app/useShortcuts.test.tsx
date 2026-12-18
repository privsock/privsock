import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Modal } from '../components/Modal';
import { setPlatform } from '../shortcuts';
import { HOME } from './tiles/layout';
import { ShortcutActions, useShortcuts } from './useShortcuts';

afterEach(cleanup);

function actions(over: Partial<ShortcutActions> = {}): ShortcutActions {
  return { blocked: false, activeTab: 'tab1', refresh: vi.fn(), focusSearch: vi.fn(), newEntry: vi.fn(), closeTab: vi.fn(), ...over };
}

function Host({ a, modal }: { a: ShortcutActions; modal?: boolean }) {
  useShortcuts(a);
  return modal ? (
    <Modal title="Dialogue" onClose={() => {}}>
      <input aria-label="champ" />
    </Modal>
  ) : (
    <input aria-label="champ" />
  );
}

describe('useShortcuts', () => {
  afterEach(() => setPlatform('darwin'));

  it('runs the global shortcuts', () => {
    setPlatform('darwin');
    const a = actions();
    render(<Host a={a} />);
    fireEvent.keyDown(window, { key: 'F5' });
    fireEvent.keyDown(window, { key: 'n', metaKey: true });
    fireEvent.keyDown(window, { key: 'f', metaKey: true });
    fireEvent.keyDown(window, { key: 'W', metaKey: true, shiftKey: true });
    expect(a.refresh).toHaveBeenCalledTimes(1);
    expect(a.newEntry).toHaveBeenCalledTimes(1);
    expect(a.focusSearch).toHaveBeenCalledTimes(1);
    expect(a.closeTab).toHaveBeenCalledWith('tab1');
  });

  it('takes the platform modifier only: Ctrl on Windows / Linux, macOS Ctrl+F / Ctrl+N left alone', () => {
    setPlatform('darwin');
    const mac = actions();
    const { unmount } = render(<Host a={mac} />);
    fireEvent.keyDown(window, { key: 'f', ctrlKey: true });
    fireEvent.keyDown(window, { key: 'n', ctrlKey: true });
    fireEvent.keyDown(window, { key: 'W', ctrlKey: true, shiftKey: true });
    expect(mac.focusSearch).not.toHaveBeenCalled();
    expect(mac.newEntry).not.toHaveBeenCalled();
    expect(mac.closeTab).not.toHaveBeenCalled();
    unmount();

    setPlatform('windows');
    const win = actions();
    render(<Host a={win} />);
    fireEvent.keyDown(window, { key: 'f', ctrlKey: true });
    fireEvent.keyDown(window, { key: 'n', ctrlKey: true });
    fireEvent.keyDown(window, { key: 'f', metaKey: true }); // the Windows key
    expect(win.focusSearch).toHaveBeenCalledTimes(1);
    expect(win.newEntry).toHaveBeenCalledTimes(1);
  });

  it('leaves Mod+F and Mod+N to the element that handled them (editor search)', () => {
    setPlatform('darwin');
    const a = actions();
    const { getByLabelText } = render(<Host a={a} />);
    const field = getByLabelText('champ');
    field.addEventListener('keydown', (e) => e.preventDefault());
    fireEvent.keyDown(field, { key: 'f', metaKey: true });
    fireEvent.keyDown(field, { key: 'n', metaKey: true });
    expect(a.focusSearch).not.toHaveBeenCalled();
    expect(a.newEntry).not.toHaveBeenCalled();
  });

  it('never closes the home tab', () => {
    setPlatform('darwin');
    const a = actions({ activeTab: HOME });
    render(<Host a={a} />);
    fireEvent.keyDown(window, { key: 'W', metaKey: true, shiftKey: true });
    expect(a.closeTab).not.toHaveBeenCalled();
  });

  it('stays quiet behind a dialog or a menu', () => {
    const a = actions();
    const { rerender } = render(<Host a={a} modal />);
    fireEvent.keyDown(window, { key: 'n', metaKey: true });
    fireEvent.keyDown(window, { key: 'W', metaKey: true, shiftKey: true });
    expect(a.newEntry).not.toHaveBeenCalled();
    expect(a.closeTab).not.toHaveBeenCalled();
    const b = actions({ blocked: true });
    rerender(<Host a={b} />);
    fireEvent.keyDown(window, { key: 'F5' });
    expect(b.refresh).not.toHaveBeenCalled();
  });

  it('leaves F5 to the pane or the session that handled it', () => {
    const a = actions();
    const { getByLabelText } = render(<Host a={a} />);
    const field = getByLabelText('champ');
    field.addEventListener('keydown', (e) => e.preventDefault());
    fireEvent.keyDown(field, { key: 'F5' });
    expect(a.refresh).not.toHaveBeenCalled();
  });

  it('uses the latest actions without subscribing again', () => {
    const add = vi.spyOn(window, 'addEventListener');
    const first = actions();
    const { rerender } = render(<Host a={first} />);
    const second = actions({ activeTab: 'tab2' });
    rerender(<Host a={second} />);
    // The global shortcuts and the tiles' (capture phase), once.
    expect(add.mock.calls.filter(([type]) => type === 'keydown')).toHaveLength(2);
    fireEvent.keyDown(window, { key: 'W', metaKey: true, shiftKey: true });
    expect(second.closeTab).toHaveBeenCalledWith('tab2');
    expect(first.closeTab).not.toHaveBeenCalled();
  });
});

describe('tile shortcuts', () => {
  afterEach(() => setPlatform('darwin'));

  it('splits right with ⌘\\ and focuses the neighbour tiles with ⌘⌥ + arrows (macOS)', () => {
    setPlatform('darwin');
    const a = actions({ splitRight: vi.fn(() => true), focusTile: vi.fn(() => true) });
    render(<Host a={a} />);
    fireEvent.keyDown(window, { key: '\\', metaKey: true });
    fireEvent.keyDown(window, { key: 'ArrowRight', metaKey: true, altKey: true });
    fireEvent.keyDown(window, { key: 'ArrowUp', metaKey: true, altKey: true });
    // Ctrl is not the command key on macOS.
    fireEvent.keyDown(window, { key: 'ArrowLeft', ctrlKey: true, altKey: true });
    expect(a.splitRight).toHaveBeenCalledTimes(1);
    expect((a.focusTile as ReturnType<typeof vi.fn>).mock.calls).toEqual([['right'], ['up']]);
  });

  it('uses Ctrl and Ctrl+Alt on Windows and Linux, leaving Ctrl+\\ to a terminal', () => {
    setPlatform('linux');
    const a = actions({ splitRight: vi.fn(() => true), focusTile: vi.fn(() => true) });
    const { container } = render(
      <div>
        <Host a={a} />
        <div className="terminal-host">
          <textarea aria-label="terminal" />
        </div>
      </div>,
    );
    fireEvent.keyDown(window, { key: '\\', ctrlKey: true });
    fireEvent.keyDown(window, { key: 'ArrowDown', ctrlKey: true, altKey: true });
    expect(a.splitRight).toHaveBeenCalledTimes(1);
    expect(a.focusTile).toHaveBeenCalledWith('down');
    const term = container.querySelector('textarea')!;
    const ev = new KeyboardEvent('keydown', { key: '\\', ctrlKey: true, bubbles: true, cancelable: true });
    term.dispatchEvent(ev);
    expect(a.splitRight).toHaveBeenCalledTimes(1);
    expect(ev.defaultPrevented).toBe(false);
  });

  it('takes the keys before the session only when they do something', () => {
    setPlatform('darwin');
    const a = actions({ splitRight: vi.fn(() => false), focusTile: vi.fn(() => false) });
    render(<Host a={a} />);
    const field = screen.getByLabelText('champ');
    const seen = vi.fn();
    field.addEventListener('keydown', seen);
    fireEvent.keyDown(field, { key: 'ArrowRight', metaKey: true, altKey: true });
    expect(seen).toHaveBeenCalledTimes(1);
    const b = actions({ focusTile: vi.fn(() => true) });
    cleanup();
    render(<Host a={b} />);
    const field2 = screen.getByLabelText('champ');
    const seen2 = vi.fn();
    field2.addEventListener('keydown', seen2);
    fireEvent.keyDown(field2, { key: 'ArrowRight', metaKey: true, altKey: true });
    expect(b.focusTile).toHaveBeenCalledWith('right');
    expect(seen2).not.toHaveBeenCalled();
  });

  it('stays quiet behind a dialog', () => {
    const a = actions({ splitRight: vi.fn(() => true), focusTile: vi.fn(() => true) });
    render(<Host a={a} modal />);
    fireEvent.keyDown(window, { key: '\\', metaKey: true });
    fireEvent.keyDown(window, { key: 'ArrowRight', metaKey: true, altKey: true });
    expect(a.splitRight).not.toHaveBeenCalled();
    expect(a.focusTile).not.toHaveBeenCalled();
  });
});
