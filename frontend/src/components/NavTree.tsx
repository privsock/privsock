import { KeyboardEvent, useEffect, useId, useRef } from 'react';
import { ChevronRight, Clock, Folder, FolderOpen, HardDrive, ShieldCheck, Star } from 'lucide-react';
import type { Connection } from '../api';
import { FolderIcon, FolderNode, TreeNode, visibleRows } from '../tree';
import { ConnRowBody, connRowTitle } from './ConnRow';
import { t } from '../i18n';
import { treeNavKey } from './treeNav';

/** Where a context menu opens: a mouse event, or a point under a row (keyboard). */
export interface MenuAnchor {
  clientX: number;
  clientY: number;
  preventDefault: () => void;
}

interface Props {
  nodes: FolderNode[];
  expanded: Set<string>;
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
  const { nodes, expanded, forceOpen, selectedId, onToggle, onSelect, onOpen, onContextMenu, activeSessions, connecting } = props;
  const rows = visibleRows(nodes, expanded, forceOpen);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    ref.current?.querySelector('.tree-row.selected')?.scrollIntoView({ block: 'nearest' });
  }, [selectedId]);

  const rowId = useId();
  const navRows = rows.map((r) => ({ id: r.node.id, depth: r.depth }));
  const idx = rows.findIndex((r) => r.node.id === selectedId);
  const isOpen = (id: string) => forceOpen || expanded.has(id);

  const menuAt = (i: number) => {
    const el = ref.current?.querySelector<HTMLElement>(`[data-row="${i}"]`);
    const r = el?.getBoundingClientRect();
    if (r) onContextMenu({ clientX: r.left + 40, clientY: r.bottom, preventDefault: () => {} }, rows[i].node);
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
      collapsible: () => !forceOpen,
      toggle: (id, open) => {
        if (open !== expanded.has(id)) onToggle(id);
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
      {rows.map(({ node, depth }, i) => {
        const selected = node.id === selectedId;
        const aria = { id: `${rowId}-${i}`, 'data-row': i, role: 'treeitem', 'aria-level': depth + 1, 'aria-selected': selected };
        if (node.kind === 'folder') {
          const open = forceOpen || expanded.has(node.id);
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
      {rows.length === 0 && <div className="tree-empty">{t('tree.no_entries')}</div>}
    </div>
  );
}
