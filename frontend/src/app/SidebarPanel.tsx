// Navigation sidebar: custom views bar, search, inventory banner, then the
// tree or the current custom view; its splitter (mouse and keyboard).
import { KeyboardEvent, MouseEvent as ReactMouseEvent, RefObject, useState } from 'react';
import type { Connection } from '../api';
import type { MenuItem } from '../components/ContextMenu';
import NavTree, { MenuAnchor } from '../components/NavTree';
import { useDragResize } from '../components/useDragResize';
import { t } from '../i18n';
import type { FolderNode, TreeNode, View } from '../tree';
import { InventoryError, SearchBox, TreeSkeleton } from './Sidebar';
import type { ViewsState } from './views/useViews';
import { ViewList } from './views/ViewList';
import { ViewsBar } from './views/ViewsBar';

const WIDTH = 300;
const MIN = 220;
const MAX = 560;

export interface SidebarPanelProps {
  views: ViewsState;
  connections: Connection[];
  tree: FolderNode[];
  loading: boolean;
  inventoryError: string;
  onRetry: () => void;
  searchRef: RefObject<HTMLInputElement | null>;
  query: string;
  onQuery: (q: string) => void;
  view: View;
  onView: (v: View) => void;
  expanded: Set<string>;
  onToggle: (id: string) => void;
  selectedId: string | null;
  /** Selects a node: its detail shows in the dashboard. */
  onSelect: (id: string) => void;
  activeSessions: Set<string>;
  connecting: Set<string>;
  onOpen: (c: Connection) => void;
  connectionMenu: (c: Connection) => MenuItem[];
  onTreeMenu: (e: MenuAnchor, node: TreeNode) => void;
  openMenu: (x: number, y: number, items: MenuItem[]) => void;
}

export default function SidebarPanel(p: SidebarPanelProps) {
  const [width, setWidth] = useState(WIDTH);
  const clamp = (w: number) => Math.max(MIN, Math.min(MAX, w));
  const drag = useDragResize();
  const startResize = (e: ReactMouseEvent) => {
    const startX = e.clientX;
    const startW = width;
    drag(e, (ev) => setWidth(clamp(startW + ev.clientX - startX)));
  };
  // From the keyboard, like the tile splitters: arrows move it, Enter resets it.
  const keyResize = (e: KeyboardEvent) => {
    if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') setWidth((w) => clamp(w + (e.key === 'ArrowRight' ? 20 : -20)));
    else if (e.key === 'Enter') setWidth(WIDTH);
    else return;
    e.preventDefault();
  };
  const unsure = p.loading || !!p.inventoryError;
  return (
    <>
      <aside className="sidebar" style={{ width }}>
        <ViewsBar views={p.views} connections={p.connections} unsure={unsure} />
        <SearchBox inputRef={p.searchRef} query={p.query} onQuery={p.onQuery} view={p.view} onView={p.onView} filters={!p.views.current} />
        {p.inventoryError && <InventoryError message={p.inventoryError} onRetry={p.onRetry} />}
        {p.loading && p.connections.length === 0 ? (
          <TreeSkeleton />
        ) : p.views.current ? (
          <ViewList
            view={p.views.current}
            connections={p.connections}
            loading={unsure}
            query={p.query}
            selectedId={p.selectedId}
            activeSessions={p.activeSessions}
            connecting={p.connecting}
            onSelect={p.onSelect}
            onOpen={p.onOpen}
            onChange={p.views.update}
            connectionMenu={p.connectionMenu}
            openMenu={p.openMenu}
          />
        ) : (
          <NavTree
            nodes={p.tree}
            expanded={p.expanded}
            forceOpen={!!p.query || p.view !== 'all'}
            selectedId={p.selectedId}
            activeSessions={p.activeSessions}
            connecting={p.connecting}
            onToggle={p.onToggle}
            onSelect={(node) => p.onSelect(node.id)}
            onOpen={p.onOpen}
            onContextMenu={p.onTreeMenu}
          />
        )}
      </aside>
      <div
        className="splitter"
        role="separator"
        aria-orientation="vertical"
        aria-label={t('app.resize_sidebar')}
        aria-valuenow={width}
        aria-valuemin={MIN}
        aria-valuemax={MAX}
        tabIndex={0}
        onMouseDown={startResize}
        onKeyDown={keyResize}
      />
    </>
  );
}
