import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, type Connection, type CustomView } from '../../api';
import { AskProvider } from '../../components/Ask';
import { Menu, type MenuItem } from '../../components/ContextMenu';
import { ToastProvider } from '../../components/Toasts';
import { t } from '../../i18n';
import { asFake, deferred } from '../../test/fakeApi';
import { useViews, type ViewsState } from './useViews';
import { ViewList } from './ViewList';

vi.mock('../../api', async (orig) => {
  const actual = await orig<typeof import('../../api')>();
  const { createFakeApi } = await import('../../test/fakeApi');
  return { ...actual, api: createFakeApi(actual.api) };
});

const fake = asFake(api);

beforeEach(() => {
  Element.prototype.scrollIntoView = () => {};
});
afterEach(cleanup);

const prod: CustomView = { id: 'v1', name: 'Prod', sections: [{ id: 's1', name: '', collapsed: false, items: ['a'] }] };
const footer = () => within(document.querySelector<HTMLElement>('.modal-footer')!);

describe('useViews', () => {
  it('deletes a view after the saves still queued for it', async () => {
    fake.listViews.mockResolvedValue([prod]);
    fake.setCurrentView.mockResolvedValue(undefined);
    fake.deleteView.mockResolvedValue(undefined);
    const save = deferred<CustomView>();
    fake.saveView.mockReturnValue(save.promise);
    const state: { current?: ViewsState } = {};
    function Expose() {
      state.current = useViews('v1', () => {});
      return null;
    }
    render(
      <ToastProvider>
        <AskProvider>
          <Expose />
        </AskProvider>
      </ToastProvider>,
    );
    await act(async () => {});
    act(() => state.current!.update({ ...prod, name: 'Production' }));
    let removed!: Promise<void>;
    act(() => void (removed = state.current!.remove('v1')));
    await userEvent.click(footer().getByRole('button', { name: t('common.delete') }));
    // The save of the rename is still running: the deletion waits.
    expect(fake.deleteView).not.toHaveBeenCalled();
    await act(async () => save.resolve({ ...prod, name: 'Production' }));
    await act(() => removed);
    expect(fake.deleteView).toHaveBeenCalledWith('v1');
    expect(state.current!.views).toEqual([]);
    expect(document.querySelector('.toast-error')).toBeNull();
  });
});

describe('ViewList sections', () => {
  const conn = (id: string, name: string) => ({ id, name, source: 'pam', protocol: 'ssh', address: `${name}.corp`, targetUser: '' }) as Connection;

  it('renames a section in the view as it is once the name is given', async () => {
    const onChange = vi.fn();
    let setView!: (v: CustomView) => void;
    const named: CustomView = { ...prod, sections: [{ ...prod.sections[0], name: 'Main' }] };
    function Host() {
      const [view, set] = useState(named);
      const [menu, setMenu] = useState<MenuItem[] | null>(null);
      setView = set;
      return (
        <>
          <ViewList
            view={view}
            connections={[conn('a', 'srv-a'), conn('b', 'srv-b')]}
            loading={false}
            query=""
            selectedId={null}
            activeSessions={new Set()}
            connecting={new Set()}
            onSelect={() => {}}
            onOpen={() => {}}
            onChange={onChange}
            connectionMenu={() => []}
            openMenu={(_x, _y, items) => setMenu(items)}
          />
          {menu && <Menu items={menu} onClose={() => setMenu(null)} />}
        </>
      );
    }
    render(
      <ToastProvider>
        <AskProvider>
          <Host />
        </AskProvider>
      </ToastProvider>,
    );
    fireEvent.contextMenu(screen.getAllByRole('treeitem').find((r) => r.textContent?.startsWith('Main'))!);
    await userEvent.click(screen.getByRole('menuitem', { name: t('views.rename_section') }));
    // Meanwhile a connection is added to the view (another change, a save answering).
    act(() => setView({ ...named, sections: [{ ...named.sections[0], items: ['a', 'b'] }] }));
    await userEvent.clear(screen.getByRole('textbox'));
    await userEvent.type(screen.getByRole('textbox'), 'Web');
    await userEvent.click(footer().getByRole('button', { name: t('common.submit') }));
    expect(onChange).toHaveBeenCalledOnce();
    expect(onChange.mock.calls[0][0].sections[0]).toMatchObject({ name: 'Web', items: ['a', 'b'] });
  });
});
