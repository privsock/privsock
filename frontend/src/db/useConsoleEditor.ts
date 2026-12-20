// CodeMirror editor of a SQL console: loaded on demand (own chunk), its
// completion following the console's database, focused when the console shows.
import { MutableRefObject, RefObject, useEffect, useRef } from 'react';
import type { EditorView } from '@codemirror/view';
import { errorMessage } from '../api';
import { useToast } from '../components/Toasts';
import { t } from '../i18n';
import { dbapi } from './dbapi';
import type { Completion } from './dbapi';
import type { EditorCommands } from './console-editor';
import type { Dialect } from './dialect';
import { useLoad } from './useLoad';

// CodeMirror is loaded on demand (own chunk).
export type CM = typeof import('./console-editor');

export interface ConsoleEditorOptions {
  /** Element the editor goes into. */
  host: RefObject<HTMLDivElement | null>;
  /** Text put in the editor when it opens, the cursor at its end. */
  initialSql?: string;
  /** Commands of the editor's shortcuts (run, script, EXPLAIN). */
  cmds: MutableRefObject<EditorCommands>;
  /** Dialect of the editor when it loads. */
  dialect: Dialect;
  active: boolean;
  tabId: string;
  db: string;
}

/** The console's editor view and the loaded CodeMirror module (null until loaded). */
export function useConsoleEditor({ host, initialSql, cmds, dialect, active, tabId, db }: ConsoleEditorOptions) {
  const toast = useToast();
  const view = useRef<EditorView | null>(null);
  const cm = useRef<CM | null>(null);
  const completion = useRef<Completion | null>(null);
  const dialectRef = useRef(dialect);
  dialectRef.current = dialect;
  const activeRef = useRef(active);
  activeRef.current = active;
  useEffect(() => {
    let alive = true;
    let v: EditorView | null = null;
    import('./console-editor')
      .then((m) => {
        if (!alive || !host.current) return;
        cm.current = m;
        v = m.createEditor(host.current, initialSql || '', cmds, dialectRef.current);
        view.current = v;
        if (initialSql) v.dispatch({ selection: { anchor: v.state.doc.length } });
        if (completion.current) m.setCompletion(v, completion.current);
        if (activeRef.current) v.focus();
      })
      .catch((e) => toast('error', t('db.unable_to_load_editor'), errorMessage(e)));
    return () => {
      alive = false;
      v?.destroy();
      view.current = null;
    };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!active) return;
    const id = requestAnimationFrame(() => view.current?.focus());
    return () => cancelAnimationFrame(id);
  }, [active]);

  // Completion metadata of the current database.
  useLoad(
    () => dbapi.completion(tabId, db),
    [tabId, db],
    (c) => {
      completion.current = c;
      if (view.current && cm.current) cm.current.setCompletion(view.current, c);
    },
    () => {},
  );

  return { view, cm };
}
