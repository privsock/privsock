package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"privsock/internal/files"
	"privsock/internal/launch"
	"privsock/internal/osutil"
	"privsock/internal/sshterm"
	"privsock/internal/store"

	"privsock/internal/i18n"
)

// File transfer tabs: a local pane and an SFTP pane through the PAM gateway.

// Transfer is a queued copy, reported to the UI with "xfer:update" events.
type Transfer struct {
	ID        string `json:"id"`
	TabID     string `json:"tabId"`
	Direction string `json:"direction"` // "upload" (local → remote) or "download"
	Label     string `json:"label"`     // first source name, "+ N" when several
	DestDir   string `json:"destDir"`
	Done      int64  `json:"done"`
	Total     int64  `json:"total"`
	Current   string `json:"current"`
	State     string `json:"state"` // queued, running, done, error, canceled
	Error     string `json:"error,omitempty"`
}

// Listing is the content of a folder.
type Listing struct {
	Path    string        `json:"path"`
	Parent  string        `json:"parent"` // "" at the root
	Entries []files.Entry `json:"entries"`
}

// SFTPInfo is returned when a file transfer tab connects.
type SFTPInfo struct {
	LocalHome  string `json:"localHome"`
	RemoteHome string `json:"remoteHome"`
}

type sftpTab struct {
	s     *sshterm.SFTP
	end   func() // ends the session: s.Close (the tests: their in-memory connection)
	queue chan *transferJob
	stop  chan struct{}
	// done is closed when the transfer runner has returned (nil: not
	// waited for).
	done chan struct{}
}

// sftpCloseGrace bounds how long closing a tab waits for its transfers to
// end (a canceled copy removes its partial file through the session) before
// ending the session (which interrupts a stalled request).
const sftpCloseGrace = 2 * time.Second

type transferJob struct {
	t       Transfer
	sources []string
	ctx     context.Context
	cancel  context.CancelFunc
	// queued is closed once the "queued" state is reported: the runner waits
	// for it, so that no later state is overtaken by it.
	queued chan struct{}
}

type fileTabs struct {
	mu   sync.Mutex
	tabs map[string]*sftpTab
	jobs map[string]*transferJob
	seq  atomic.Int64
}

func (a *App) sftpTab(tabID string) (*sftpTab, error) {
	a.fx.mu.Lock()
	defer a.fx.mu.Unlock()
	t, ok := a.fx.tabs[tabID]
	if !ok {
		return nil, i18n.Error("files.sftp_session_closed")
	}
	return t, nil
}

// fsFor returns the file system of a pane.
func (a *App) fsFor(tabID, side string) (files.FS, error) {
	if side == "local" {
		return files.Local{}, nil
	}
	t, err := a.sftpTab(tabID)
	if err != nil {
		return nil, err
	}
	return files.Remote{C: t.s.Client}, nil
}

// SFTPOpen connects a file transfer tab to an SSH connection.
// Stages (see SSHStart): credentials, gateway, session (native engine
// only), done.
func (a *App) SFTPOpen(tabID, connectionID string) (info SFTPInfo, err error) {
	st := a.stages(tabID, connectionID)
	defer func() { st.fail(err) }()
	op := a.beginOpen(tabID)
	defer a.endOpen(op)
	c, err := a.findConnection(connectionID)
	if err != nil {
		return SFTPInfo{}, err
	}
	client, err := a.clientFor(c)
	if err != nil {
		return SFTPInfo{}, err
	}
	claims, err := client.Claims()
	if err != nil {
		return SFTPInfo{}, err
	}
	st.stage(stageCredentials)
	key, err := pamSecrets(client).MFACachingSSHKey()
	if err != nil {
		return SFTPInfo{}, i18n.Errorf("common.mfa_caching_ssh_key", err)
	}
	s := a.store.Settings()
	st.stage(stageGateway)
	gateway := sshGatewayHost(claims)
	port, err := sshGatewayPort(gateway)
	if err != nil {
		return SFTPInfo{}, err
	}
	if a.openClosed(op) {
		return SFTPInfo{}, errTabClosed()
	}
	sess, err := a.ssh.OpenSFTP(sshterm.Params{
		Engine:     s.SSHEngine,
		SSHPath:    s.SSHPath,
		Host:       gateway,
		Port:       port,
		User:       launch.SSHConnectionUser(claims.UniqueName, claims.Subdomain, c.TargetUser, c.Address, c.Port, c.NetworkName),
		PrivateKey: []byte(key),
		OnStage:    st.sshStage,
	})
	if err != nil {
		forgetSSHGatewayPort(gateway)
		return SFTPInfo{}, err
	}
	remoteHome, err := sess.Getwd()
	if err != nil || remoteHome == "" {
		remoteHome = "/"
	}
	localHome, _ := os.UserHomeDir()
	tab := &sftpTab{s: sess, end: sess.Close, queue: make(chan *transferJob, 256), stop: make(chan struct{}), done: make(chan struct{})}
	var old *sftpTab
	kept := a.keepOpened(op, func() {
		a.fx.mu.Lock()
		if t, ok := a.fx.tabs[tabID]; ok {
			old = t
			a.dropSFTPTabLocked(tabID)
		}
		a.fx.tabs[tabID] = tab
		a.fx.mu.Unlock()
	})
	if !kept {
		// Closed while connecting: SFTPClose found no session yet.
		sess.Close()
		return SFTPInfo{}, errTabClosed()
	}
	if old != nil {
		old.close()
	}
	go a.runTransfers(tab)
	st.stage(stageDone)
	return SFTPInfo{LocalHome: localHome, RemoteHome: remoteHome}, nil
}

// SFTPClose disconnects a file transfer tab and cancels its transfers (a
// tab still connecting is disconnected once connected: SFTPOpen).
func (a *App) SFTPClose(tabID string) {
	a.markClosed(tabID)
	a.fx.mu.Lock()
	t, ok := a.fx.tabs[tabID]
	if ok {
		a.dropSFTPTabLocked(tabID)
	}
	a.fx.mu.Unlock()
	if ok {
		t.close()
	}
}

// dropSFTPTabLocked forgets a tab and cancels its transfers (fx.mu held);
// the caller then closes it (sftpTab.close), without the lock: ending the
// session may wait for the server or the ssh process.
func (a *App) dropSFTPTabLocked(tabID string) {
	delete(a.fx.tabs, tabID)
	for _, j := range a.fx.jobs {
		if j.t.TabID == tabID {
			j.cancel()
		}
	}
}

// close stops the transfer runner (the transfers, canceled by the caller,
// end as canceled), lets the running one remove its partial file, and ends
// the session.
func (t *sftpTab) close() {
	close(t.stop)
	if t.done != nil {
		select {
		case <-t.done:
		case <-time.After(sftpCloseGrace):
		}
	}
	t.end()
}

func (a *App) closeAllSFTP() {
	a.fx.mu.Lock()
	var tabs []*sftpTab
	for id, t := range a.fx.tabs {
		a.dropSFTPTabLocked(id)
		tabs = append(tabs, t)
	}
	a.fx.mu.Unlock()
	for _, t := range tabs {
		t.close()
	}
}

// FilesList lists a folder of a pane ("local" or "remote"). An empty dir
// is the home folder.
func (a *App) FilesList(tabID, side, dir string) (Listing, error) {
	var f files.FS = files.Local{}
	var parent string
	if side == "local" {
		if dir == "" {
			dir, _ = os.UserHomeDir()
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			return Listing{}, err
		}
		dir = abs
		if p := filepath.Dir(dir); p != dir {
			parent = p
		}
	} else {
		// The tab is read once: it may close meanwhile.
		t, err := a.sftpTab(tabID)
		if err != nil {
			return Listing{}, err
		}
		f = files.Remote{C: t.s.Client}
		if dir == "" {
			dir = "."
		}
		if real, err := t.s.RealPath(dir); err == nil {
			dir = real
		}
		if dir != "/" {
			parent = path.Dir(dir)
		}
	}
	entries, err := files.List(f, dir)
	if err != nil {
		return Listing{}, i18n.Errorf("files.path_error", dir, err)
	}
	return Listing{Path: dir, Parent: parent, Entries: entries}, nil
}

// FilesMkdir creates a folder in dir and returns its path.
func (a *App) FilesMkdir(tabID, side, dir, name string) (string, error) {
	f, err := a.fsFor(tabID, side)
	if err != nil {
		return "", err
	}
	if err := checkName(f, name); err != nil {
		return "", err
	}
	p := f.Join(dir, name)
	if _, err := f.Stat(p); err == nil {
		return "", i18n.Errorf("files.already_exists", name)
	}
	return p, f.MkdirAll(p)
}

// FilesRename renames a file or folder within its folder.
func (a *App) FilesRename(tabID, side, oldPath, newName string) error {
	f, err := a.fsFor(tabID, side)
	if err != nil {
		return err
	}
	if err := checkName(f, newName); err != nil {
		return err
	}
	newPath := f.Join(f.Dir(oldPath), newName)
	if fi, err := f.Lstat(newPath); err == nil {
		// Found under the new name: another item, unless it is this one (a
		// change of case on a case-insensitive disk). Remote files cannot
		// be identified (os.SameFile only knows local ones).
		if old, err := f.Lstat(oldPath); err != nil || !os.SameFile(old, fi) {
			return i18n.Errorf("files.already_exists", newName)
		}
	}
	return f.Rename(oldPath, newPath)
}

// FilesDelete deletes files and folders (recursively).
func (a *App) FilesDelete(tabID, side string, paths []string) error {
	f, err := a.fsFor(tabID, side)
	if err != nil {
		return err
	}
	for _, p := range paths {
		if p == "" || p == "/" || f.Dir(p) == p {
			return i18n.Errorf("files.deletion_refused", p)
		}
		if err := f.RemoveAll(p); err != nil {
			return i18n.Errorf("files.path_error", f.Base(p), err)
		}
	}
	return nil
}

// FilesOpenLocal opens a local file with the default application.
func (a *App) FilesOpenLocal(p string) error { return osutil.OpenWithSystem(p) }

// checkName checks a name typed for an item of f: a single path element
// (files.ValidName), and never "\", even where it is valid (POSIX): typed,
// it is meant as a separator.
func checkName(f files.FS, name string) error {
	if !files.ValidName(f, name) || strings.Contains(name, `\`) {
		return i18n.Errorf("files.invalid_name", name)
	}
	return nil
}

// FilesTransfer queues a copy: "upload" copies local sources into a remote
// folder, "download" remote sources into a local folder. Existing files are
// overwritten (the UI asks first).
func (a *App) FilesTransfer(tabID, direction string, sources []string, destDir string) (Transfer, error) {
	t, err := a.sftpTab(tabID)
	if err != nil {
		return Transfer{}, err
	}
	if len(sources) == 0 {
		return Transfer{}, i18n.Error("files.no_file_selected")
	}
	if direction != "upload" && direction != "download" {
		return Transfer{}, i18n.Errorf("files.unknown_transfer_direction", direction)
	}
	label := path.Base(filepath.ToSlash(sources[0]))
	if len(sources) > 1 {
		label += fmt.Sprintf(" + %d", len(sources)-1)
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &transferJob{
		t: Transfer{
			ID: fmt.Sprintf("xfer-%d", a.fx.seq.Add(1)), TabID: tabID, Direction: direction,
			Label: label, DestDir: destDir, State: "queued",
		},
		sources: sources, ctx: ctx, cancel: cancel, queued: make(chan struct{}),
	}
	// Once queued, job.t belongs to runTransfer (a later read would race with
	// it): the "queued" state is a copy, reported before the runner reports
	// anything (it waits for job.queued: a late "queued" event would
	// overwrite the final state in the UI). Producers are serialized by
	// fx.mu, so the send below never blocks.
	queued := job.t
	a.fx.mu.Lock()
	if a.fx.tabs[tabID] != t {
		// Closed (or reconnected) since: its runner is gone.
		a.fx.mu.Unlock()
		cancel()
		return Transfer{}, i18n.Error("files.sftp_session_closed")
	}
	if len(t.queue) == cap(t.queue) {
		a.fx.mu.Unlock()
		cancel()
		return Transfer{}, i18n.Error("files.too_many_pending_transfers")
	}
	a.fx.jobs[queued.ID] = job
	t.queue <- job
	a.fx.mu.Unlock()
	a.emit("xfer:update", queued)
	close(job.queued)
	return queued, nil
}

// FilesCancel cancels a queued or running transfer.
func (a *App) FilesCancel(transferID string) {
	a.fx.mu.Lock()
	j, ok := a.fx.jobs[transferID]
	a.fx.mu.Unlock()
	if ok {
		j.cancel()
	}
}

func (a *App) forgetJob(j *transferJob) {
	a.fx.mu.Lock()
	delete(a.fx.jobs, j.t.ID)
	a.fx.mu.Unlock()
	j.cancel()
}

// runTransfers runs the tab's transfers one after the other. Once the tab
// is closed, the transfers still queued (canceled by the close) end as
// canceled.
func (a *App) runTransfers(tab *sftpTab) {
	if tab.done != nil {
		defer close(tab.done)
	}
	for {
		select {
		case <-tab.stop:
			for {
				select {
				case job := <-tab.queue:
					a.runTransfer(tab, job)
				default:
					return
				}
			}
		case job := <-tab.queue:
			a.runTransfer(tab, job)
		}
	}
}

func (a *App) runTransfer(tab *sftpTab, job *transferJob) {
	defer a.forgetJob(job)
	<-job.queued
	t := &job.t
	if job.ctx.Err() != nil {
		t.State = "canceled"
		a.emit("xfer:update", *t)
		return
	}
	t.State = "running"
	a.emit("xfer:update", *t)
	remote := files.Remote{C: tab.s.Client}
	var src, dst files.FS = files.Local{}, remote
	if t.Direction == "download" {
		src, dst = remote, files.Local{}
	}
	err := files.Copy(job.ctx, src, job.sources, dst, t.DestDir, func(done, total int64, current string) {
		t.Done, t.Total, t.Current = done, total, current
		a.emit("xfer:update", *t)
	})
	switch {
	case err == nil:
		t.State = "done"
	case errors.Is(err, context.Canceled) || job.ctx.Err() != nil:
		// Canceled, or the tab closed: closing the session may fail the
		// copy before it notices the cancellation.
		t.State = "canceled"
	default:
		t.State, t.Error = "error", err.Error()
	}
	t.Current = ""
	a.emit("xfer:update", *t)
}

// ---------------------------------------------------------------- RDP drag and drop

// DropResult tells where dropped files were copied.
type DropResult struct {
	Count int    `json:"count"`
	Dir   string `json:"dir"`
	Share string `json:"share"` // path in the session
}

// RDPDropFiles copies files dropped on an RDP session into the exchange
// folder, redirected in the session as \\tsclient\Transferts. Existing names
// are kept: the copies get a " (2)" suffix.
func (a *App) RDPDropFiles(paths []string) (DropResult, error) {
	s := a.store.Settings()
	if !s.RDPDropFolder {
		return DropResult{}, i18n.Error("files.exchange_folder_disabled_in")
	}
	dir := s.DropDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return DropResult{}, err
	}
	pairs := make([]files.Pair, 0, len(paths))
	// Names given to the previous items of this drop count as taken: the same
	// name dropped twice (from different folders) must not reuse a path whose
	// copy has not been made yet.
	reserved := reservedFS{taken: map[string]bool{}}
	for _, p := range paths {
		dst, err := files.UniqueName(reserved, dir, filepath.Base(p))
		if err != nil {
			return DropResult{}, err
		}
		reserved.taken[dst] = true
		pairs = append(pairs, files.Pair{Src: p, Dst: dst})
	}
	if err := files.CopyPairs(context.Background(), files.Local{}, pairs, files.Local{}, nil); err != nil {
		return DropResult{}, err
	}
	return DropResult{Count: len(paths), Dir: dir, Share: `\\tsclient\` + store.DropDriveName}, nil
}

// reservedFS is the local file system where the reserved paths exist too.
type reservedFS struct {
	files.Local
	taken map[string]bool
}

func (r reservedFS) Stat(p string) (fs.FileInfo, error) {
	if r.taken[p] {
		return nil, fs.ErrExist
	}
	return r.Local.Stat(p)
}

// OpenDropFolder shows the exchange folder in the file manager.
func (a *App) OpenDropFolder() error {
	dir := a.store.Settings().DropDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return osutil.OpenWithSystem(dir)
}
