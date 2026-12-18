import { KeyboardEvent, useEffect, useId, useMemo, useRef, useState } from 'react';
import { ChevronRight, Clock, Folder, FolderOpen, HardDrive, ShieldCheck, Star } from 'lucide-react';
import type { Connection } from '../api';
import { FolderIcon, FolderNode, TreeNode, visibleRows } from '../tree';
import { ConnRowBody, connRowTitle } from './ConnRow';
import { t } from '../i18n';
import { treeNavKey } from './treeNav';
import { rowOffsets, useVirtualRows } from './useVirtualRows';

// Row heights (styles.css: .tree-row 28 px, a root folder 4 px more of margin):
// only the rows in view are rendered (inventories of tens of thousands of accounts).
const ROW_HEIGHT = 28;
const ROOT_HEIGHT = 32;

/** Where a context menu opens: a mouse event, or a point under a row (keyboard). */
export interface MenuAnchor {
  clientX: number;
  clientY: number;
  preventDefault: () => void;
}

interface Props {
  nodes: FolderNode[];
  expanded: Set<string>;
  /** Every folder open (a search): they can still be collapsed, until the search ends. */
  forceOpen: boolean;
  selectedId: string | null;
  activeSessions: Set<string>;
  /** Connections being opened: a spinner on their row. */
  connecting?: Set<string>;
  onToggle: (id: string) => void;
  onSelect: (node: TreeNode) => void;
  onOpen: (conn: Connection) => void;
  onContextMenu: (e: MenuAnchor, node: TreeNode) => void;
}

function FolderGlyph({ icon, open }: { icon: FolderIcon; open: boolean }) {
  switch (icon) {
    case 'pam':
      return <ShieldCheck size={16} className="folder-glyph pam" />;
    case 'local':
      return <HardDrive size={16} className="folder-glyph local" />;
    case 'star':
      return <Star size={16} className="folder-glyph star" />;
    case 'clock':
      return <Clock size={16} className="folder-glyph clock" />;
    default:
      return open ? <FolderOpen size={16} className="folder-glyph" /> : <Folder size={16} className="folder-glyph" />;
  }
}

export default function NavTree(props: Props) {
  const { nodes, expanded, forceOpen, selectedId, onSelect, onOpen, onContextMenu, activeSessions, connecting } = props;
  // Folders collapsed during a search (all open otherwise): forgotten when it ends.
  const [collapsed, setCollapsed] = useState<Set<string>>(() => new Set());
  useEffect(() => {
    if (!forceOpen) setCollapsed(new Set());
  }, [forceOpen]);
  const onToggle = (id: string) => {
    if (!forceOpen) return props.onToggle(id);
    setCollapsed((s) => {
      const n = new Set(s);
      if (!n.delete(id)) n.add(id);
      return n;
    });
  };
  const rows = useMemo(() => visibleRows(nodes, expanded, forceOpen, collapsed), [nodes, expanded, forceOpen, collapsed]);
  const ref = useRef<HTMLDivElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const offsets = useMemo(() => rowOffsets(rows.length, (i) => (rows[i].depth === 0 && rows[i].node.kind === 'folder' ? ROOT_HEIGHT : ROW_HEIGHT)), [rows]);
  const { from, to } = useVirtualRows(listRef, offsets);

  const rowId = useId();
  const navRows = useMemo(() => rows.map((r) => ({ id: r.node.id, depth: r.depth })), [rows]);
  const idx = rows.findIndex((r) => r.node.id === selectedId);

  // The selected row is scrolled into view (it may not be rendered yet).
  useEffect(() => {
    const sc = ref.current;
    if (!sc || idx < 0) return;
    const top = offsets[idx];
    const bottom = offsets[idx + 1];
    if (top < sc.scrollTop) sc.scrollTop = top;
    else if (sc.clientHeight && bottom > sc.scrollTop + sc.clientHeight) sc.scrollTop = bottom - sc.clientHeight;
  }, [selectedId]);
  const isOpen = (id: string) => (forceOpen ? !collapsed.has(id) : expanded.has(id));

  // Under the row, or at the top of the tree when the row is scrolled out of view (not rendered).
  const menuAt = (i: number) => {
    const el = ref.current?.querySelector<HTMLElement>(`[data-row="${i}"]`);
    const r = el?.getBoundingClientRect();
    const tree = ref.current?.getBoundingClientRect();
    const at = r ? { clientX: r.left + 40, clientY: r.bottom } : tree ? { clientX: tree.left + 40, clientY: tree.top } : null;
    if (at && rows[i]) onContextMenu({ ...at, preventDefault: () => {} }, rows[i].node);
  };

  const onKey = (e: KeyboardEvent) => {
    const cur = idx >= 0 ? rows[idx].node : null;
    const used = treeNavKey(e, navRows, selectedId, {
      select: (id) => {
        const r = rows.find((x) => x.node.id === id);
        if (r) onSelect(r.node);
      },
      expandable: (id) => rows.find((x) => x.node.id === id)?.node.kind === 'folder',
      isOpen,
      collapsible: () => true,
      toggle: (id, open) => {
        if (open !== isOpen(id)) onToggle(id);
      },
      menu: () => menuAt(idx),
    });
    if (!used) {
      if (e.key !== 'Enter' || !cur) return;
      if (cur.kind === 'conn') onOpen(cur.conn);
      else onToggle(cur.id);
    }
    e.preventDefault();
  };

  return (
    <div
      className="tree"
      tabIndex={0}
      onKeyDown={onKey}
      ref={ref}
      role="tree"
      aria-label={t('tree.label')}
      aria-activedescendant={idx >= 0 ? `${rowId}-${idx}` : undefined}
      onContextMenu={(e) => e.target === e.currentTarget && e.preventDefault()}
    >
      <div ref={listRef} className="tree-rows">
        <div style={{ height: offsets[from] }} aria-hidden="true" />
        {rows.slice(from, to).map(({ node, depth }, k) => {
          const i = from + k;
          const selected = node.id === selectedId;
          const aria = {
            id: `${rowId}-${i}`,
            'data-row': i,
            role: 'treeitem',
            'aria-level': depth + 1,
            'aria-selected': selected,
          };
          if (node.kind === 'folder') {
            const open = isOpen(node.id);
            return (
              <div
                key={node.id}
                {...aria}
                aria-expanded={open}
                className={`tree-row folder ${selected ? 'selected' : ''} ${depth === 0 ? 'root' : ''}`}
                style={{ paddingLeft: 8 + depth * 16 }}
                onClick={() => onSelect(node)}
                onDoubleClick={() => onToggle(node.id)}
                onContextMenu={(e) => onContextMenu(e, node)}
              >
                <span
                  className={`chevron ${open ? 'open' : ''}`}
                  onClick={(e) => {
                    e.stopPropagation();
                    onToggle(node.id);
                  }}
                >
                  <ChevronRight size={14} />
                </span>
                <FolderGlyph icon={node.icon} open={open} />
                <span className="tree-label">{node.name}</span>
                <span className="tree-count">{node.count}</span>
              </div>
            );
          }
          const c = node.conn;
          const busy = !!connecting?.has(c.id);
          return (
            <div
              key={node.id + depth}
              {...aria}
              aria-busy={busy || undefined}
              className={`tree-row conn ${selected ? 'selected' : ''}`}
              style={{ paddingLeft: 8 + depth * 16 + 18 }}
              onClick={() => onSelect(node)}
              onDoubleClick={() => onOpen(c)}
              onContextMenu={(e) => onContextMenu(e, node)}
              title={connRowTitle(c)}
            >
              <ConnRowBody conn={c} busy={busy} live={activeSessions.has(c.id)} />
            </div>
          );
        })}
        <div style={{ height: offsets[rows.length] - offsets[to] }} aria-hidden="true" />
      </div>
      {rows.length === 0 && <div className="tree-empty">{t('tree.no_entries')}</div>}
    </div>
  );
}
