import { KeyboardEvent, MouseEvent, useEffect, useRef } from 'react';
import { ChevronRight, Clock, Folder, FolderOpen, HardDrive, ShieldCheck, Star } from 'lucide-react';
import type { Connection } from '../api';
import { FolderIcon, FolderNode, TreeNode, visibleRows } from '../tree';
import { ProtocolIcon } from './icons';
import { t } from '../i18n';

interface Props {
  nodes: FolderNode[];
  expanded: Set<string>;
  forceOpen: boolean;
  selectedId: string | null;
  activeSessions: Set<string>;
  onToggle: (id: string) => void;
  onSelect: (node: TreeNode) => void;
  onOpen: (conn: Connection) => void;
  onContextMenu: (e: MouseEvent, node: TreeNode) => void;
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
  const { nodes, expanded, forceOpen, selectedId, onToggle, onSelect, onOpen, onContextMenu, activeSessions } = props;
  const rows = visibleRows(nodes, expanded, forceOpen);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    ref.current?.querySelector('.tree-row.selected')?.scrollIntoView({ block: 'nearest' });
  }, [selectedId]);

  const onKey = (e: KeyboardEvent) => {
    const idx = rows.findIndex((r) => r.node.id === selectedId);
    const cur = idx >= 0 ? rows[idx].node : null;
    switch (e.key) {
      case 'ArrowDown':
        e.preventDefault();
        if (idx < rows.length - 1) onSelect(rows[idx + 1].node);
        break;
      case 'ArrowUp':
        e.preventDefault();
        if (idx > 0) onSelect(rows[idx - 1].node);
        break;
      case 'ArrowRight':
        if (cur?.kind === 'folder' && !expanded.has(cur.id)) onToggle(cur.id);
        break;
      case 'ArrowLeft':
        if (cur?.kind === 'folder' && expanded.has(cur.id)) onToggle(cur.id);
        break;
      case 'Enter':
        if (cur?.kind === 'conn') onOpen(cur.conn);
        else if (cur?.kind === 'folder') onToggle(cur.id);
        break;
    }
  };

  return (
    <div className="tree" tabIndex={0} onKeyDown={onKey} ref={ref}>
      {rows.map(({ node, depth }) => {
        const selected = node.id === selectedId;
        if (node.kind === 'folder') {
          const open = forceOpen || expanded.has(node.id);
          return (
            <div
              key={node.id}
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
        return (
          <div
            key={node.id + depth}
            className={`tree-row conn ${selected ? 'selected' : ''}`}
            style={{ paddingLeft: 8 + depth * 16 + 18 }}
            onClick={() => onSelect(node)}
            onDoubleClick={() => onOpen(c)}
            onContextMenu={(e) => onContextMenu(e, node)}
            title={`${c.address}${c.targetUser ? ' — ' + c.targetUser : ''}`}
          >
            <ProtocolIcon protocol={c.protocol} size={14} />
            <span className="tree-label">{c.name}</span>
            {c.targetUser && <span className="tree-sub">{c.targetUser}</span>}
            {activeSessions.has(c.id) && <span className="live-dot" title={t('tree.session_opened')} />}
            {c.favorite && <Star size={12} className="fav-star" />}
          </div>
        );
      })}
      {rows.length === 0 && <div className="tree-empty">{t('tree.no_entries')}</div>}
    </div>
  );
}
