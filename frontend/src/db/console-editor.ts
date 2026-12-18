// CodeMirror 6 set-up of the SQL console: PostgreSQL, MySQL or Oracle (PL/SQL) dialect, schema-aware
// completion, theme following the application (CSS variables), error and
// execution marks.
import { basicSetup } from 'codemirror';
import { MySQL, PLSQL, PostgreSQL, sql, SQLNamespace } from '@codemirror/lang-sql';
import type { Dialect } from './dialect';
import { Compartment, EditorState, Extension, Prec, StateEffect, StateField } from '@codemirror/state';
import { Decoration, DecorationSet, EditorView, keymap } from '@codemirror/view';
import { HighlightStyle, syntaxHighlighting } from '@codemirror/language';
import { indentWithTab } from '@codemirror/commands';
import { tags } from '@lezer/highlight';
import type { Completion } from './dbapi';

const theme = EditorView.theme({
  '&': { height: '100%', fontSize: '12.5px', color: 'var(--text)', backgroundColor: 'var(--bg-input)' },
  '.cm-scroller': { fontFamily: "'SF Mono', Menlo, Consolas, monospace", lineHeight: '1.55' },
  '.cm-content': { caretColor: 'var(--text)', padding: '6px 0' },
  '.cm-cursor, .cm-dropCursor': { borderLeftColor: 'var(--text)' },
  '&.cm-focused': { outline: 'none' },
  '&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection': {
    backgroundColor: 'var(--sql-selection) !important',
  },
  '.cm-gutters': { backgroundColor: 'var(--bg-panel)', color: 'var(--text-faint)', borderRight: '1px solid var(--border)' },
  '.cm-activeLineGutter': { backgroundColor: 'var(--bg-hover)', color: 'var(--text-dim)' },
  '.cm-activeLine': { backgroundColor: 'var(--sql-active-line)' },
  '.cm-matchingBracket, &.cm-focused .cm-matchingBracket': { backgroundColor: 'var(--sql-bracket)', outline: 'none' },
  '.cm-selectionMatch': { backgroundColor: 'var(--sql-match)' },
  '.cm-searchMatch': { backgroundColor: 'var(--sql-match)', outline: '1px solid var(--warn)' },
  '.cm-searchMatch.cm-searchMatch-selected': { backgroundColor: 'var(--sql-selection)' },
  '.cm-foldPlaceholder': { backgroundColor: 'var(--bg-hover)', border: 'none', color: 'var(--text-dim)' },
  '.cm-tooltip': { backgroundColor: 'var(--bg-panel)', border: '1px solid var(--border-strong)', borderRadius: '6px', boxShadow: 'var(--shadow)', overflow: 'hidden' },
  '.cm-tooltip-autocomplete > ul': { fontFamily: "'SF Mono', Menlo, Consolas, monospace", fontSize: '12px', maxHeight: '18em' },
  '.cm-tooltip-autocomplete > ul > li': { padding: '2px 8px !important' },
  '.cm-tooltip-autocomplete > ul > li[aria-selected]': { backgroundColor: 'var(--accent)', color: '#fff' },
  '.cm-completionDetail': { color: 'var(--text-faint)', fontStyle: 'normal', marginLeft: '8px' },
  '.cm-completionMatchedText': { textDecoration: 'none', fontWeight: '700' },
  '.cm-panels': { backgroundColor: 'var(--bg-panel)', color: 'var(--text)' },
  '.cm-panels.cm-panels-bottom': { borderTop: '1px solid var(--border)' },
  '.cm-panel input, .cm-panel button': { fontSize: '12px' },
  '.cm-textfield': { backgroundColor: 'var(--bg-input)', border: '1px solid var(--border-strong)', borderRadius: '4px', color: 'var(--text)' },
  '.cm-button': { backgroundImage: 'none', backgroundColor: 'var(--bg-elev)', border: '1px solid var(--border-strong)', borderRadius: '4px', color: 'var(--text)' },
  '.cm-sql-error': { textDecoration: 'underline wavy var(--danger)', textUnderlineOffset: '3px', backgroundColor: 'var(--sql-error-bg)' },
  '.cm-sql-error-line': { backgroundColor: 'var(--sql-error-line)' },
  '.cm-sql-exec': { backgroundColor: 'var(--sql-exec)' },
});

const highlight = HighlightStyle.define([
  { tag: [tags.keyword, tags.operatorKeyword, tags.modifier], color: 'var(--sql-kw)', fontWeight: '600' },
  { tag: tags.string, color: 'var(--sql-str)' },
  { tag: tags.special(tags.string), color: 'var(--sql-ident)' },
  { tag: [tags.number, tags.bool, tags.null], color: 'var(--sql-num)' },
  { tag: [tags.lineComment, tags.blockComment, tags.comment], color: 'var(--sql-comment)', fontStyle: 'italic' },
  { tag: [tags.typeName, tags.standard(tags.name)], color: 'var(--sql-type)' },
  { tag: tags.special(tags.name), color: 'var(--sql-num)' },
  { tag: [tags.operator, tags.punctuation, tags.paren, tags.brace, tags.squareBracket], color: 'var(--text-dim)' },
  { tag: tags.variableName, color: 'var(--text)' },
]);

// ------------------------------------------------------------ marks
export interface MarkRange {
  from: number;
  to: number;
}
export const setErrorMark = StateEffect.define<MarkRange | null>();
export const setExecMark = StateEffect.define<MarkRange | null>();

const errorMark = Decoration.mark({ class: 'cm-sql-error' });
const errorLine = Decoration.line({ class: 'cm-sql-error-line' });
const execMark = Decoration.mark({ class: 'cm-sql-exec' });

const marks = StateField.define<{ error: MarkRange | null; exec: MarkRange | null; deco: DecorationSet }>({
  create: () => ({ error: null, exec: null, deco: Decoration.none }),
  update(v, tr) {
    let { error, exec } = v;
    let changed = false;
    if (tr.docChanged) {
      // Editing clears the error; the execution mark follows the text.
      if (error) changed = true;
      error = null;
      if (exec) {
        exec = { from: tr.changes.mapPos(exec.from, 1), to: tr.changes.mapPos(exec.to, -1) };
        changed = true;
      }
    }
    for (const e of tr.effects) {
      if (e.is(setErrorMark)) {
        error = e.value;
        changed = true;
      } else if (e.is(setExecMark)) {
        exec = e.value;
        changed = true;
      }
    }
    if (!changed) return v;
    const len = tr.state.doc.length;
    const ranges = [];
    if (exec && exec.to > exec.from) ranges.push(execMark.range(Math.min(exec.from, len), Math.min(exec.to, len)));
    if (error && len > 0) {
      const from = Math.min(error.from, len);
      const to = Math.min(Math.max(error.to, from + 1), len);
      const line = tr.state.doc.lineAt(from);
      ranges.push(errorLine.range(line.from));
      if (to > from) ranges.push(errorMark.range(from, to));
    }
    return { error, exec, deco: Decoration.set(ranges, true) };
  },
  provide: (f) => EditorView.decorations.from(f, (v) => v.deco),
});

// ------------------------------------------------------------ completion
/** Schema namespace for @codemirror/lang-sql from the engine's metadata. */
export function completionSchema(c: Completion | null): SQLNamespace {
  const ns: Record<string, Record<string, string[]> | string[]> = {};
  if (!c) return ns;
  for (const s of c.schemas || []) ns[s] = {};
  for (const [key, cols] of Object.entries(c.tables || {})) {
    const dot = key.indexOf('.');
    if (dot > 0) {
      const schema = key.slice(0, dot);
      const table = key.slice(dot + 1);
      const sub = (ns[schema] && !Array.isArray(ns[schema]) ? ns[schema] : (ns[schema] = {})) as Record<string, string[]>;
      sub[table] = cols || [];
    } else if (!(key in ns)) {
      ns[key] = cols || [];
    }
  }
  return ns;
}

const language = new Compartment();
const dialects = new WeakMap<EditorView, Dialect>();
const sqlLang = (c: Completion | null, dialect: Dialect) =>
  sql({ dialect: dialect === 'mysql' ? MySQL : dialect === 'oracle' ? PLSQL : PostgreSQL, schema: completionSchema(c), upperCaseKeywords: true });

export function setCompletion(view: EditorView, c: Completion | null) {
  view.dispatch({ effects: language.reconfigure(sqlLang(c, dialects.get(view) || 'postgres')) });
}

export interface EditorCommands {
  run: () => void;
  runAll: () => void;
  explain: () => void;
}

export function createEditor(parent: HTMLElement, doc: string, cmds: { current: EditorCommands }, dialect: Dialect = 'postgres'): EditorView {
  const run = (f: keyof EditorCommands) => () => {
    cmds.current[f]();
    return true;
  };
  const extensions: Extension[] = [
    Prec.highest(
      keymap.of([
        { key: 'Mod-Enter', run: run('run') },
        { key: 'Shift-Mod-Enter', run: run('runAll') },
        { key: 'Alt-Shift-e', run: run('explain') },
      ]),
    ),
    basicSetup,
    keymap.of([indentWithTab]),
    language.of(sqlLang(null, dialect)),
    theme,
    syntaxHighlighting(highlight),
    marks,
    EditorState.tabSize.of(2),
  ];
  const view = new EditorView({ parent, state: EditorState.create({ doc, extensions }) });
  dialects.set(view, dialect);
  return view;
}

/** Range of the execution mark now (it follows the edits made while the statement runs). */
export const execRange = (view: EditorView): MarkRange | null => view.state.field(marks).exec;

/** Marks an error at a document offset (the word starting there) and moves the cursor to it. */
export function markError(view: EditorView, offset: number) {
  const doc = view.state.doc;
  const from = Math.max(0, Math.min(offset, doc.length));
  const rest = doc.sliceString(from, Math.min(doc.length, from + 200));
  const m = /^("(?:[^"]|"")*"|[\w$.]+|\S)/.exec(rest);
  const to = from + (m ? m[0].length : 0);
  view.dispatch({ effects: [setErrorMark.of({ from, to }), EditorView.scrollIntoView(from, { y: 'center' })], selection: { anchor: from } });
}
