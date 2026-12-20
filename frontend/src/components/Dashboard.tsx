import ConnectionDetail from './dashboard/ConnectionDetail';
import FolderDetail from './dashboard/FolderDetail';
import Home from './dashboard/Home';
import type { DashboardProps } from './dashboard/parts';

/**
 * Content of the home tab: the selected connection (or folder), otherwise
 * the open sessions, favourites and recent connections as compact lists.
 */
export default function Dashboard(p: DashboardProps) {
  if (p.selectedConn) return <ConnectionDetail c={p.selectedConn} p={p} />;
  if (p.selectedFolder) return <FolderDetail f={p.selectedFolder} p={p} />;
  return <Home {...p} />;
}
