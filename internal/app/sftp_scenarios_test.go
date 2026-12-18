package app

// SFTP use cases through the bindings, against the SSH gateway of the tests
// with its SFTP subsystem (pkg/sftp serving a temporary folder).

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"privsock/internal/sshterm"
	"privsock/internal/testutil/sshtest"
)

// sftpScenario opens a file transfer tab on a gateway serving a fresh
// folder; it returns the folder and the event log.
func sftpScenario(t *testing.T, a *App, engine, tab string) (remote string, log *eventLog, info SFTPInfo) {
	t.Helper()
	useEngine(t, a, engine)
	keyPEM, pub := sshtest.NewClientKey(t)
	id := sshTarget(t, a, keyPEM)
	remote = realDir(t)
	srv := gatewayServer(t, pub, sshtest.Options{SFTPDir: remote})
	useSSHGateway(t, "127.0.0.1", srv.Port)
	log = recordEvents(a)
	info, err := a.SFTPOpen(tab, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.SFTPClose(tab) })
	return remote, log, info
}

// finalTransfer waits for the final state of a transfer.
func (l *eventLog) finalTransfer(t *testing.T, id string) Transfer {
	t.Helper()
	var final Transfer
	l.wait(t, "transfer "+id, func() bool {
		for _, d := range l.named("xfer:update") {
			if tr := d[0].(Transfer); tr.ID == id && (tr.State == "done" || tr.State == "error" || tr.State == "canceled") {
				final = tr
				return true
			}
		}
		return false
	})
	return final
}

// A file transfer tab with each engine: the home folders, a listing, a
// folder tree uploaded then downloaded with its modification times.
func TestSFTPScenario(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) {
			a := newTestApp(t)
			remote, log, info := sftpScenario(t, a, engine, "sftp-1")
			home, _ := os.UserHomeDir()
			if info.RemoteHome != remote || info.LocalHome != home {
				t.Fatalf("info %+v, want remote %s, local %s", info, remote, home)
			}
			want := []string{"credentials", "gateway", "session", "done"}
			if engine == sshterm.EngineOpenSSH {
				want = []string{"credentials", "gateway", "done"}
			}
			if got := log.stages("sftp-1"); !slices.Equal(got, want) {
				t.Fatalf("stages %v, want %v", got, want)
			}

			writeFile(t, filepath.Join(remote, "existing.txt"), "remote")
			l, err := a.FilesList("sftp-1", "remote", "")
			if err != nil || l.Path != remote || names(l.Entries) != "existing.txt" {
				t.Fatalf("listing %+v %v", l, err)
			}

			local, back := realDir(t), realDir(t)
			mtime := time.Date(2019, 8, 7, 6, 5, 4, 0, time.UTC)
			for p, content := range map[string]string{"tree/a.txt": "a", "tree/sub/b.txt": strings.Repeat("b", 200_000), "tree/été.txt": "unicode"} {
				full := filepath.Join(local, filepath.FromSlash(p))
				writeFile(t, full, content)
				if err := os.Chtimes(full, mtime, mtime); err != nil {
					t.Fatal(err)
				}
			}
			up, err := a.FilesTransfer("sftp-1", "upload", []string{filepath.Join(local, "tree")}, remote)
			if err != nil {
				t.Fatal(err)
			}
			if done := log.finalTransfer(t, up.ID); done.State != "done" || done.Done != 200_008 {
				t.Fatalf("upload %+v", done)
			}
			down, err := a.FilesTransfer("sftp-1", "download", []string{remote + "/tree"}, back)
			if err != nil {
				t.Fatal(err)
			}
			if done := log.finalTransfer(t, down.ID); done.State != "done" {
				t.Fatalf("download %+v", done)
			}
			for _, root := range []string{remote, back} {
				for _, p := range []string{"tree/a.txt", "tree/sub/b.txt", "tree/été.txt"} {
					info, err := os.Stat(filepath.Join(root, filepath.FromSlash(p)))
					if err != nil || !info.ModTime().Equal(mtime) {
						t.Fatalf("%s in %s: %v %v", p, root, info, err)
					}
				}
			}
			if readFile(t, filepath.Join(back, "tree", "sub", "b.txt")) != strings.Repeat("b", 200_000) {
				t.Fatal("content differs")
			}
		})
	}
}

// Closing the tab while a transfer runs: that transfer ends canceled (not
// in error, although closing the session fails its copy), and so do those
// queued behind it.
func TestSFTPCloseDuringTransfer(t *testing.T) {
	for _, engine := range engines {
		t.Run(engine, func(t *testing.T) {
			a := newTestApp(t)
			remote, log, _ := sftpScenario(t, a, engine, "sftp-1")
			local := realDir(t)
			big := filepath.Join(local, "big.bin")
			if err := os.WriteFile(big, make([]byte, 32<<20), 0o644); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(local, "small.txt"), "small")
			var once sync.Once
			log.setHook(func(name string, data []any) {
				// The first progress of the big file: the tab is closed (by
				// the interface: another goroutine) before the copy goes on.
				if tr, ok := data[0].(Transfer); ok && name == "xfer:update" && tr.State == "running" && tr.Done > 0 {
					once.Do(func() {
						go a.SFTPClose("sftp-1")
						for {
							if _, err := a.sftpTab("sftp-1"); err != nil {
								return // dropped, its transfers canceled
							}
							time.Sleep(time.Millisecond)
						}
					})
				}
			})
			var ids []string
			for _, src := range []string{big, filepath.Join(local, "small.txt"), filepath.Join(local, "small.txt")} {
				tr, err := a.FilesTransfer("sftp-1", "upload", []string{src}, remote)
				if err != nil {
					t.Fatal(err)
				}
				ids = append(ids, tr.ID)
			}
			for _, id := range ids {
				if done := log.finalTransfer(t, id); done.State != "canceled" || done.Error != "" {
					t.Fatalf("transfer %s ended as %+v", id, done)
				}
			}
			for _, n := range []string{"big.bin", "small.txt", ".big.bin.part"} {
				if _, err := os.Stat(filepath.Join(remote, n)); !os.IsNotExist(err) {
					t.Errorf("%s on the server: %v", n, err)
				}
			}
			if _, err := a.FilesList("sftp-1", "remote", ""); err == nil {
				t.Fatal("tab still connected")
			}
		})
	}
}
