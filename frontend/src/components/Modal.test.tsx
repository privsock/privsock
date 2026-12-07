import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Menu } from './ContextMenu';
import { hasOpenLayer } from './layers';
import { Modal } from './Modal';

afterEach(cleanup);

describe('Modal', () => {
  it('is a labelled modal dialog that focuses its content', () => {
    render(
      <Modal title="Réglages" onClose={() => {}}>
        <input aria-label="nom" />
      </Modal>,
    );
    const dialog = screen.getByRole('dialog', { name: 'Réglages' });
    expect(dialog.getAttribute('aria-modal')).toBe('true');
    expect(document.activeElement).toBe(screen.getByLabelText('nom'));
    expect(hasOpenLayer()).toBe(true);
    cleanup();
    expect(hasOpenLayer()).toBe(false);
  });

  it('closes only the top dialog on Escape', async () => {
    const user = userEvent.setup();
    const outer = vi.fn();
    const inner = vi.fn();
    render(
      <>
        <Modal title="Réglages" onClose={outer}>
          <input aria-label="nom" />
        </Modal>
        <Modal title="Confirmer" onClose={inner}>
          <button>ok</button>
        </Modal>
      </>,
    );
    await user.keyboard('{Escape}');
    expect(inner).toHaveBeenCalledTimes(1);
    expect(outer).not.toHaveBeenCalled();
  });

  it('closes the dialog below once the top one is gone', async () => {
    const user = userEvent.setup();
    const outer = vi.fn();
    function Stack() {
      const [top, setTop] = useState(true);
      return (
        <>
          <Modal title="Réglages" onClose={outer}>
            <input aria-label="nom" />
          </Modal>
          {top && (
            <Modal title="Confirmer" onClose={() => setTop(false)}>
              <button>ok</button>
            </Modal>
          )}
        </>
      );
    }
    render(<Stack />);
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog', { name: 'Confirmer' })).toBeNull();
    expect(outer).not.toHaveBeenCalled();
    await user.keyboard('{Escape}');
    expect(outer).toHaveBeenCalledTimes(1);
  });

  it('ignores backdrop clicks unless asked (forms keep their input)', async () => {
    const user = userEvent.setup();
    const form = vi.fn();
    const { unmount } = render(
      <Modal title="Formulaire" onClose={form}>
        <input aria-label="nom" />
      </Modal>,
    );
    await user.click(document.querySelector('.modal-backdrop')!);
    expect(form).not.toHaveBeenCalled();
    // A click inside the dialog never closes it.
    await user.click(screen.getByLabelText('nom'));
    expect(form).not.toHaveBeenCalled();
    unmount();

    const info = vi.fn();
    render(
      <Modal title="Infos" onClose={info} closeOnBackdrop>
        <p>texte</p>
      </Modal>,
    );
    await user.click(screen.getByText('texte'));
    expect(info).not.toHaveBeenCalled();
    await user.click(document.querySelector('.modal-backdrop')!);
    expect(info).toHaveBeenCalledTimes(1);
  });

  it('keeps Tab inside the dialog and gives the focus back on close', async () => {
    const user = userEvent.setup();
    function Host() {
      const [open, setOpen] = useState(false);
      return (
        <>
          <button onClick={() => setOpen(true)}>ouvrir</button>
          {open && (
            <Modal title="Dialogue" onClose={() => setOpen(false)}>
              <input aria-label="a" />
              <input aria-label="b" />
            </Modal>
          )}
        </>
      );
    }
    render(<Host />);
    const opener = screen.getByText('ouvrir');
    await user.click(opener);
    expect(document.activeElement).toBe(screen.getByLabelText('a'));
    await user.tab();
    expect(document.activeElement).toBe(screen.getByLabelText('b'));
    await user.tab(); // last field → back to the first focusable (the close button)
    expect(screen.getByRole('dialog').contains(document.activeElement)).toBe(true);
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.activeElement).toBe(opener);
  });
});

describe('Menu', () => {
  const items = (log: string[]) => [
    { label: 'Ouvrir', onClick: () => log.push('open') },
    { label: 'Désactivé', disabled: true, onClick: () => log.push('disabled') },
    { separator: true, label: '' },
    { label: 'Supprimer', onClick: () => log.push('delete') },
  ];

  it('is a menu focused on its first item, driven by the arrows', async () => {
    const user = userEvent.setup();
    const log: string[] = [];
    const onClose = vi.fn();
    render(<Menu items={items(log)} onClose={onClose} at={{ x: 10, y: 10 }} />);
    expect(screen.getByRole('menu')).toBeTruthy();
    const [open, , del] = screen.getAllByRole('menuitem');
    expect(document.activeElement).toBe(open);
    await user.keyboard('{ArrowDown}'); // the disabled item is skipped
    expect(document.activeElement).toBe(del);
    await user.keyboard('{ArrowDown}'); // wraps around
    expect(document.activeElement).toBe(open);
    await user.keyboard('{End}{Enter}');
    expect(log).toEqual(['delete']);
    expect(onClose).toHaveBeenCalled();
  });

  it('closes on Escape before the dialog it is shown over', async () => {
    const user = userEvent.setup();
    const dialog = vi.fn();
    const menu = vi.fn();
    render(
      <Modal title="Dialogue" onClose={dialog}>
        <input aria-label="a" />
        <Menu items={items([])} onClose={menu} />
      </Modal>,
    );
    await user.keyboard('{Escape}');
    expect(menu).toHaveBeenCalledTimes(1);
    expect(dialog).not.toHaveBeenCalled();
  });

  it('closes on a click outside, not on the button that toggles it', async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    function Host() {
      const [ref, setRef] = useState<HTMLButtonElement | null>(null);
      return (
        <>
          <button ref={setRef}>bascule</button>
          <span>ailleurs</span>
          {ref && <Menu items={items([])} onClose={onClose} keepOpenOn={{ current: ref }} />}
        </>
      );
    }
    render(<Host />);
    await user.click(screen.getByText('bascule'));
    expect(onClose).not.toHaveBeenCalled();
    await user.click(screen.getByText('ailleurs'));
    expect(onClose).toHaveBeenCalled();
  });
});
