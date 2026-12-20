// Detail of a folder in the home tab: its connections.
import { useMemo, useRef } from 'react';
import { Folder } from 'lucide-react';
import type { Connection } from '../../api';
import type { FolderNode } from '../../tree';
import { folderConnections } from '../../tree';
import { t } from '../../i18n';
import { rowOffsets, useVirtualRows } from '../useVirtualRows';
import { DashboardProps, DashRow } from './parts';

export default function FolderDetail({ f, p }: { f: FolderNode; p: DashboardProps }) {
  const list = folderConnections(f);
  return (
    <div className="dashboard detail">
      <div className="detail-head">
        <span className="folder-badge" aria-hidden="true">
          <Folder size={20} />
        </span>
        <div className="detail-title">
          <h2>{f.name}</h2>
          <div className="muted">{list.length > 1 ? t('common.entries', { n: list.length }) : t('dashboard.entry', { n: list.length })}</div>
        </div>
      </div>
      {list.length === 0 ? <p className="muted">{t('dashboard.folder_empty')}</p> : <FolderRows list={list} p={p} />}
    </div>
  );
}

// Height of a connection row (styles.css .conn-row): only the rows in view
// are rendered (a folder may hold tens of thousands of accounts).
const CONN_ROW_HEIGHT = 32;

/** A folder's connections, rendered as they scroll into view. */
function FolderRows({ list, p }: { list: Connection[]; p: DashboardProps }) {
  const ref = useRef<HTMLUListElement>(null);
  const offsets = useMemo(() => rowOffsets(list.length, () => CONN_ROW_HEIGHT), [list.length]);
  const { from, to } = useVirtualRows(ref, offsets);
  return (
    <ul className="row-list" ref={ref}>
      <li style={{ height: offsets[from] }} aria-hidden="true" />
      {list.slice(from, to).map((x) => (
        <DashRow
          key={x.id}
          c={x}
          busy={p.connecting.has(x.id)}
          onActivate={() => p.onSelect(x.id)}
          onOpen={() => p.onConnect(x)}
          onMenu={(e) => p.onRowMenu(e, x)}
        />
      ))}
      <li style={{ height: offsets[list.length] - offsets[to] }} aria-hidden="true" />
    </ul>
  );
}
