import { cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Modal } from '../components/Modal';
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
  it('runs the global shortcuts', () => {
    const a = actions();
    render(<Host a={a} />);
    fireEvent.keyDown(window, { key: 'F5' });
    fireEvent.keyDown(window, { key: 'n', metaKey: true });
    fireEvent.keyDown(window, { key: 'f', ctrlKey: true });
    fireEvent.keyDown(window, { key: 'W', metaKey: true, shiftKey: true });
    expect(a.refresh).toHaveBeenCalledTimes(1);
    expect(a.newEntry).toHaveBeenCalledTimes(1);
    expect(a.focusSearch).toHaveBeenCalledTimes(1);
    expect(a.closeTab).toHaveBeenCalledWith('tab1');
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
    expect(add.mock.calls.filter(([type]) => type === 'keydown')).toHaveLength(1);
    fireEvent.keyDown(window, { key: 'W', ctrlKey: true, shiftKey: true });
    expect(second.closeTab).toHaveBeenCalledWith('tab2');
    expect(first.closeTab).not.toHaveBeenCalled();
  });
});
