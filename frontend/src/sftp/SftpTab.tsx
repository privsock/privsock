import { KeyboardEvent, MouseEvent as ReactMouseEvent, useCallback, useRef, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { api, errorMessage, FileEntry, FileSide } from '../api';
import { SessionConnectOverlay } from '../components/ConnectStepper';
import ContextMenu, { MenuItem } from '../components/ContextMenu';
import SessionBar from '../components/SessionBar';
import { useAsk } from '../components/Ask';
import { useToast } from '../components/Toasts';
import { runAction } from '../components/runAction';
import { useDragResize } from '../components/useDragResize';
import { useFileDrop } from '../filedrop';
import { t } from '../i18n';
import FilePane from './FilePane';
import { fileMenu } from './fileMenu';
import { baseName } from './format';
import { selectOne, targetPaths } from './selection';
import TransferQueue from './TransferQueue';
import { usePanes } from './usePanes';
import { useSftpConnection } from './useSftpConnection';
import { useTransfers } from './useTransfers';

interface Props {
  tabId: string;
  connectionId: string;
  title: string;
  active: boolean;
  onStatus: (tabId: string, status: string) => void;
}

/** Width of the local pane, in % of the tab (the splitter stops there). */
const MIN_SPLIT = 20;
const MAX_SPLIT = 80;

/**
 * File transfer tab: the local computer on the left, the server on the right
 * (SFTP through the PAM gateway), the transfer queue below.
 */
export default function SftpTab({ tabId, connectionId, title, active, onStatus }: Props) {
  const toast = useToast();
  const ask = useAsk();
  const { panes, panesRef, setPane, load, refresh } = usePanes(tabId);
  const { status, progress, error, retry } = useSftpConnection(tabId, connectionId, onStatus, (home) => load('remote', home));
  const { transfers, running, clearFinished } = useTransfers(
    tabId,
    useCallback((side: FileSide, destDir: string) => panesRef.current[side].listing?.path === destDir && void refresh(side), [refresh]),
  );
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null);
  const [split, setSplit] = useState(50);
  const body = useRef<HTMLDivElement>(null);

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

  const openMenu = (e: ReactMouseEvent, side: FileSide, entry?: FileEntry) => {
    e.preventDefault();
    e.stopPropagation();
    if (entry && !panes[side].selected.has(entry.path)) setPane(side, (p) => selectOne(p, entry.path));
    const paths = targetPaths(panesRef.current[side].selected, entry);
    const items = fileMenu(side, entry, paths, status === 'connected', {
      open: (x) => load(side, x.path),
      transfer: (list) => transfer(side, list),
      openLocal: (path) => api.filesOpenLocal(path),
      rename: (x) => rename(side, x),
      remove: (list) => remove(side, list),
      copyPaths: (list) => api.copy(list.join('\n')),
      mkdir: () => mkdir(side),
      refresh: () => refresh(side),
    });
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
  const clampSplit = (v: number) => Math.max(MIN_SPLIT, Math.min(MAX_SPLIT, v));
  const drag = useDragResize();
  const startSplit = (e: ReactMouseEvent) => {
    const box = body.current!.getBoundingClientRect();
    drag(e, (ev) => setSplit(clampSplit(((ev.clientX - box.left) / box.width) * 100)));
  };
  // From the keyboard, like the tile splitters: arrows move it, Enter = equal panes.
  const keySplit = (e: KeyboardEvent) => {
    if (e.key === 'Enter') setSplit(50);
    else if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') setSplit((s) => clampSplit(s + (e.key === 'ArrowRight' ? 5 : -5)));
    else return;
    e.preventDefault();
  };

  const pane = (side: FileSide) => (
    <FilePane
      side={side}
      tabId={tabId}
      state={panes[side]}
      enabled={side === 'local' || status === 'connected'}
      onLoad={(dir) => load(side, dir)}
      onRefresh={() => refresh(side)}
      onMkdir={() => mkdir(side)}
      onSelect={(f) => setPane(side, f)}
      onOpen={(e) => open(side, e)}
      onMenu={(ev, e) => openMenu(ev, side, e)}
      onDelete={(paths) => remove(side, paths)}
      onRename={(e) => rename(side, e)}
      onTransfer={(paths) => transfer(side, paths)}
      onDropEntries={(from, paths, dest) => from === other(side) && transfer(from, paths, dest)}
    />
  );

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
          {pane('local')}
        </div>
        <div
          className="sftp-splitter"
          role="separator"
          aria-orientation="vertical"
          aria-label={t('sftp.resize_panes')}
          title={t('tiles.resize_tiles_hint')}
          aria-valuenow={Math.round(split)}
          aria-valuemin={MIN_SPLIT}
          aria-valuemax={MAX_SPLIT}
          tabIndex={0}
          onMouseDown={startSplit}
          onDoubleClick={() => setSplit(50)}
          onKeyDown={keySplit}
        />
        <div style={{ width: `${100 - split}%` }} className="sftp-pane-wrap">
          {pane('remote')}
          {/* The remote pane: the connection steps, then the failed step with Retry
              (the session only closes when it fails to open). */}
          <SessionConnectOverlay
            phase={status === 'connecting' ? 'connecting' : status === 'closed' ? 'failed' : null}
            title={title}
            kind="sftp"
            progress={progress}
            error={error || t('sftp.sftp_session_closed')}
            onRetry={retry}
          />
        </div>
      </div>

      <TransferQueue transfers={transfers} onCancel={(id) => void runAction(toast, t('sftp.cancel_transfer_failed'), () => api.filesCancel(id))} onClear={clearFinished} />

      {menu && <ContextMenu {...menu} onClose={() => setMenu(null)} />}
    </div>
  );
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
