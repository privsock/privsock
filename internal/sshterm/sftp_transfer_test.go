package sshterm

// Transfers through a real SFTP session (test SSH server with the pkg/sftp
// subsystem), with both engines, using the file transfer tab's code.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/pem"
	"errors"
	"io"
	"io/fs"
	mrand "math/rand"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"privsock/internal/files"
)

// openTestSFTP opens an SFTP session on a fresh test server.
func openTestSFTP(t *testing.T, engine string) *SFTP {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	sshPub, _ := ssh.NewPublicKey(pub)
	user := "john@example.cloud.1#acme@ec2-user@10.0.0.1"
	host, portStr, _ := net.SplitHostPort(startServer(t, sshPub, user))
	port, _ := strconv.Atoi(portStr)
	m := NewManager(t.TempDir(), &recorder{closed: make(chan string, 1)})
	s, err := m.OpenSFTP(Params{Engine: engine, Host: host, Port: port, User: user, PrivateKey: pem.EncodeToMemory(block)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestSFTPTransfersNative(t *testing.T) {
	t.Parallel()
	testSFTPTransfers(t, EngineNative)
}

func TestSFTPTransfersOpenSSH(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("ssh not installed")
	}
	t.Parallel()
	testSFTPTransfers(t, EngineOpenSSH)
}

func writeFile(t *testing.T, p string, data []byte, mtime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if !mtime.IsZero() {
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
}

// cancelingLocal is the local disk, canceling the transfer once n bytes have
// been written to a created file.
type cancelingLocal struct {
	files.Local
	n      int
	cancel context.CancelFunc
}

type cancelingWriter struct {
	io.WriteCloser
	c    *cancelingLocal
	seen int
}

func (w *cancelingWriter) Write(p []byte) (int, error) {
	n, err := w.WriteCloser.Write(p)
	if w.seen += n; w.seen >= w.c.n {
		w.c.cancel()
	}
	return n, err
}

func (c *cancelingLocal) Create(p string) (io.WriteCloser, error) {
	w, err := c.Local.Create(p)
	if err != nil {
		return nil, err
	}
	return &cancelingWriter{WriteCloser: w, c: c}, nil
}

func testSFTPTransfers(t *testing.T, engine string) {
	s := openTestSFTP(t, engine)
	remote := files.Remote{C: s.Client}
	rpath := filepath.ToSlash
	mtime := time.Date(2010, 6, 7, 8, 9, 10, 0, time.UTC)
	big := make([]byte, 5<<20+7)
	mrand.New(mrand.NewSource(3)).Read(big)
	bigSum := sha256.Sum256(big)

	src := t.TempDir()
	tree := map[string][]byte{
		"projet été/a/b/deep file.txt": []byte("deep"),
		"projet été/big.bin":           big,
		"projet été/日本語.txt":           []byte("unicode"),
	}
	for rel, data := range tree {
		writeFile(t, filepath.Join(src, filepath.FromSlash(rel)), data, mtime)
	}
	for _, d := range []string{"projet été/empty", "projet été/a/empty too"} {
		if err := os.MkdirAll(filepath.Join(src, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	checkTree := func(t *testing.T, root string) {
		t.Helper()
		for rel, data := range tree {
			p := filepath.Join(root, filepath.FromSlash(rel))
			got, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(data) || sha256.Sum256(got) != sha256.Sum256(data) {
				t.Fatalf("%s: content differs (%d bytes)", rel, len(got))
			}
			if info, _ := os.Stat(p); !info.ModTime().Equal(mtime) {
				t.Fatalf("%s: modified %v, want %v", rel, info.ModTime(), mtime)
			}
		}
		for _, d := range []string{"projet été/empty", "projet été/a/empty too"} {
			if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(d))); err != nil || !info.IsDir() {
				t.Fatalf("empty folder %s: %v", d, err)
			}
		}
	}

	up, down := t.TempDir(), t.TempDir()
	t.Run("upload", func(t *testing.T) {
		var done, total int64
		err := files.Copy(context.Background(), files.Local{}, []string{filepath.Join(src, "projet été")}, remote, rpath(up),
			func(d, all int64, _ string) { done, total = d, all })
		if err != nil {
			t.Fatal(err)
		}
		if want := int64(len(big) + 4 + 7); done != want || total != want {
			t.Fatalf("progress %d/%d, want %d", done, total, want)
		}
		checkTree(t, up)
	})

	t.Run("list", func(t *testing.T) {
		entries, err := files.List(remote, rpath(filepath.Join(up, "projet été")))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name)
		}
		want := []string{"a", "empty", "big.bin", "日本語.txt"}
		if len(names) != len(want) {
			t.Fatalf("entries %q, want %q", names, want)
		}
		for i := range want {
			if names[i] != want[i] {
				t.Fatalf("entries %q, want %q", names, want)
			}
		}
		if e := entries[2]; e.Size != int64(len(big)) || e.Dir || e.ModTime != mtime.UnixMilli() {
			t.Fatalf("big.bin %+v", e)
		}
	})

	t.Run("download", func(t *testing.T) {
		if err := files.Copy(context.Background(), remote, []string{rpath(filepath.Join(up, "projet été"))}, files.Local{}, down, nil); err != nil {
			t.Fatal(err)
		}
		checkTree(t, down)
		if got, _ := os.ReadFile(filepath.Join(down, "projet été", "big.bin")); sha256.Sum256(got) != bigSum {
			t.Fatal("big.bin hash differs")
		}
	})

	t.Run("cancel", func(t *testing.T) {
		dst := t.TempDir()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		local := &cancelingLocal{n: 1 << 20, cancel: cancel}
		err := files.Copy(ctx, remote, []string{rpath(filepath.Join(up, "projet été", "big.bin"))}, local, dst, nil)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if _, err := os.Stat(filepath.Join(dst, "big.bin")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("partial download left behind: %v", err)
		}
		// The session is still usable after a canceled transfer.
		if _, err := s.Stat(rpath(up)); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("manage", func(t *testing.T) {
		dir := rpath(filepath.Join(up, "projet été"))
		if err := remote.MkdirAll(dir + "/new/nested"); err != nil {
			t.Fatal(err)
		}
		if err := remote.Rename(dir+"/日本語.txt", dir+"/new/renamed file.txt"); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(filepath.Join(up, "projet été", "new", "renamed file.txt")); string(got) != "unicode" {
			t.Fatalf("renamed file = %q", got)
		}
		if got, err := files.UniqueName(remote, dir, "big.bin"); err != nil || got != dir+"/big (2).bin" {
			t.Fatalf("UniqueName = %q, %v", got, err)
		}
		if err := remote.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(up, "projet été")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("tree still there after recursive delete: %v", err)
		}
	})

	t.Run("permission denied", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("POSIX permissions, not root")
		}
		ro := filepath.Join(t.TempDir(), "read-only")
		if err := os.Mkdir(ro, 0o555); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(ro, 0o755)
		err := files.Copy(context.Background(), files.Local{}, []string{filepath.Join(src, "projet été", "日本語.txt")}, remote, rpath(ro), nil)
		if !errors.Is(err, fs.ErrPermission) {
			t.Fatalf("upload into a read-only folder: %v", err)
		}
	})
}
