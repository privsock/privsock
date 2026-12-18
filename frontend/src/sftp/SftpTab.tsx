import { MouseEvent as ReactMouseEvent, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowDown,
  ArrowRight,
  ArrowUp,
  ArrowLeft,
  CheckCircle2,
  Copy,
  ExternalLink,
  FileIcon,
  Folder,
  FolderOpen,
  FolderPlus,
  HardDrive,
  Home,
  Link2,
  Loader2,
  Pencil,
  RefreshCw,
  Server,
  Trash2,
  X,
  XCircle,
} from 'lucide-react';
import { api, errorMessage, FileEntry, FileSide, Listing, Transfer } from '../api';
import { ConnectCard } from '../components/ConnectStepper';
import { connectStages, useTabProgress } from '../components/connectStages';
import ContextMenu, { MenuItem } from '../components/ContextMenu';
import SessionBar from '../components/SessionBar';
import { useAsk } from '../components/Ask';
import { useToast } from '../components/Toasts';
import { runAction } from '../components/runAction';
import { useDragResize } from '../components/useDragResize';
import { isFileDrag, useFileDrop } from '../filedrop';
import { locale, t } from '../i18n';
import { deleteShortcut, shortcutLabel } from '../shortcuts';

/** In-page drag of pane entries. */
const DRAG_TYPE = 'application/x-pam-files';

interface PaneState {
  listing: Listing | null;
  loading: boolean;
  error: string;
  selected: Set<string>;
  anchor: string | null;
}

const emptyPane = (): PaneState => ({ listing: null, loading: false, error: '', selected: new Set(), anchor: null });

type SortKey = 'name' | 'size' | 'modTime';

interface Props {
  tabId: string;
  connectionId: string;
  title: string;
  active: boolean;
  onStatus: (tabId: string, status: string) => void;
}

export default function SftpTab({ tabId, connectionId, title, active, onStatus }: Props) {
  const toast = useToast();
  const ask = useAsk();
  const [status, setStatus] = useState<'connecting' | 'connected' | 'closed'>('connecting');
  const progress = useTabProgress(tabId);
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  const [panes, setPanes] = useState<Record<FileSide, PaneState>>({ local: emptyPane(), remote: emptyPane() });
  const [transfers, setTransfers] = useState<Transfer[]>([]);
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null);
  const [split, setSplit] = useState(50);
  const body = useRef<HTMLDivElement>(null);
  const panesRef = useRef(panes);
  panesRef.current = panes;

  const setPane = (side: FileSide, f: (p: PaneState) => PaneState) => setPanes((all) => ({ ...all, [side]: f(all[side]) }));

  // Per-pane request counter: a slow listing must not replace a newer one.
  const loads = useRef<Record<FileSide, number>>({ local: 0, remote: 0 });

  const load = useCallback(
    async (side: FileSide, dir: string, keepSelection = false) => {
      const req = ++loads.current[side];
      setPane(side, (p) => ({ ...p, loading: true, error: '' }));
      try {
        const listing = await api.filesList(tabId, side, dir);
        if (loads.current[side] !== req) return;
        setPane(side, (p) => {
          const names = new Set((listing.entries || []).map((e) => e.path));
          const selected = keepSelection && p.listing?.path === listing.path ? new Set([...p.selected].filter((x) => names.has(x))) : new Set<string>();
          return { listing, loading: false, error: '', selected, anchor: keepSelection ? p.anchor : null };
        });
      } catch (e) {
        if (loads.current[side] !== req) return;
        setPane(side, (p) => ({ ...p, loading: false, error: errorMessage(e) }));
      }
    },
    [tabId],
  );

  const refresh = useCallback(
    (side: FileSide) => load(side, panesRef.current[side].listing?.path || '', true),
    [load],
  );

  // The local pane does not depend on the connection.
  useEffect(() => {
    load('local', '');
  }, [load]);

  // Tab closed: a session whose opening answers afterwards is closed then
  // (the backend registers it only when SFTPOpen returns).
  const gone = useRef(false);
  useEffect(() => {
    gone.current = false;
    return () => {
      gone.current = true;
      api.sftpClose(tabId).catch(() => {});
    };
  }, [tabId]);

  // Connection.
  useEffect(() => {
    let cancelled = false;
    setStatus('connecting');
    onStatus(tabId, 'connecting');
    connectStages.reset({ tabId });
    api
      .sftpOpen(tabId, connectionId)
      .then((info) => {
        if (gone.current) return void api.sftpClose(tabId).catch(() => {});
        if (cancelled) return;
        setStatus('connected');
        onStatus(tabId, 'connected');
        load('remote', info.remoteHome);
      })
      .catch((e) => {
        if (cancelled) return;
        const msg = errorMessage(e);
        connectStages.fail({ tabId }, msg);
        setStatus('closed');
        setError(msg);
        onStatus(tabId, 'closed');
      });
    return () => {
      cancelled = true;
    };
  }, [tabId, connectionId, attempt]);

  // Transfer progress; the destination pane is refreshed when a copy ends.
  useEffect(
    () =>
      api.on('xfer:update', (tr: Transfer) => {
        if (tr.tabId !== tabId) return;
        setTransfers((list) => {
          const i = list.findIndex((x) => x.id === tr.id);
          if (i < 0) return [tr, ...list];
          const n = list.slice();
          n[i] = tr;
          return n;
        });
        if (tr.state === 'done' || tr.state === 'error') {
          const side: FileSide = tr.direction === 'upload' ? 'remote' : 'local';
          if (panesRef.current[side].listing?.path === tr.destDir) refresh(side);
        }
        if (tr.state === 'error') toast('error', t('sftp.transfer', { label: tr.label }), tr.error);
      }),
    [tabId, refresh, toast],
  );

  const other = (side: FileSide): FileSide => (side === 'local' ? 'remote' : 'local');

  // ------------------------------------------------------------ actions
  const transfer = async (from: FileSide, paths: string[], destDir?: string) => {
    if (status !== 'connected' || !paths.length) return;
    const to = other(from);
    const dest = destDir ?? panesRef.current[to].listing?.path;
    if (!dest) return;
    // Overwrite check against the destination listing, when it is shown.
    const shown = panesRef.current[to].listing;
    if (shown?.path === dest) {
      const existing = new Set((shown.entries || []).map((e) => e.name));
      const clashes = paths.map(baseName).filter((n) => existing.has(n));
      if (clashes.length) {
        const ok = await ask.confirm({
          title: t('sftp.replace_files'),
          message: (
            <>
              {withCode(
                clashes.length === 1
                  ? t('sftp.already_exists_in_replace', { name: clashes[0] })
                  : t('sftp.items_already_exist_in', { count: clashes.length }),
                dest,
              )}
            </>
          ),
          confirmLabel: t('sftp.replace'),
          danger: true,
        });
        if (!ok) return;
      }
    }
    try {
      await api.filesTransfer(tabId, from === 'local' ? 'upload' : 'download', paths, dest);
    } catch (e) {
      toast('error', t('sftp.transfer_failed'), errorMessage(e));
    }
  };

  const remove = async (side: FileSide, paths: string[]) => {
    if (!paths.length) return;
    const ok = await ask.confirm({
      title: t('common.delete'),
      message: (
        <>
          {paths.length === 1
            ? side === 'remote'
              ? t('sftp.permanently_delete_from_server', { name: baseName(paths[0]) })
              : t('sftp.permanently_delete_from_computer', { name: baseName(paths[0]) })
            : side === 'remote'
              ? t('sftp.permanently_delete_items_from', { count: paths.length })
              : t('sftp.permanently_delete_items_from_computer', { count: paths.length })}{' '}
          {t('sftp.folders_deleted_along_with')}
        </>
      ),
      confirmLabel: t('common.delete'),
      danger: true,
    });
    if (!ok) return;
    try {
      await api.filesDelete(tabId, side, paths);
    } catch (e) {
      toast('error', t('sftp.deletion'), errorMessage(e));
    }
    refresh(side);
  };

  const rename = async (side: FileSide, entry: FileEntry) => {
    const name = await ask.prompt({ title: t('sftp.rename'), label: t('common.new_name'), initial: entry.name, confirmLabel: t('sftp.rename') });
    if (!name || name === entry.name) return;
    try {
      await api.filesRename(tabId, side, entry.path, name);
    } catch (e) {
      toast('error', t('sftp.rename'), errorMessage(e));
    }
    refresh(side);
  };

  const mkdir = async (side: FileSide) => {
    const dir = panesRef.current[side].listing?.path;
    if (!dir) return;
    const name = await ask.prompt({ title: t('sftp.new_folder'), label: t('sftp.folder_name'), confirmLabel: t('sftp.create') });
    if (!name) return;
    try {
      await api.filesMkdir(tabId, side, dir, name);
    } catch (e) {
      toast('error', t('sftp.new_folder'), errorMessage(e));
    }
    refresh(side);
  };

  const open = (side: FileSide, entry: FileEntry) => {
    if (entry.dir) load(side, entry.path);
    else transfer(side, [entry.path]);
  };

  const selectedPaths = (side: FileSide, entry?: FileEntry) => {
    const sel = panesRef.current[side].selected;
    if (entry && !sel.has(entry.path)) return [entry.path];
    return [...sel];
  };

  const openMenu = (e: ReactMouseEvent, side: FileSide, entry?: FileEntry) => {
    e.preventDefault();
    e.stopPropagation();
    if (entry && !panes[side].selected.has(entry.path)) {
      setPane(side, (p) => ({ ...p, selected: new Set([entry.path]), anchor: entry.path }));
    }
    const paths = selectedPaths(side, entry);
    const toLabel =
      paths.length > 1
        ? side === 'local'
          ? t('sftp.upload_to_server_n', { count: paths.length })
          : t('sftp.download_here_n', { count: paths.length })
        : side === 'local'
          ? t('sftp.upload_to_server')
          : t('sftp.download_here');
    const items: MenuItem[] = [];
    if (entry) {
      if (entry.dir) items.push({ label: t('common.open'), icon: <FolderOpen size={14} />, onClick: () => load(side, entry.path), shortcut: shortcutLabel('Enter') });
      items.push({
        label: toLabel,
        icon: side === 'local' ? <ArrowRight size={14} /> : <ArrowLeft size={14} />,
        disabled: status !== 'connected',
        onClick: () => transfer(side, paths),
      });
      if (side === 'local' && !entry.dir) {
        items.push({ label: t("sftp.open_with_default_application"), icon: <ExternalLink size={14} />, onClick: () => api.filesOpenLocal(entry.path) });
      }
      items.push(
        { separator: true, label: '' },
        { label: t('common.rename'), icon: <Pencil size={14} />, disabled: paths.length > 1, onClick: () => rename(side, entry), shortcut: 'F2' },
        { label: t('common.delete_2'), icon: <Trash2 size={14} />, danger: true, onClick: () => remove(side, paths), shortcut: deleteShortcut() },
        { separator: true, label: '' },
        { label: t('sftp.copy_path'), icon: <Copy size={14} />, onClick: () => api.copy(paths.join('\n')) },
      );
    }
    items.push(
      ...(entry ? [{ separator: true, label: '' } as MenuItem] : []),
      { label: t('sftp.new_folder_2'), icon: <FolderPlus size={14} />, onClick: () => mkdir(side) },
      { label: t('common.refresh'), icon: <RefreshCw size={14} />, onClick: () => refresh(side), shortcut: 'F5' },
    );
    setMenu({ x: e.clientX, y: e.clientY, items });
  };

  // Files dropped from the system: uploaded to the remote folder under the pointer.
  const dropUpload = (paths: string[], target: HTMLElement) => {
    const row = target.closest<HTMLElement>('[data-dir="1"]');
    transfer('local', paths, row?.dataset.path || panesRef.current.remote.listing?.path);
  };
  useFileDrop(`sftp:${tabId}:remote`, status === 'connected' ? dropUpload : undefined);
  useFileDrop(`sftp:${tabId}:local`, () => toast('info', t('sftp.drag_and_drop'), t('sftp.drop_files_onto_remote')));

  // ------------------------------------------------------------ split
  const drag = useDragResize();
  const startSplit = (e: ReactMouseEvent) => {
    const box = body.current!.getBoundingClientRect();
    drag(e, (ev) => setSplit(Math.max(20, Math.min(80, ((ev.clientX - box.left) / box.width) * 100))));
  };

  const running = transfers.filter((x) => x.state === 'running' || x.state === 'queued').length;

  return (
    <div className="sftp-tab" style={{ display: active ? 'flex' : 'none' }}>
      <SessionBar kind="sftp" status={status} title={t('sftp.file_transfer', { title })}>
        {running > 0 && (
          <span className="session-bar-note" role="status">
            <Loader2 size={14} className="spin" /> {t('sftp.transfer_s_in_progress', { count: running })}
          </span>
        )}
      </SessionBar>

      <div className="sftp-body" ref={body}>
        <div style={{ width: `${split}%` }} className="sftp-pane-wrap">
          <FilePane
            side="local"
            tabId={tabId}
            state={panes.local}
            enabled
            onLoad={(dir) => load('local', dir)}
            onRefresh={() => refresh('local')}
            onMkdir={() => mkdir('local')}
            onSelect={(f) => setPane('local', f)}
            onOpen={(e) => open('local', e)}
            onMenu={(ev, e) => openMenu(ev, 'local', e)}
            onDelete={(paths) => remove('local', paths)}
            onRename={(e) => rename('local', e)}
            onTransfer={(paths) => transfer('local', paths)}
            onDropEntries={(from, paths, dest) => from === 'remote' && transfer('remote', paths, dest)}
          />
        </div>
        <div className="sftp-splitter" onMouseDown={startSplit} />
        <div style={{ width: `${100 - split}%` }} className="sftp-pane-wrap">
          <FilePane
            side="remote"
            tabId={tabId}
            state={panes.remote}
            enabled={status === 'connected'}
            onLoad={(dir) => load('remote', dir)}
            onRefresh={() => refresh('remote')}
            onMkdir={() => mkdir('remote')}
            onSelect={(f) => setPane('remote', f)}
            onOpen={(e) => open('remote', e)}
            onMenu={(ev, e) => openMenu(ev, 'remote', e)}
            onDelete={(paths) => remove('remote', paths)}
            onRename={(e) => rename('remote', e)}
            onTransfer={(paths) => transfer('remote', paths)}
            onDropEntries={(from, paths, dest) => from === 'local' && transfer('local', paths, dest)}
          />
          {/* The remote pane: the connection steps, then the failed step with Retry
              (the session only closes when it fails to open). */}
          {status === 'connecting' && <ConnectCard title={title} kind="sftp" progress={progress} />}
          {status === 'closed' && (
            <ConnectCard title={title} kind="sftp" progress={progress} error={error || t('sftp.sftp_session_closed')} onRetry={() => setAttempt((a) => a + 1)} />
          )}
        </div>
      </div>

      <TransferQueue transfers={transfers} onCancel={(id) => void runAction(toast, t('sftp.cancel_transfer_failed'), () => api.filesCancel(id))} onClear={() => setTransfers((l) => l.filter((x) => x.state === 'running' || x.state === 'queued'))} />

      {menu && <ContextMenu {...menu} onClose={() => setMenu(null)} />}
    </div>
  );
}

// ---------------------------------------------------------------- pane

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

function FilePane(p: PaneProps) {
  const { listing, loading, error, selected } = p.state;
  const [sort, setSort] = useState<{ key: SortKey; asc: boolean }>({ key: 'name', asc: true });
  const [pathInput, setPathInput] = useState('');
  const [dropHere, setDropHere] = useState<string | null>(null); // folder path or "." for the pane
  const [home, setHome] = useState('');

  useEffect(() => {
    setPathInput(listing?.path || '');
    if (listing && !home) setHome(listing.path);
  }, [listing?.path]);

  const entries = useMemo(() => {
    const list = (listing?.entries || []).slice();
    const dir = sort.asc ? 1 : -1;
    list.sort((a, b) => {
      if (a.dir !== b.dir) return a.dir ? -1 : 1;
      if (sort.key === 'size' && a.size !== b.size) return (a.size - b.size) * dir;
      if (sort.key === 'modTime' && a.modTime !== b.modTime) return (a.modTime - b.modTime) * dir;
      return a.name.localeCompare(b.name, locale(), { numeric: true, sensitivity: 'base' }) * dir;
    });
    return list;
  }, [listing, sort]);

  const click = (e: ReactMouseEvent, entry: FileEntry) => {
    p.onSelect((s) => {
      // The anchor may be gone (deleted, renamed): a plain click then.
      const a = e.shiftKey && s.anchor ? entries.findIndex((x) => x.path === s.anchor) : -1;
      if (a >= 0) {
        const b = entries.findIndex((x) => x.path === entry.path);
        const [lo, hi] = a < b ? [a, b] : [b, a];
        return { ...s, selected: new Set(entries.slice(lo, hi + 1).map((x) => x.path)) };
      }
      if (e.metaKey || e.ctrlKey) {
        const n = new Set(s.selected);
        if (n.has(entry.path)) n.delete(entry.path);
        else n.add(entry.path);
        return { ...s, selected: n, anchor: entry.path };
      }
      return { ...s, selected: new Set([entry.path]), anchor: entry.path };
    });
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
      const i = first ? entries.findIndex((x) => x.path === first.path) : -1;
      const next = entries[Math.max(0, Math.min(entries.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)))];
      if (next) p.onSelect((s) => ({ ...s, selected: new Set([next.path]), anchor: next.path }));
    }
  };

  // In-page drag between the panes.
  const dragStart = (e: React.DragEvent, entry: FileEntry) => {
    const paths = selected.has(entry.path) ? [...selected] : [entry.path];
    if (!selected.has(entry.path)) p.onSelect((s) => ({ ...s, selected: new Set([entry.path]), anchor: entry.path }));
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
          {p.side === 'local' ? t('sftp.computer') : t('sftp.server')}
        </span>
        <div className="pane-tools">
          <button className="icon-btn small" title={t('sftp.parent_folder')} aria-label={t('sftp.parent_folder')} disabled={!listing?.parent || !p.enabled} onClick={() => listing && p.onLoad(listing.parent)}>
            <ArrowUp size={14} />
          </button>
          <button className="icon-btn small" title={t('sftp.start_folder')} aria-label={t('sftp.start_folder')} disabled={!home || !p.enabled} onClick={() => p.onLoad(home)}>
            <Home size={14} />
          </button>
          <button className="icon-btn small" title={`${t('common.refresh')} (${shortcutLabel('F5')})`} aria-label={t('common.refresh')} aria-keyshortcuts="F5" disabled={!p.enabled} onClick={p.onRefresh}>
            <RefreshCw size={14} className={loading ? 'spin' : ''} />
          </button>
          <button className="icon-btn small" title={t('sftp.new_folder')} aria-label={t('sftp.new_folder')} disabled={!listing || !p.enabled} onClick={p.onMkdir}>
            <FolderPlus size={14} />
          </button>
          <button
            className="icon-btn small"
            title={p.side === 'local' ? t('sftp.upload_selection_to_server') : t('sftp.download_selection')}
            aria-label={p.side === 'local' ? t('sftp.upload_selection_to_server') : t('sftp.download_selection')}
            disabled={!selected.size || !p.enabled}
            onClick={() => p.onTransfer([...selected])}
          >
            {p.side === 'local' ? <ArrowRight size={14} /> : <ArrowLeft size={14} />}
          </button>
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
      <div className={`file-list ${p.side}`} onMouseDown={(e) => e.target === e.currentTarget && p.onSelect((s) => ({ ...s, selected: new Set() }))}>
        {error && <div className="pane-error"><XCircle size={14} /> {error}</div>}
        {listing?.parent && (
          <div className="file-row parent" onDoubleClick={() => p.onLoad(listing.parent)}>
            <span className="file-name"><Folder size={14} className="file-icon dir" /> ..</span>
          </div>
        )}
        {entries.map((e) => (
          <div
            key={e.path}
            className={`file-row ${selected.has(e.path) ? 'selected' : ''} ${dropHere === e.path ? 'drop-active' : ''}`}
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

// ---------------------------------------------------------------- transfers

function TransferQueue({ transfers, onCancel, onClear }: { transfers: Transfer[]; onCancel: (id: string) => void; onClear: () => void }) {
  if (!transfers.length) return null;
  const finished = transfers.some((x) => x.state !== 'running' && x.state !== 'queued');
  return (
    <div className="transfer-queue">
      <div className="queue-header">
        <span>{t('sftp.transfers')}</span>
        <span className="spacer" />
        {finished && (
          <button className="btn small ghost" onClick={onClear}>
            {t('sftp.clear_completed')}
          </button>
        )}
      </div>
      <div className="queue-list">
        {transfers.map((tr) => {
          const pct = tr.total ? Math.min(100, (tr.done / tr.total) * 100) : tr.state === 'done' ? 100 : 0;
          return (
            <div key={tr.id} className={`queue-row ${tr.state}`}>
              <span className="queue-dir" title={tr.direction === 'upload' ? t('sftp.upload') : t('sftp.download')}>
                {tr.direction === 'upload' ? <ArrowRight size={14} /> : <ArrowLeft size={14} />}
              </span>
              <span className="queue-name" title={`${tr.label} → ${tr.destDir}`}>
                {tr.label} <span className="muted">→ {tr.destDir}</span>
              </span>
              <span className="queue-progress">
                <span style={{ width: `${pct}%` }} />
              </span>
              <span className="queue-info">
                {tr.state === 'queued' && t('common.pending')}
                {tr.state === 'running' && `${formatSize(tr.done)} / ${formatSize(tr.total)}`}
                {tr.state === 'done' && (
                  <>
                    <CheckCircle2 size={14} /> {formatSize(tr.total)}
                  </>
                )}
                {tr.state === 'error' && <span title={tr.error}>{t('sftp.failed')}</span>}
                {tr.state === 'canceled' && t('sftp.cancelled')}
              </span>
              {(tr.state === 'running' || tr.state === 'queued') && (
                <button className="icon-btn small" title={t('common.cancel')} aria-label={t('common.cancel')} onClick={() => onCancel(tr.id)}>
                  <X size={14} />
                </button>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- helpers

function baseName(p: string): string {
  const parts = p.split(/[\\/]/).filter(Boolean);
  return parts[parts.length - 1] || p;
}

/** Renders a translated sentence, with its {dir} placeholder shown as <code>. */
function withCode(text: string, dir: string) {
  const [before, after = ''] = text.split('{dir}');
  return (
    <>
      {before}
      <code>{dir}</code>
      {after}
    </>
  );
}

export function formatSize(n: number): string {
  if (n < 1024) return `${n.toLocaleString(locale())} ${t('common.b')}`;
  const units = [t('common.kb'), t('common.mb'), t('common.gb'), t('common.tb')];
  let v = n / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  const digits = v < 10 ? 1 : 0;
  return `${v.toLocaleString(locale(), { minimumFractionDigits: digits, maximumFractionDigits: digits })} ${units[i]}`;
}

function formatDate(ms: number): string {
  if (!ms) return '';
  return new Date(ms).toLocaleString(locale(), { dateStyle: 'short', timeStyle: 'short' });
}
