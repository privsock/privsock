import { DragEvent, KeyboardEvent, MouseEvent, useEffect, useId, useMemo, useRef, useState } from 'react';
import { ChevronRight, CircleOff } from 'lucide-react';
import type { Connection, CustomView } from '../../api';
import { useAsk } from '../../components/Ask';
import { ConnRowBody, connRowTitle } from '../../components/ConnRow';
import type { MenuItem } from '../../components/ContextMenu';
import { treeNavKey } from '../../components/treeNav';
import { t } from '../../i18n';
import { sectionMenu, viewItemMenu } from './menus';
import {
  addSection,
  dropItem,
  dropSection,
  moveItem,
  moveSection,
  missingLabel,
  removeItem,
  removeSection,
  renameSection,
  sectionRowId,
  toggleSection,
  ViewRow,
  viewRows,
} from './viewModel';
import './views.css';

/** In-page drags of the view rows. */
const ITEM_DRAG = 'application/x-privsock-view-item';
const SECTION_DRAG = 'application/x-privsock-view-section';

type Ask = ReturnType<typeof useAsk>;

/** Asks for the name of a new section (null: canceled). */
export const askSectionName = (ask: Ask, title: string, initial = '') =>
  ask.prompt({ title, label: t('views.section_name'), initial, confirmLabel: t('common.submit') });

/**
 * Asks for a name and adds a section to the view (after the section `after`,
 * at the end by default), as the view is once answered (latest(): it may have
 * changed during the question, e.g. a save answered).
 */
export async function promptAddSection(ask: Ask, latest: () => CustomView | undefined, onChange: (v: CustomView) => void, after?: string) {
  const name = await askSectionName(ask, t('views.add_section_title'));
  const v = latest();
  if (name && v) onChange(addSection(v, name, after).view);
}

export interface ViewListProps {
  view: CustomView;
  connections: Connection[];
  /** The inventory is loading: unknown connections are not reported unavailable yet. */
  loading: boolean;
  query: string;
  selectedId: string | null;
  activeSessions: Set<string>;
  connecting: Set<string>;
  onSelect: (id: string) => void;
  onOpen: (c: Connection) => void;
  /** A change of the view (order, sections), to save. */
  onChange: (v: CustomView) => void;
  /** Connection menu of a row (shared with the tree). */
  connectionMenu: (c: Connection) => MenuItem[];
  openMenu: (x: number, y: number, items: MenuItem[]) => void;
}

type Drop = { row: string; side: 'before' | 'after' | 'into' };

/**
 * A custom view in the sidebar: its sections and connections in their
 * manual order. Same keyboard as the tree, plus Alt+↑/↓ (move the selected
 * connection) and Alt+Shift+↑/↓ (move its section); rows are reordered by
 * drag and drop.
 */
export function ViewList(props: ViewListProps) {
  const { view, connections, loading, query, selectedId, activeSessions, connecting, onSelect, onOpen, connectionMenu, openMenu } = props;
  // The view as it is now (after a question: it may have changed meanwhile).
  const latest = useRef(view);
  latest.current = view;
  // Only real changes are saved (an impossible move returns the same view).
  const onChange = (next: CustomView) => next !== latest.current && props.onChange(next);
  const ask = useAsk();
  const byId = useMemo(() => new Map(connections.map((c) => [c.id, c])), [connections]);
  const rows = useMemo(() => viewRows(view, byId, query), [view, byId, query]);
  const ref = useRef<HTMLDivElement>(null);
  const rowId = useId();
  const drag = useRef<{ kind: 'item' | 'section'; id: string } | null>(null);
  const [drop, setDrop] = useState<Drop | null>(null);

  useEffect(() => {
    ref.current?.querySelector('.tree-row.selected')?.scrollIntoView?.({ block: 'nearest' });
  }, [selectedId, view]);

  const idx = rows.findIndex((r) => r.id === selectedId);
  const sectionOf = (r: ViewRow) => view.sections.find((s) => s.id === (r.kind === 'section' ? r.section.id : r.sectionId));

  // ---------------------------------------------------------------- menus
  const sectionActions = {
    toggle: (s: { id: string }) => onChange(toggleSection(view, s.id)),
    rename: async (s: { id: string; name: string }) => {
      const name = await askSectionName(ask, t('views.rename_section_title'), s.name);
      if (name) onChange(renameSection(latest.current, s.id, name));
    },
    add: (after: { id: string }) => promptAddSection(ask, () => latest.current, onChange, after.id),
    move: (s: { id: string }, delta: -1 | 1) => onChange(moveSection(view, s.id, delta)),
    remove: (s: { id: string }) => onChange(removeSection(view, s.id)),
  };
  const itemActions = {
    move: (id: string, delta: -1 | 1) => onChange(moveItem(view, id, delta)),
    remove: (id: string) => onChange(removeItem(view, id)),
  };
  const menuItems = (r: ViewRow): MenuItem[] =>
    r.kind === 'section' ? sectionMenu(view, r.section, sectionActions) : viewItemMenu(view, r.id, r.conn ? connectionMenu(r.conn) : [], itemActions);

  const onRowMenu = (e: MouseEvent, r: ViewRow) => {
    e.preventDefault();
    e.stopPropagation();
    onSelect(r.id);
    openMenu(e.clientX, e.clientY, menuItems(r));
  };
  const menuAt = (i: number) => {
    const r = ref.current?.querySelector<HTMLElement>(`[data-row="${i}"]`)?.getBoundingClientRect();
    if (r && rows[i]) openMenu(r.left + 40, r.bottom, menuItems(rows[i]));
  };

  // ---------------------------------------------------------------- keyboard
  const onKey = (e: KeyboardEvent) => {
    const cur = idx >= 0 ? rows[idx] : null;
    if (e.altKey && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) {
      e.preventDefault();
      if (!cur) return;
      const delta = e.key === 'ArrowUp' ? -1 : 1;
      if (e.shiftKey) {
        const s = sectionOf(cur);
        if (s) onChange(moveSection(view, s.id, delta));
      } else if (cur.kind === 'item') onChange(moveItem(view, cur.id, delta));
      return;
    }
    const used = treeNavKey(
      e,
      rows.map((r) => ({ id: r.id, depth: r.kind === 'item' ? r.depth : 0 })),
      selectedId,
      {
        select: onSelect,
        expandable: (id) => rows.find((r) => r.id === id)?.kind === 'section',
        isOpen: (id) => rows.some((r) => r.id === id && r.kind === 'section' && r.open),
        collapsible: () => !query,
        toggle: (id, open) => {
          const r = rows.find((x) => x.id === id);
          if (r?.kind === 'section') onChange(toggleSection(view, r.section.id, !open));
        },
        menu: () => menuAt(idx),
      },
    );
    if (!used) {
      if (e.key !== 'Enter' || !cur) return;
      if (cur.kind === 'item') {
        if (cur.conn) onOpen(cur.conn);
      } else if (!query) onChange(toggleSection(view, cur.section.id));
    }
    e.preventDefault();
  };

  // ---------------------------------------------------------------- drag and drop
  const startDrag = (e: DragEvent, kind: 'item' | 'section', id: string) => {
    drag.current = { kind, id };
    e.dataTransfer.setData(kind === 'item' ? ITEM_DRAG : SECTION_DRAG, id);
    e.dataTransfer.effectAllowed = 'move';
  };
  const dragKind = (e: DragEvent) =>
    e.dataTransfer.types.includes(ITEM_DRAG) ? 'item' : e.dataTransfer.types.includes(SECTION_DRAG) ? 'section' : null;
  const half = (e: DragEvent) => {
    const r = e.currentTarget.getBoundingClientRect();
    return e.clientY < r.top + r.height / 2 ? 'before' : 'after';
  };
  const overRow = (e: DragEvent, r: ViewRow) => {
    const kind = dragKind(e);
    if (!kind || (kind === 'section' && r.kind !== 'section')) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    const side = r.kind === 'section' && kind === 'item' ? 'into' : half(e);
    setDrop((d) => (d?.row === r.id && d.side === side ? d : { row: r.id, side }));
  };
  const dropOn = (e: DragEvent, r: ViewRow) => {
    e.preventDefault();
    const d = drag.current;
    const side = drop?.row === r.id ? drop.side : half(e);
    setDrop(null);
    drag.current = null;
    if (!d) return;
    if (d.kind === 'item') {
      if (r.kind === 'section') return onChange(dropItem(view, d.id, r.section.id, r.section.items.find((x) => x !== d.id)));
      const items = view.sections.find((s) => s.id === r.sectionId)?.items ?? [];
      const before = side === 'before' ? r.id : items[items.indexOf(r.id) + 1];
      return onChange(dropItem(view, d.id, r.sectionId, before));
    }
    if (r.kind !== 'section') return;
    const i = view.sections.findIndex((s) => s.id === r.section.id);
    const before = side === 'before' ? r.section.id : view.sections[i + 1]?.id;
    onChange(dropSection(view, d.id, before));
  };
  const dndProps = (r: ViewRow, kind: 'item' | 'section', id: string) => ({
    draggable: true,
    onDragStart: (e: DragEvent) => startDrag(e, kind, id),
    onDragOver: (e: DragEvent) => overRow(e, r),
    onDragLeave: () => setDrop((d) => (d?.row === r.id ? null : d)),
    onDrop: (e: DragEvent) => dropOn(e, r),
    onDragEnd: () => {
      drag.current = null;
      setDrop(null);
    },
  });
  const dropClass = (r: ViewRow) => (drop?.row === r.id ? `drop-${drop.side}` : '');

  return (
    <div
      className="tree view-list"
      tabIndex={0}
      ref={ref}
      role="tree"
      aria-label={t('views.view_label', { name: view.name })}
      aria-activedescendant={idx >= 0 ? `${rowId}-${idx}` : undefined}
      onKeyDown={onKey}
      onContextMenu={(e) => e.target === e.currentTarget && e.preventDefault()}
    >
      {rows.map((r, i) => {
        const selected = r.id === selectedId;
        const aria = { id: `${rowId}-${i}`, 'data-row': i, role: 'treeitem', 'aria-selected': selected };
        if (r.kind === 'section') {
          return (
            <div
              key={r.id}
              {...aria}
              aria-level={1}
              aria-expanded={r.open}
              className={`tree-row folder view-section ${selected ? 'selected' : ''} ${dropClass(r)}`}
              style={{ paddingLeft: 8 }}
              onClick={() => onSelect(r.id)}
              onDoubleClick={() => !query && onChange(toggleSection(view, r.section.id))}
              onContextMenu={(e) => onRowMenu(e, r)}
              {...dndProps(r, 'section', r.section.id)}
            >
              <span
                className={`chevron ${r.open ? 'open' : ''}`}
                onClick={(e) => {
                  e.stopPropagation();
                  if (!query) onChange(toggleSection(view, r.section.id));
                }}
              >
                <ChevronRight size={14} />
              </span>
              <span className={`tree-label ${r.section.name ? '' : 'view-untitled'}`}>{r.section.name || t('views.untitled_section')}</span>
              <span className="tree-count">{r.count}</span>
            </div>
          );
        }
        const c = r.conn;
        const common = {
          ...aria,
          'aria-level': r.depth + 1,
          style: { paddingLeft: r.depth ? 26 : 8 },
          onClick: () => onSelect(r.id),
          onContextMenu: (e: MouseEvent) => onRowMenu(e, r),
          ...dndProps(r, 'item', r.id),
        };
        if (!c) {
          return (
            <div key={r.id} {...common} aria-disabled className={`tree-row conn view-item missing ${selected ? 'selected' : ''} ${dropClass(r)}`} title={r.id}>
              <CircleOff size={14} className="view-missing-icon" aria-hidden="true" />
              <span className="tree-label">{missingLabel(r.id)}</span>
              {!loading && <span className="view-missing-tag">{t('views.unavailable')}</span>}
            </div>
          );
        }
        return (
          <div
            key={r.id}
            {...common}
            aria-busy={connecting.has(c.id) || undefined}
            className={`tree-row conn view-item ${selected ? 'selected' : ''} ${dropClass(r)}`}
            onDoubleClick={() => onOpen(c)}
            title={connRowTitle(c)}
          >
            <ConnRowBody conn={c} busy={connecting.has(c.id)} live={activeSessions.has(c.id)} />
          </div>
        );
      })}
      {rows.length === 0 && <div className="tree-empty">{query ? t('tree.no_entries') : t('views.empty_view')}</div>}
    </div>
  );
}
