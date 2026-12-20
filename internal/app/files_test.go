package app

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"

	"privsock/internal/files"
	"privsock/internal/sshterm"
	"privsock/internal/store"
)

// realDir returns a temporary directory with symbolic links resolved
// (/var → /private/var on macOS), as listings report it.
func realDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func names(entries []files.Entry) string {
	var out []string
	for _, e := range entries {
		n := e.Name
		if e.Dir {
			n += "/"
		}
		out = append(out, n)
	}
	return strings.Join(out, ",")
}

// ---------------------------------------------------------------- local pane

func TestLocalPane(t *testing.T) {
	a := newTestApp(t)
	home, _ := os.UserHomeDir()
	root := realDir(t)
	writeFile(t, filepath.Join(root, "b.txt"), "bbb")
	writeFile(t, filepath.Join(root, "A.txt"), "a")
	writeFile(t, filepath.Join(root, "zdir", "inner.txt"), "inner")

	l, err := a.FilesList("", "local", root)
	if err != nil {
		t.Fatal(err)
	}
	if l.Path != root || l.Parent != filepath.Dir(root) {
		t.Fatalf("path %q parent %q", l.Path, l.Parent)
	}
	if got := names(l.Entries); got != "zdir/,A.txt,b.txt" {
		t.Fatalf("entries %s (folders first, case-insensitive order)", got)
	}
	if e := l.Entries[2]; e.Size != 3 || e.Path != filepath.Join(root, "b.txt") || e.ModTime == 0 {
		t.Fatalf("entry %+v", e)
	}

	// Home folder by default, relative paths made absolute, no parent at the root.
	if l, err := a.FilesList("", "local", ""); err != nil || l.Path != home {
		t.Fatalf("home listing %q (%v), want %q", l.Path, err, home)
	}
	wd, _ := os.Getwd()
	if l, err := a.FilesList("", "local", "."); err != nil || l.Path != wd {
		t.Fatalf("relative listing %q (%v)", l.Path, err)
	}
	if l, err := a.FilesList("", "local", "/"); err != nil || l.Parent != "" {
		t.Fatalf("root listing parent %q (%v)", l.Parent, err)
	}
	_, err = a.FilesList("", "local", filepath.Join(root, "missing"))
	wantErr(t, err, "missing")

	// New folder.
	p, err := a.FilesMkdir("", "local", root, "new")
	if err != nil || p != filepath.Join(root, "new") {
		t.Fatalf("mkdir %q %v", p, err)
	}
	if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
		t.Fatal("folder not created")
	}
	_, err = a.FilesMkdir("", "local", root, "new")
	wantErr(t, err, "«\u202fnew\u202f» existe déjà")
	for _, bad := range []string{"", ".", "..", "a/b", `a\b`, "a\x00b"} {
		_, err = a.FilesMkdir("", "local", root, bad)
		wantErr(t, err, "nom invalide")
		wantErr(t, a.FilesRename("", "local", filepath.Join(root, "b.txt"), bad), "nom invalide")
	}

	// Rename within the folder.
	if err := a.FilesRename("", "local", filepath.Join(root, "b.txt"), "c.txt"); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(root, "c.txt")) != "bbb" {
		t.Fatal("rename lost the content")
	}
	wantErr(t, a.FilesRename("", "local", filepath.Join(root, "c.txt"), "A.txt"), "«\u202fA.txt\u202f» existe déjà")
	if readFile(t, filepath.Join(root, "A.txt")) != "a" {
		t.Fatal("rename overwrote an existing file")
	}

	// Recursive delete, with the dangerous paths refused.
	if err := a.FilesDelete("", "local", []string{filepath.Join(root, "zdir"), filepath.Join(root, "c.txt")}); err != nil {
		t.Fatal(err)
	}
	l, _ = a.FilesList("", "local", root)
	if got := names(l.Entries); got != "new/,A.txt" {
		t.Fatalf("after delete: %s", got)
	}
	for _, bad := range []string{"", "/"} {
		wantErr(t, a.FilesDelete("", "local", []string{bad}), "refusée")
	}
	if err := a.FilesDelete("", "local", []string{filepath.Join(root, "absent")}); err != nil {
		t.Fatalf("deleting a missing file: %v", err)
	}
}

func TestRemotePaneWithoutSession(t *testing.T) {
	a := newTestApp(t)
	_, err := a.FilesList("tab", "remote", "/")
	wantErr(t, err, "session SFTP fermée")
	_, err = a.FilesMkdir("tab", "remote", "/", "x")
	wantErr(t, err, "session SFTP fermée")
	wantErr(t, a.FilesRename("tab", "remote", "/x", "y"), "session SFTP fermée")
	wantErr(t, a.FilesDelete("tab", "remote", []string{"/x"}), "session SFTP fermée")
	_, err = a.FilesTransfer("tab", "upload", []string{"/x"}, "/")
	wantErr(t, err, "session SFTP fermée")
	a.SFTPClose("tab")    // unknown tab: no-op
	a.FilesCancel("nope") // unknown transfer: no-op
}

// ---------------------------------------------------------------- remote pane (in-process SFTP server)

// fakeSFTP serves dir over an in-memory SFTP connection and registers it as
// the file transfer tab tabID, as SFTPOpen does after the gateway login.
// start=false leaves the transfer queue stopped (call the returned function).
func fakeSFTP(t *testing.T, a *App, tabID, dir string, start bool) func() {
	t.Helper()
	cr, sw := io.Pipe()
	sr, cw := io.Pipe()
	srv, err := sftp.NewServer(struct {
		io.Reader
		io.WriteCloser
	}{sr, sw}, sftp.WithServerWorkingDirectory(dir))
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	go func() {
		_ = srv.Serve()
		close(served)
	}()
	client, err := sftp.NewClientPipe(cr, cw)
	if err != nil {
		t.Fatal(err)
	}
	end := func() {
		// Closing both directions ends the client and the server loops.
		cw.Close()
		sw.Close()
		client.Close()
	}
	tab := &sftpTab{s: &sshterm.SFTP{Client: client}, end: end, queue: make(chan *transferJob, 256), stop: make(chan struct{})}
	a.fx.mu.Lock()
	a.fx.tabs[tabID] = tab
	a.fx.mu.Unlock()
	run := func() { go a.runTransfers(tab) }
	if start {
		run()
	}
	t.Cleanup(func() {
		// Same as SFTPClose, without the gateway session to end.
		a.fx.mu.Lock()
		if a.fx.tabs[tabID] == tab {
			delete(a.fx.tabs, tabID)
			for _, j := range a.fx.jobs {
				if j.t.TabID == tabID {
					j.cancel()
				}
			}
			close(tab.stop)
		}
		a.fx.mu.Unlock()
		end()
		<-served
		srv.Close()
	})
	return run
}

// transferEvents collects the "xfer:update" events and returns a function
// waiting for the final state of a transfer.
func transferEvents(t *testing.T, a *App) func(id string) Transfer {
	t.Helper()
	ch := make(chan Transfer, 1024)
	a.onEmit = func(name string, data ...interface{}) {
		if name == "xfer:update" {
			ch <- data[0].(Transfer)
		}
	}
	return func(id string) Transfer {
		t.Helper()
		timeout := time.After(30 * time.Second)
		for {
			select {
			case tr := <-ch:
				if tr.ID != id {
					continue
				}
				switch tr.State {
				case "done", "error", "canceled":
					return tr
				}
			case <-timeout:
				t.Fatalf("transfer %s did not finish", id)
			}
		}
	}
}

func TestRemotePane(t *testing.T) {
	a := newTestApp(t)
	remote := realDir(t)
	writeFile(t, filepath.Join(remote, "r.txt"), "remote")
	writeFile(t, filepath.Join(remote, "rdir", "x.txt"), "x")
	fakeSFTP(t, a, "tab", remote, true)

	l, err := a.FilesList("tab", "remote", "")
	if err != nil {
		t.Fatal(err)
	}
	if l.Path != remote || l.Parent != filepath.Dir(remote) {
		t.Fatalf("remote home %q parent %q, want %q", l.Path, l.Parent, remote)
	}
	if got := names(l.Entries); got != "rdir/,r.txt" {
		t.Fatalf("remote entries %s", got)
	}
	if l, err := a.FilesList("tab", "remote", "/"); err != nil || l.Path != "/" || l.Parent != "" {
		t.Fatalf("remote root %+v %v", l.Path, err)
	}

	p, err := a.FilesMkdir("tab", "remote", remote, "made")
	if err != nil || p != remote+"/made" {
		t.Fatalf("remote mkdir %q %v", p, err)
	}
	_, err = a.FilesMkdir("tab", "remote", remote, "made")
	wantErr(t, err, "existe déjà")
	if err := a.FilesRename("tab", "remote", remote+"/r.txt", "s.txt"); err != nil {
		t.Fatal(err)
	}
	wantErr(t, a.FilesRename("tab", "remote", remote+"/s.txt", "made"), "«\u202fmade\u202f» existe déjà")
	if err := a.FilesDelete("tab", "remote", []string{remote + "/rdir"}); err != nil {
		t.Fatal(err)
	}
	l, _ = a.FilesList("tab", "remote", remote)
	if got := names(l.Entries); got != "made/,s.txt" {
		t.Fatalf("after remote operations: %s", got)
	}
	wantErr(t, a.FilesDelete("tab", "remote", []string{"/"}), "refusée")
}

func TestTransfers(t *testing.T) {
	a := newTestApp(t)
	wait := transferEvents(t, a)
	local, remote, back := realDir(t), realDir(t), realDir(t)
	writeFile(t, filepath.Join(local, "one.txt"), "first file")
	writeFile(t, filepath.Join(local, "tree", "sub", "deep.txt"), strings.Repeat("d", 300_000))
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(local, "one.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	fakeSFTP(t, a, "tab", remote, true)

	// Validation.
	_, err := a.FilesTransfer("tab", "upload", nil, remote)
	wantErr(t, err, "aucun fichier sélectionné")
	_, err = a.FilesTransfer("tab", "sideways", []string{"x"}, remote)
	wantErr(t, err, "sens de transfert inconnu\u00a0: sideways")

	// Upload a file and a folder tree.
	up, err := a.FilesTransfer("tab", "upload", []string{filepath.Join(local, "one.txt"), filepath.Join(local, "tree")}, remote)
	if err != nil {
		t.Fatal(err)
	}
	if up.State != "queued" || up.Label != "one.txt + 1" || up.Direction != "upload" || up.TabID != "tab" || up.DestDir != remote {
		t.Fatalf("queued transfer %+v", up)
	}
	if done := wait(up.ID); done.State != "done" || done.Total != 300_000+10 || done.Done != done.Total || done.Current != "" {
		t.Fatalf("upload finished as %+v", done)
	}
	if readFile(t, filepath.Join(remote, "tree", "sub", "deep.txt")) != strings.Repeat("d", 300_000) {
		t.Fatal("folder not uploaded recursively")
	}
	if fi, err := os.Stat(filepath.Join(remote, "one.txt")); err != nil || !fi.ModTime().Equal(old) {
		t.Fatalf("modification time not kept: %v %v", fi.ModTime(), err)
	}

	// Download them back into another local folder (overwriting is allowed).
	writeFile(t, filepath.Join(back, "one.txt"), "stale")
	down, err := a.FilesTransfer("tab", "download", []string{remote + "/one.txt", remote + "/tree"}, back)
	if err != nil {
		t.Fatal(err)
	}
	if done := wait(down.ID); done.State != "done" {
		t.Fatalf("download finished as %+v", done)
	}
	if readFile(t, filepath.Join(back, "one.txt")) != "first file" || readFile(t, filepath.Join(back, "tree", "sub", "deep.txt")) == "" {
		t.Fatal("download content")
	}

	// A missing source ends in error, the next transfers still run.
	bad, err := a.FilesTransfer("tab", "download", []string{remote + "/absent.txt"}, back)
	if err != nil {
		t.Fatal(err)
	}
	if done := wait(bad.ID); done.State != "error" || done.Error == "" {
		t.Fatalf("missing source finished as %+v", done)
	}
	again, _ := a.FilesTransfer("tab", "upload", []string{filepath.Join(local, "one.txt")}, remote+"/tree")
	if done := wait(again.ID); done.State != "done" {
		t.Fatalf("queue stuck after an error: %+v", done)
	}

	// Finished transfers are forgotten.
	a.fx.mu.Lock()
	n := len(a.fx.jobs)
	a.fx.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d finished transfers still tracked", n)
	}
}

func TestTransferCancelAndQueueLimit(t *testing.T) {
	a := newTestApp(t)
	wait := transferEvents(t, a)
	local, remote := realDir(t), realDir(t)
	writeFile(t, filepath.Join(local, "f.txt"), "data")
	start := fakeSFTP(t, a, "tab", remote, false) // queue not running yet

	canceled, err := a.FilesTransfer("tab", "upload", []string{filepath.Join(local, "f.txt")}, remote)
	if err != nil {
		t.Fatal(err)
	}
	kept, err := a.FilesTransfer("tab", "upload", []string{filepath.Join(local, "f.txt")}, remote+"/sub")
	if err != nil {
		t.Fatal(err)
	}
	if canceled.ID == kept.ID {
		t.Fatal("transfer IDs must be unique")
	}
	a.FilesCancel(canceled.ID)

	// Fill the queue up to its capacity (256 including the two above).
	for i := 2; i < 256; i++ {
		if _, err := a.FilesTransfer("tab", "upload", []string{filepath.Join(local, "missing")}, remote); err != nil {
			t.Fatalf("transfer %d: %v", i, err)
		}
	}
	_, err = a.FilesTransfer("tab", "upload", []string{filepath.Join(local, "f.txt")}, remote)
	wantErr(t, err, "trop de transferts en attente")
	a.fx.mu.Lock()
	n := len(a.fx.jobs)
	a.fx.mu.Unlock()
	if n != 256 {
		t.Fatalf("%d tracked transfers, the refused one must be forgotten", n)
	}

	if err := os.MkdirAll(filepath.Join(remote, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	start()
	if done := wait(canceled.ID); done.State != "canceled" {
		t.Fatalf("canceled transfer finished as %+v", done)
	}
	if _, err := os.Stat(filepath.Join(remote, "f.txt")); !os.IsNotExist(err) {
		t.Fatal("a canceled transfer copied its file")
	}
	if done := wait(kept.ID); done.State != "done" {
		t.Fatalf("transfer after a canceled one finished as %+v", done)
	}
}

// Closing a tab ends its queued transfers: each one reported canceled, then
// forgotten (they used to stay queued, without a final state).
func TestTransfersEndWhenTabCloses(t *testing.T) {
	a := newTestApp(t)
	wait := transferEvents(t, a)
	local, remote := realDir(t), realDir(t)
	writeFile(t, filepath.Join(local, "f.txt"), "data")
	start := fakeSFTP(t, a, "tab", remote, false) // queue not running yet
	var ids []string
	for range 10 {
		tr, err := a.FilesTransfer("tab", "upload", []string{filepath.Join(local, "f.txt")}, remote)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tr.ID)
	}
	a.SFTPClose("tab")
	start()
	for _, id := range ids {
		if done := wait(id); done.State != "canceled" {
			t.Fatalf("transfer of a closed tab finished as %+v", done)
		}
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		a.fx.mu.Lock()
		n := len(a.fx.jobs)
		a.fx.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d transfers of a closed tab still tracked", n)
		}
	}
	if _, err := os.Stat(filepath.Join(remote, "f.txt")); !os.IsNotExist(err) {
		t.Fatal("a transfer of a closed tab copied its file")
	}
	_, err := a.FilesTransfer("tab", "upload", []string{filepath.Join(local, "f.txt")}, remote)
	wantErr(t, err, "session SFTP fermée")
}

// A change of case only is a rename of the same file, allowed on a
// case-insensitive disk too (where the new name already "exists"); another
// file of that name is still protected.
func TestRenameCaseOnly(t *testing.T) {
	a := newTestApp(t)
	root := realDir(t)
	writeFile(t, filepath.Join(root, "a.txt"), "a")
	writeFile(t, filepath.Join(root, "b.txt"), "b")
	if err := a.FilesRename("", "local", filepath.Join(root, "a.txt"), "A.txt"); err != nil {
		t.Fatal(err)
	}
	l, err := a.FilesList("", "local", root)
	if err != nil || names(l.Entries) != "A.txt,b.txt" {
		t.Fatalf("after the rename: %s %v", names(l.Entries), err)
	}
	wantErr(t, a.FilesRename("", "local", filepath.Join(root, "A.txt"), "b.txt"), "«\u202fb.txt\u202f» existe déjà")
	if readFile(t, filepath.Join(root, "b.txt")) != "b" {
		t.Fatal("rename overwrote another file")
	}
}

// ---------------------------------------------------------------- RDP exchange folder

func TestRDPDropFiles(t *testing.T) {
	a := newTestApp(t)
	home, _ := os.UserHomeDir()
	src := realDir(t)
	writeFile(t, filepath.Join(src, "report.pdf"), "pdf v1")
	writeFile(t, filepath.Join(src, "folder", "a.txt"), "a")
	writeFile(t, filepath.Join(src, "noext"), "n")

	// Default exchange folder: ~/Privsock Transferts, created on demand.
	dropDir := filepath.Join(home, "Privsock Transferts")
	res, err := a.RDPDropFiles([]string{filepath.Join(src, "report.pdf"), filepath.Join(src, "folder"), filepath.Join(src, "noext")})
	if err != nil {
		t.Fatal(err)
	}
	if res != (DropResult{Count: 3, Dir: dropDir, Share: `\\tsclient\Transferts`}) {
		t.Fatalf("drop result %+v", res)
	}
	if readFile(t, filepath.Join(dropDir, "report.pdf")) != "pdf v1" || readFile(t, filepath.Join(dropDir, "folder", "a.txt")) != "a" {
		t.Fatal("dropped items not copied")
	}

	// Existing names are kept: the copies get " (2)", " (3)"…
	writeFile(t, filepath.Join(src, "report.pdf"), "pdf v2")
	for i := 0; i < 2; i++ {
		if _, err := a.RDPDropFiles([]string{filepath.Join(src, "report.pdf"), filepath.Join(src, "folder"), filepath.Join(src, "noext")}); err != nil {
			t.Fatal(err)
		}
	}
	l, err := a.FilesList("", "local", dropDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(l.Entries); got != "folder/,folder (2)/,folder (3)/,noext,noext (2),noext (3),report (2).pdf,report (3).pdf,report.pdf" {
		t.Fatalf("exchange folder content: %s", got)
	}
	if readFile(t, filepath.Join(dropDir, "report.pdf")) != "pdf v1" || readFile(t, filepath.Join(dropDir, "report (2).pdf")) != "pdf v2" {
		t.Fatal("an existing file was overwritten")
	}

	// Two dropped items with the same name in one gesture both arrive.
	other := realDir(t)
	writeFile(t, filepath.Join(other, "same.txt"), "from other")
	writeFile(t, filepath.Join(src, "same.txt"), "from src")
	if _, err := a.RDPDropFiles([]string{filepath.Join(src, "same.txt"), filepath.Join(other, "same.txt")}); err != nil {
		t.Fatal(err)
	}
	got := []string{readFile(t, filepath.Join(dropDir, "same.txt"))}
	if b, err := os.ReadFile(filepath.Join(dropDir, "same (2).txt")); err == nil {
		got = append(got, string(b))
	}
	if strings.Join(got, "|") != "from src|from other" {
		t.Fatalf("same-name drop lost a file: %q", got)
	}

	// A missing source is reported.
	_, err = a.RDPDropFiles([]string{filepath.Join(src, "absent")})
	wantErr(t, err, "absent")

	// Custom exchange folder.
	custom := filepath.Join(realDir(t), "x", "drop")
	s := a.GetSettings()
	s.RDPDropDir = custom
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	res, err = a.RDPDropFiles([]string{filepath.Join(src, "noext")})
	if err != nil || res.Dir != custom || readFile(t, filepath.Join(custom, "noext")) != "n" {
		t.Fatalf("custom folder: %+v %v", res, err)
	}

	// Disabled in the settings.
	s.RDPDropFolder = false
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	_, err = a.RDPDropFiles([]string{filepath.Join(src, "noext")})
	wantErr(t, err, "le dossier d'échange est désactivé")
	if store.DropDriveName != "Transferts" {
		t.Fatal("drive name changed: update the share path")
	}
}
