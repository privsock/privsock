// State of the custom views: the list, the view shown, and their saving.
import { useCallback, useEffect, useRef, useState } from 'react';
import { api, CustomView, errorMessage } from '../../api';
import { useAsk } from '../../components/Ask';
import { useToast } from '../../components/Toasts';
import { t } from '../../i18n';
import { addItem, duplicateView, emptyView } from './viewModel';

export interface ViewsState {
  views: CustomView[];
  /** View shown ("" = every target, the tree). */
  currentId: string;
  /** The view shown, null for the tree (or a view that no longer exists). */
  current: CustomView | null;
  select: (id: string) => void;
  /** Applies a change to a view right away, then saves it. */
  update: (view: CustomView) => void;
  /** Asks for a name, creates the view (with the given connections) and shows it unless show is false. */
  create: (items?: string[], show?: boolean) => Promise<CustomView | null>;
  rename: (id: string) => Promise<void>;
  duplicate: (id: string) => Promise<void>;
  remove: (id: string) => Promise<void>;
  /** Adds a connection at the end of a view. */
  addTo: (viewId: string, connectionId: string) => void;
  /** Reads the views again (after a change made by the backend). */
  reload: () => void;
}

/**
 * Custom views. initialCurrent: the remembered view (Settings.currentView),
 * undefined until the settings are loaded; onCurrent is told about each
 * change of view (to keep the settings in sync).
 */
export function useViews(initialCurrent: string | undefined, onCurrent: (id: string) => void): ViewsState {
  const toast = useToast();
  const ask = useAsk();
  const [views, setViews] = useState<CustomView[]>([]);
  const [currentId, setCurrentId] = useState('');
  const currentIdRef = useRef(currentId);
  currentIdRef.current = currentId;
  const viewsRef = useRef(views);
  viewsRef.current = views;
  const onCurrentRef = useRef(onCurrent);
  onCurrentRef.current = onCurrent;

  const reload = useCallback(
    () =>
      api
        .listViews()
        .then(setViews)
        .catch((e) => toast('error', t('views.load_failed'), errorMessage(e))),
    [toast],
  );

  // Loaded once the settings are known (they give the view to show).
  const started = useRef(false);
  useEffect(() => {
    if (initialCurrent === undefined || started.current) return;
    started.current = true;
    setCurrentId(initialCurrent);
    reload();
  }, [initialCurrent, reload]);

  const select = useCallback(
    (id: string) => {
      setCurrentId(id);
      onCurrentRef.current(id);
      api.setCurrentView(id).catch((e) => toast('error', t('views.save_failed'), errorMessage(e)));
    },
    [toast],
  );

  // Saves go one after the other, in the order of the changes; the answer of
  // the backend (generated IDs) replaces the view unless it changed again.
  const queue = useRef<Promise<unknown>>(Promise.resolve());
  const edits = useRef(new Map<string, number>());
  const update = useCallback(
    (view: CustomView) => {
      setViews((list) => list.map((v) => (v.id === view.id ? view : v)));
      const edit = (edits.current.get(view.id) ?? 0) + 1;
      edits.current.set(view.id, edit);
      queue.current = queue.current.then(() =>
        api
          .saveView(view)
          .then((saved) => {
            if (edits.current.get(view.id) === edit) setViews((list) => list.map((v) => (v.id === saved.id ? saved : v)));
          })
          .catch((e) => {
            toast('error', t('views.save_failed'), errorMessage(e));
            return reload();
          }),
      );
    },
    [toast, reload],
  );

  const askName = (title: string, confirmLabel: string, initial = '') => ask.prompt({ title, label: t('views.view_name'), initial, confirmLabel });

  const createView = async (view: CustomView, show: boolean) => {
    try {
      const saved = await api.saveView(view);
      setViews((list) => [...list, saved]);
      if (show) select(saved.id);
      return saved;
    } catch (e) {
      toast('error', t('views.save_failed'), errorMessage(e));
      return null;
    }
  };

  const create = async (items: string[] = [], show = true) => {
    const name = await askName(t('views.new_view'), t('views.create'));
    if (!name) return null;
    return createView(items.reduce((v, id) => addItem(v, id), emptyView(name)), show);
  };

  const rename = async (id: string) => {
    const v = viewsRef.current.find((x) => x.id === id);
    if (!v) return;
    const name = await askName(t('views.rename_view'), t('views.rename'), v.name);
    if (name && name !== v.name) update({ ...(viewsRef.current.find((x) => x.id === id) ?? v), name });
  };

  const duplicate = async (id: string) => {
    const v = viewsRef.current.find((x) => x.id === id);
    if (!v) return;
    const name = await askName(t('views.duplicate_view'), t('views.create'), t('views.copy_of', { name: v.name }));
    if (name) await createView(duplicateView(v, name), true);
  };

  const remove = async (id: string) => {
    const v = viewsRef.current.find((x) => x.id === id);
    if (!v) return;
    const ok = await ask.confirm({ title: t('views.delete_view'), message: t('views.delete_view_message', { name: v.name }), confirmLabel: t('common.delete'), danger: true });
    if (!ok) return;
    try {
      // After the saves still queued (a save after the deletion would fail: view not found).
      const deleted = queue.current.then(() => api.deleteView(id));
      queue.current = deleted.catch(() => {});
      await deleted;
      setViews((list) => list.filter((x) => x.id !== id));
      if (currentIdRef.current === id) {
        // The backend went back to the tree by itself.
        setCurrentId('');
        onCurrentRef.current('');
      }
    } catch (e) {
      toast('error', t('views.save_failed'), errorMessage(e));
    }
  };

  const addTo = (viewId: string, connectionId: string) => {
    const v = viewsRef.current.find((x) => x.id === viewId);
    if (!v) return;
    const next = addItem(v, connectionId);
    if (next === v) toast('info', t('views.already_in_view', { name: v.name }));
    else {
      update(next);
      toast('success', t('views.added_to_view', { name: v.name }));
    }
  };

  const current = views.find((v) => v.id === currentId) ?? null;
  const reloadAfterSaves = useCallback(() => {
    queue.current = queue.current.then(reload);
  }, [reload]);

  return { views, currentId, current, select, update, create, rename, duplicate, remove, addTo, reload: reloadAfterSaves };
}
