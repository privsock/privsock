import { MouseEvent as ReactMouseEvent, useEffect, useMemo, useState } from 'react';
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, FileIcon, Folder, FolderPlus, HardDrive, Home, Link2, RefreshCw, Server, XCircle } from 'lucide-react';
import type { FileEntry, FileSide } from '../api';
import { IconButton } from '../components/IconButton';
import { isFileDrag } from '../filedrop';
import { t } from '../i18n';
import { ariaShortcut, shortcutLabel } from '../shortcuts';
import { formatDate, formatSize } from './format';
import { clickSelection, PaneState, selectOne, Sort, SortKey, sortEntries, stepFrom, targetPaths } from './selection';

/** In-page drag of pane entries. */
const DRAG_TYPE = 'application/x-pam-files';

interface PaneProps {
  side: FileSide;
  tabId: string;
  state: PaneState;
  enabled: boolean;
  onLoad: (dir: string) => void;
  onRefresh: () => void;
  onMkdir: () => void;
  onSelect: (f: (p: PaneState) => PaneState) => void;
  onOpen: (e: FileEntry) => void;
  onMenu: (ev: ReactMouseEvent, e?: FileEntry) => void;
  onDelete: (paths: string[]) => void;
  onRename: (e: FileEntry) => void;
  onTransfer: (paths: string[]) => void;
  onDropEntries: (from: FileSide, paths: string[], destDir: string) => void;
}

/**
 * One side of the file transfer tab (this computer or the server): tools,
 * path field, sortable list with multiple selection, keyboard, drag and drop
 * (in-page between the panes; system files on the remote pane through
 * useFileDrop).
 */
export default function FilePane(p: PaneProps) {
  const { listing, loading, error, selected } = p.state;
  const [sort, setSort] = useState<Sort>({ key: 'name', asc: true });
  const [pathInput, setPathInput] = useState('');
  const [dropHere, setDropHere] = useState<string | null>(null); // folder path or "." for the pane
  const [home, setHome] = useState('');

  useEffect(() => {
    setPathInput(listing?.path || '');
    if (listing && !home) setHome(listing.path);
  }, [listing?.path]);

  const entries = useMemo(() => sortEntries(listing?.entries || [], sort), [listing, sort]);

  const click = (e: ReactMouseEvent, entry: FileEntry) => {
    p.onSelect((s) => clickSelection(s, entries, entry.path, { shift: e.shiftKey, toggle: e.metaKey || e.ctrlKey }));
  };

  const key = (e: React.KeyboardEvent) => {
    if ((e.target as HTMLElement).tagName === 'INPUT') return;
    const sel = [...selected];
    const first = entries.find((x) => selected.has(x.path));
    if (e.key === 'Enter' && first) {
      e.preventDefault();
      p.onOpen(first);
    } else if ((e.key === 'Delete' || (e.key === 'Backspace' && (e.metaKey || e.ctrlKey))) && sel.length) {
      e.preventDefault();
      p.onDelete(sel);
    } else if (e.key === 'Backspace' && listing?.parent) {
      e.preventDefault();
      p.onLoad(listing.parent);
    } else if (e.key === 'F2' && first) {
      e.preventDefault();
      p.onRename(first);
    } else if (e.key === 'F5') {
      // The pane's refresh, not the application's (inventory reload).
      e.preventDefault();
      e.stopPropagation();
      p.onRefresh();
    } else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'a') {
      e.preventDefault();
      p.onSelect((s) => ({ ...s, selected: new Set(entries.map((x) => x.path)) }));
    } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      const next = stepFrom(entries, first, e.key === 'ArrowDown' ? 1 : -1);
      if (next) p.onSelect((s) => selectOne(s, next.path));
    }
  };

  // In-page drag between the panes.
  const dragStart = (e: React.DragEvent, entry: FileEntry) => {
    const paths = targetPaths(selected, entry);
    if (!selected.has(entry.path)) p.onSelect((s) => selectOne(s, entry.path));
    e.dataTransfer.setData(DRAG_TYPE, JSON.stringify({ tabId: p.tabId, side: p.side, paths }));
    e.dataTransfer.effectAllowed = 'copy';
  };
  const acceptDrag = (e: React.DragEvent) => {
    if (isFileDrag(e)) return p.side === 'remote' && p.enabled;
    return e.dataTransfer.types.includes(DRAG_TYPE) && p.enabled;
  };
  const dragOver = (e: React.DragEvent, folder?: string) => {
    if (!acceptDrag(e)) return;
    e.preventDefault();
    e.stopPropagation();
    e.dataTransfer.dropEffect = 'copy';
    setDropHere(folder || '.');
  };
  const drop = (e: React.DragEvent, folder?: string) => {
    setDropHere(null);
    const raw = e.dataTransfer.getData(DRAG_TYPE);
    if (!raw) return; // system files: handled by useFileDrop
    e.preventDefault();
    e.stopPropagation();
    const d = JSON.parse(raw) as { tabId: string; side: FileSide; paths: string[] };
    if (d.tabId !== p.tabId || d.side === p.side || !listing) return;
    p.onDropEntries(d.side, d.paths, folder || listing.path);
  };

  const sortBy = (k: SortKey) => setSort((s) => ({ key: k, asc: s.key === k ? !s.asc : true }));
  const arrow = (k: SortKey) => (sort.key === k ? (sort.asc ? <ArrowUp size={14} /> : <ArrowDown size={14} />) : null);
  const title = p.side === 'local' ? t('sftp.computer') : t('sftp.server');
  const transferLabel = p.side === 'local' ? t('sftp.upload_selection_to_server') : t('sftp.download_selection');

  return (
    <div
      className={`file-pane ${dropHere === '.' ? 'drop-active' : ''}`}
      tabIndex={0}
      onKeyDown={key}
      data-drop={`sftp:${p.tabId}:${p.side}`}
      data-file-drop-target
      onDragOver={(e) => dragOver(e)}
      onDragLeave={(e) => !e.currentTarget.contains(e.relatedTarget as Node) && setDropHere(null)}
      onDrop={(e) => drop(e)}
      onContextMenu={(e) => p.enabled && p.onMenu(e)}
      onMouseDown={(e) => e.target === e.currentTarget && p.onSelect((s) => ({ ...s, selected: new Set() }))}
    >
      <div className="pane-header">
        <span className={`pane-title ${p.side}`}>
          {p.side === 'local' ? <HardDrive size={14} /> : <Server size={14} />}
          {title}
        </span>
        <div className="pane-tools">
          <IconButton small icon={<ArrowUp size={14} />} label={t('sftp.parent_folder')} disabled={!listing?.parent || !p.enabled} onClick={() => listing && p.onLoad(listing.parent)} />
          <IconButton small icon={<Home size={14} />} label={t('sftp.start_folder')} disabled={!home || !p.enabled} onClick={() => p.onLoad(home)} />
          <IconButton
            small
            icon={<RefreshCw size={14} className={loading ? 'spin' : ''} />}
            label={t('common.refresh')}
            shortcut={shortcutLabel('F5')}
            keyShortcuts={ariaShortcut('F5')}
            disabled={!p.enabled}
            onClick={p.onRefresh}
          />
          <IconButton small icon={<FolderPlus size={14} />} label={t('sftp.new_folder')} disabled={!listing || !p.enabled} onClick={p.onMkdir} />
          <IconButton
            small
            icon={p.side === 'local' ? <ArrowRight size={14} /> : <ArrowLeft size={14} />}
            label={transferLabel}
            disabled={!selected.size || !p.enabled}
            onClick={() => p.onTransfer([...selected])}
          />
        </div>
      </div>
      <input
        className="pane-path"
        value={pathInput}
        disabled={!p.enabled}
        onChange={(e) => setPathInput(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter') p.onLoad(pathInput.trim());
          if (e.key === 'Escape') setPathInput(listing?.path || '');
        }}
        spellCheck={false}
      />
      <div className="file-head">
        <button onClick={() => sortBy('name')}>{t('common.name')} {arrow('name')}</button>
        <button onClick={() => sortBy('size')}>{t('sftp.size')} {arrow('size')}</button>
        <button onClick={() => sortBy('modTime')}>{t('sftp.modified')} {arrow('modTime')}</button>
        {p.side === 'remote' && <span>{t('sftp.permissions')}</span>}
      </div>
      {/* A list of selectable entries; the keys are handled by the pane, which has the focus. */}
      <div
        className={`file-list ${p.side}`}
        role="listbox"
        aria-label={title}
        aria-multiselectable="true"
        onMouseDown={(e) => e.target === e.currentTarget && p.onSelect((s) => ({ ...s, selected: new Set() }))}
      >
        {error && (
          <div className="pane-error" role="alert">
            <XCircle size={14} /> {error}
          </div>
        )}
        {listing?.parent && (
          <div className="file-row parent" role="option" aria-selected={false} aria-label={t('sftp.parent_folder')} onDoubleClick={() => p.onLoad(listing.parent)}>
            <span className="file-name"><Folder size={14} className="file-icon dir" /> ..</span>
          </div>
        )}
        {entries.map((e) => (
          <div
            key={e.path}
            className={`file-row ${selected.has(e.path) ? 'selected' : ''} ${dropHere === e.path ? 'drop-active' : ''}`}
            role="option"
            aria-selected={selected.has(e.path)}
            data-path={e.path}
            data-dir={e.dir ? '1' : undefined}
            draggable={p.enabled}
            onDragStart={(ev) => dragStart(ev, e)}
            onDragOver={e.dir ? (ev) => dragOver(ev, e.path) : undefined}
            onDrop={e.dir ? (ev) => drop(ev, e.path) : undefined}
            onClick={(ev) => click(ev, e)}
            onDoubleClick={() => p.enabled && p.onOpen(e)}
            onContextMenu={(ev) => p.enabled && p.onMenu(ev, e)}
          >
            <span className="file-name" title={e.name}>
              {e.dir ? <Folder size={14} className="file-icon dir" /> : <FileIcon size={14} className="file-icon" />}
              <span className="file-label">{e.name}</span>
              {e.link && <Link2 size={14} className="muted" />}
            </span>
            <span className="file-size">{e.dir ? '' : formatSize(e.size)}</span>
            <span className="file-date">{formatDate(e.modTime)}</span>
            {p.side === 'remote' && <span className="file-mode">{e.mode}</span>}
          </div>
        ))}
        {listing && !entries.length && !error && <div className="pane-empty muted">{t('sftp.empty_folder')}</div>}
      </div>
      <div className="pane-footer muted">
        {selected.size
          ? t('sftp.selected_item_s', { selected: selected.size, count: entries.length })
          : t('sftp.item_s', { count: entries.length })}
      </div>
    </div>
  );
}
