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
  RotateCw,
  Server,
  Trash2,
  Unplug,
  X,
  XCircle,
} from 'lucide-react';
import { api, errorMessage, FileEntry, FileSide, Listing, Transfer } from '../api';
import ContextMenu, { MenuItem } from '../components/ContextMenu';
import { useAsk } from '../components/Ask';
import { useToast } from '../components/Toasts';
import { isFileDrag, useFileDrop } from '../filedrop';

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

  const load = useCallback(
    async (side: FileSide, dir: string, keepSelection = false) => {
      setPane(side, (p) => ({ ...p, loading: true, error: '' }));
      try {
        const listing = await api.filesList(tabId, side, dir);
        setPane(side, (p) => {
          const names = new Set((listing.entries || []).map((e) => e.path));
          const selected = keepSelection && p.listing?.path === listing.path ? new Set([...p.selected].filter((x) => names.has(x))) : new Set<string>();
          return { listing, loading: false, error: '', selected, anchor: keepSelection ? p.anchor : null };
        });
      } catch (e) {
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

  // Connection.
  useEffect(() => {
    let cancelled = false;
    setStatus('connecting');
    onStatus(tabId, 'connecting');
    api
      .sftpOpen(tabId, connectionId)
      .then((info) => {
        if (cancelled) return;
        setStatus('connected');
        onStatus(tabId, 'connected');
        load('remote', info.remoteHome);
      })
      .catch((e) => {
        if (cancelled) return;
        setStatus('closed');
        setError(errorMessage(e));
        onStatus(tabId, 'closed');
      });
    return () => {
      cancelled = true;
    };
  }, [tabId, connectionId, attempt]);

  useEffect(() => () => void api.sftpClose(tabId), [tabId]);

  // Transfer progress; the destination pane is refreshed when a copy ends.
  useEffect(
    () =>
      api.on('xfer:update', (t: Transfer) => {
        if (t.tabId !== tabId) return;
        setTransfers((list) => {
          const i = list.findIndex((x) => x.id === t.id);
          if (i < 0) return [t, ...list];
          const n = list.slice();
          n[i] = t;
          return n;
        });
        if (t.state === 'done' || t.state === 'error') {
          const side: FileSide = t.direction === 'upload' ? 'remote' : 'local';
          if (panesRef.current[side].listing?.path === t.destDir) refresh(side);
        }
        if (t.state === 'error') toast('error', `Transfert « ${t.label} »`, t.error);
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
          title: 'Remplacer des fichiers ?',
          message: (
            <>
              {clashes.length === 1 ? `« ${clashes[0]} » existe déjà` : `${clashes.length} éléments existent déjà`} dans <code>{dest}</code>. Les remplacer ?
            </>
          ),
          confirmLabel: 'Remplacer',
          danger: true,
        });
        if (!ok) return;
      }
    }
    try {
      await api.filesTransfer(tabId, from === 'local' ? 'upload' : 'download', paths, dest);
    } catch (e) {
      toast('error', 'Transfert impossible', errorMessage(e));
    }
  };

  const remove = async (side: FileSide, paths: string[]) => {
    if (!paths.length) return;
    const ok = await ask.confirm({
      title: 'Supprimer',
      message: (
        <>
          Supprimer définitivement {paths.length === 1 ? `« ${baseName(paths[0])} »` : `${paths.length} éléments`} {side === 'remote' ? 'sur le serveur' : 'de cet ordinateur'} ?
          Les dossiers sont supprimés avec leur contenu.
        </>
      ),
      confirmLabel: 'Supprimer',
      danger: true,
    });
    if (!ok) return;
    try {
      await api.filesDelete(tabId, side, paths);
    } catch (e) {
      toast('error', 'Suppression', errorMessage(e));
    }
    refresh(side);
  };

  const rename = async (side: FileSide, entry: FileEntry) => {
    const name = await ask.prompt({ title: 'Renommer', label: 'Nouveau nom', initial: entry.name, confirmLabel: 'Renommer' });
    if (!name || name === entry.name) return;
    try {
      await api.filesRename(tabId, side, entry.path, name);
    } catch (e) {
      toast('error', 'Renommer', errorMessage(e));
    }
    refresh(side);
  };

  const mkdir = async (side: FileSide) => {
    const dir = panesRef.current[side].listing?.path;
    if (!dir) return;
    const name = await ask.prompt({ title: 'Nouveau dossier', label: 'Nom du dossier', confirmLabel: 'Créer' });
    if (!name) return;
    try {
      await api.filesMkdir(tabId, side, dir, name);
    } catch (e) {
      toast('error', 'Nouveau dossier', errorMessage(e));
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
    const toLabel = side === 'local' ? 'Envoyer vers le serveur' : 'Télécharger ici';
    const items: MenuItem[] = [];
    if (entry) {
      if (entry.dir) items.push({ label: 'Ouvrir', icon: <FolderOpen size={15} />, onClick: () => load(side, entry.path), shortcut: '↵' });
      items.push({
        label: paths.length > 1 ? `${toLabel} (${paths.length})` : toLabel,
        icon: side === 'local' ? <ArrowRight size={15} /> : <ArrowLeft size={15} />,
        disabled: status !== 'connected',
        onClick: () => transfer(side, paths),
      });
      if (side === 'local' && !entry.dir) {
        items.push({ label: "Ouvrir avec l'application par défaut", icon: <ExternalLink size={15} />, onClick: () => api.filesOpenLocal(entry.path) });
      }
      items.push(
        { separator: true, label: '' },
        { label: 'Renommer…', icon: <Pencil size={15} />, disabled: paths.length > 1, onClick: () => rename(side, entry), shortcut: 'F2' },
        { label: 'Supprimer…', icon: <Trash2 size={15} />, danger: true, onClick: () => remove(side, paths), shortcut: '⌦' },
        { separator: true, label: '' },
        { label: 'Copier le chemin', icon: <Copy size={15} />, onClick: () => api.copy(paths.join('\n')) },
      );
    }
    items.push(
      ...(entry ? [{ separator: true, label: '' } as MenuItem] : []),
      { label: 'Nouveau dossier…', icon: <FolderPlus size={15} />, onClick: () => mkdir(side) },
      { label: 'Actualiser', icon: <RefreshCw size={15} />, onClick: () => refresh(side), shortcut: 'F5' },
    );
    setMenu({ x: e.clientX, y: e.clientY, items });
  };

  // Files dropped from the system: uploaded to the remote folder under the pointer.
  const dropUpload = (paths: string[], target: HTMLElement) => {
    const row = target.closest<HTMLElement>('[data-dir="1"]');
    transfer('local', paths, row?.dataset.path || panesRef.current.remote.listing?.path);
  };
  useFileDrop(`sftp:${tabId}:remote`, status === 'connected' ? dropUpload : undefined);
  useFileDrop(`sftp:${tabId}:local`, () => toast('info', 'Glisser-déposer', 'Déposez les fichiers dans le volet distant pour les envoyer sur le serveur.'));

  // ------------------------------------------------------------ split
  const startSplit = (e: ReactMouseEvent) => {
    e.preventDefault();
    const box = body.current!.getBoundingClientRect();
    const move = (ev: MouseEvent) => setSplit(Math.max(20, Math.min(80, ((ev.clientX - box.left) / box.width) * 100)));
    const up = () => {
      window.removeEventListener('mousemove', move);
      window.removeEventListener('mouseup', up);
      document.body.classList.remove('resizing');
    };
    document.body.classList.add('resizing');
    window.addEventListener('mousemove', move);
    window.addEventListener('mouseup', up);
  };

  const running = transfers.filter((t) => t.state === 'running' || t.state === 'queued').length;

  return (
    <div className="sftp-tab" style={{ display: active ? 'flex' : 'none' }}>
      <div className="rdp-toolbar">
        <span className={`tab-dot status-${status}`} />
        <span className="rdp-title">{title} — transfert de fichiers</span>
        <span className="spacer" />
        {running > 0 && (
          <span className="muted small-text">
            <Loader2 size={13} className="spin" /> {running} transfert(s) en cours
          </span>
        )}
        {status === 'closed' && (
          <button className="btn small ghost" onClick={() => setAttempt((a) => a + 1)}>
            <RotateCw size={14} /> Reconnecter
          </button>
        )}
      </div>

      {status === 'closed' && (
        <div className="terminal-banner sftp-banner error">
          <Unplug size={16} />
          <span>{error || 'Session SFTP fermée'}</span>
          <button className="btn small" onClick={() => setAttempt((a) => a + 1)}>
            <RotateCw size={14} /> Réessayer
          </button>
        </div>
      )}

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
          {status === 'closed' && (
            <div className="sftp-offline">
              <Unplug size={26} />
              <strong>Serveur non connecté</strong>
              <span>{error || 'Session SFTP fermée'}</span>
            </div>
          )}
          {status === 'connecting' && (
            <div className="terminal-overlay">
              <div className="overlay-card">
                <Loader2 className="spin" size={22} />
                <div>
                  <strong>Connexion SFTP…</strong>
                  <p className="muted">Clé SSH MFA caching, passerelle PAM</p>
                </div>
              </div>
            </div>
          )}
        </div>
      </div>

      <TransferQueue transfers={transfers} onCancel={(id) => api.filesCancel(id)} onClear={() => setTransfers((l) => l.filter((t) => t.state === 'running' || t.state === 'queued'))} />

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
      return a.name.localeCompare(b.name, 'fr', { numeric: true, sensitivity: 'base' }) * dir;
    });
    return list;
  }, [listing, sort]);

  const click = (e: ReactMouseEvent, entry: FileEntry) => {
    p.onSelect((s) => {
      if (e.shiftKey && s.anchor) {
        const a = entries.findIndex((x) => x.path === s.anchor);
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
      e.preventDefault();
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
  const arrow = (k: SortKey) => (sort.key === k ? (sort.asc ? <ArrowUp size={11} /> : <ArrowDown size={11} />) : null);

  return (
    <div
      className={`file-pane ${dropHere === '.' ? 'drop-active' : ''}`}
      tabIndex={0}
      onKeyDown={key}
      data-drop={`sftp:${p.tabId}:${p.side}`}
      onDragOver={(e) => dragOver(e)}
      onDragLeave={(e) => !e.currentTarget.contains(e.relatedTarget as Node) && setDropHere(null)}
      onDrop={(e) => drop(e)}
      onContextMenu={(e) => p.enabled && p.onMenu(e)}
      onMouseDown={(e) => e.target === e.currentTarget && p.onSelect((s) => ({ ...s, selected: new Set() }))}
    >
      <div className="pane-header">
        <span className={`pane-title ${p.side}`}>
          {p.side === 'local' ? <HardDrive size={14} /> : <Server size={14} />}
          {p.side === 'local' ? 'Cet ordinateur' : 'Serveur'}
        </span>
        <div className="pane-tools">
          <button className="icon-btn small" title="Dossier parent" disabled={!listing?.parent || !p.enabled} onClick={() => listing && p.onLoad(listing.parent)}>
            <ArrowUp size={15} />
          </button>
          <button className="icon-btn small" title="Dossier de départ" disabled={!home || !p.enabled} onClick={() => p.onLoad(home)}>
            <Home size={15} />
          </button>
          <button className="icon-btn small" title="Actualiser (F5)" disabled={!p.enabled} onClick={p.onRefresh}>
            <RefreshCw size={15} className={loading ? 'spin' : ''} />
          </button>
          <button className="icon-btn small" title="Nouveau dossier" disabled={!listing || !p.enabled} onClick={p.onMkdir}>
            <FolderPlus size={15} />
          </button>
          <button
            className="icon-btn small"
            title={p.side === 'local' ? 'Envoyer la sélection vers le serveur' : 'Télécharger la sélection'}
            disabled={!selected.size || !p.enabled}
            onClick={() => p.onTransfer([...selected])}
          >
            {p.side === 'local' ? <ArrowRight size={15} /> : <ArrowLeft size={15} />}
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
        <button onClick={() => sortBy('name')}>Nom {arrow('name')}</button>
        <button onClick={() => sortBy('size')}>Taille {arrow('size')}</button>
        <button onClick={() => sortBy('modTime')}>Modifié {arrow('modTime')}</button>
        {p.side === 'remote' && <span>Droits</span>}
      </div>
      <div className={`file-list ${p.side}`} onMouseDown={(e) => e.target === e.currentTarget && p.onSelect((s) => ({ ...s, selected: new Set() }))}>
        {error && <div className="pane-error"><XCircle size={14} /> {error}</div>}
        {listing?.parent && (
          <div className="file-row parent" onDoubleClick={() => p.onLoad(listing.parent)}>
            <span className="file-name"><Folder size={15} className="file-icon dir" /> ..</span>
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
              {e.dir ? <Folder size={15} className="file-icon dir" /> : <FileIcon size={15} className="file-icon" />}
              <span className="file-label">{e.name}</span>
              {e.link && <Link2 size={11} className="muted" />}
            </span>
            <span className="file-size">{e.dir ? '' : formatSize(e.size)}</span>
            <span className="file-date">{formatDate(e.modTime)}</span>
            {p.side === 'remote' && <span className="file-mode">{e.mode}</span>}
          </div>
        ))}
        {listing && !entries.length && !error && <div className="pane-empty muted">Dossier vide</div>}
      </div>
      <div className="pane-footer muted">
        {selected.size ? `${selected.size} sélectionné(s) · ` : ''}
        {entries.length} élément(s)
      </div>
    </div>
  );
}

// ---------------------------------------------------------------- transfers

function TransferQueue({ transfers, onCancel, onClear }: { transfers: Transfer[]; onCancel: (id: string) => void; onClear: () => void }) {
  if (!transfers.length) return null;
  const finished = transfers.some((t) => t.state !== 'running' && t.state !== 'queued');
  return (
    <div className="transfer-queue">
      <div className="queue-header">
        <span>Transferts</span>
        <span className="spacer" />
        {finished && (
          <button className="btn small ghost" onClick={onClear}>
            Effacer les terminés
          </button>
        )}
      </div>
      <div className="queue-list">
        {transfers.map((t) => {
          const pct = t.total ? Math.min(100, (t.done / t.total) * 100) : t.state === 'done' ? 100 : 0;
          return (
            <div key={t.id} className={`queue-row ${t.state}`}>
              <span className="queue-dir" title={t.direction === 'upload' ? 'Envoi' : 'Téléchargement'}>
                {t.direction === 'upload' ? <ArrowRight size={14} /> : <ArrowLeft size={14} />}
              </span>
              <span className="queue-name" title={`${t.label} → ${t.destDir}`}>
                {t.label} <span className="muted">→ {t.destDir}</span>
              </span>
              <span className="queue-progress">
                <span style={{ width: `${pct}%` }} />
              </span>
              <span className="queue-info">
                {t.state === 'queued' && 'En attente'}
                {t.state === 'running' && `${formatSize(t.done)} / ${formatSize(t.total)}`}
                {t.state === 'done' && (
                  <>
                    <CheckCircle2 size={13} /> {formatSize(t.total)}
                  </>
                )}
                {t.state === 'error' && <span title={t.error}>Échec</span>}
                {t.state === 'canceled' && 'Annulé'}
              </span>
              {(t.state === 'running' || t.state === 'queued') && (
                <button className="icon-btn small" title="Annuler" onClick={() => onCancel(t.id)}>
                  <X size={13} />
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

export function formatSize(n: number): string {
  if (n < 1024) return `${n} o`;
  const units = ['Ko', 'Mo', 'Go', 'To'];
  let v = n / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(v < 10 ? 1 : 0)} ${units[i]}`;
}

function formatDate(ms: number): string {
  if (!ms) return '';
  return new Date(ms).toLocaleString('fr-FR', { dateStyle: 'short', timeStyle: 'short' });
}
