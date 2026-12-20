package files

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"privsock/internal/i18n"
)

// hostileFS is the local disk, except that one folder lists entries with the
// given names (as a hostile SFTP server could).
type hostileFS struct {
	Local
	dir   string
	names []string
}

type fakeInfo struct{ name string }

func (i fakeInfo) Name() string       { return i.name }
func (i fakeInfo) Size() int64        { return 1 }
func (i fakeInfo) Mode() fs.FileMode  { return 0o644 }
func (i fakeInfo) ModTime() time.Time { return time.Time{} }
func (i fakeInfo) IsDir() bool        { return false }
func (i fakeInfo) Sys() any           { return nil }

func (h hostileFS) ReadDir(dir string) ([]fs.FileInfo, error) {
	if dir != h.dir {
		return h.Local.ReadDir(dir)
	}
	out := []fs.FileInfo{fakeInfo{"ok.txt"}}
	for _, n := range h.names {
		out = append(out, fakeInfo{n})
	}
	return out, nil
}

func TestHostileNames(t *testing.T) {
	t.Parallel()
	src, dst := t.TempDir(), t.TempDir()
	dir := filepath.Join(src, "dir")
	write(t, filepath.Join(dir, "ok.txt"), []byte("ok"))
	names := []string{"../../escaped.txt", "..", ".", "", "/abs.txt", "a/b", "nul\x00.txt"}
	if filepath.Separator == '\\' {
		names = append(names, `..\x.txt`, `C:x.txt`)
	}
	for _, n := range names {
		h := hostileFS{dir: dir, names: []string{n}}
		err := Copy(context.Background(), h, []string{dir}, Local{}, dst, nil)
		if want := i18n.Tf("files.invalid_name", n); err == nil || err.Error() != want {
			t.Errorf("Copy with entry %q: %v, want an invalid name error", n, err)
		}
		entries, err := List(h, dir)
		if err != nil || len(entries) != 1 || entries[0].Name != "ok.txt" || entries[0].Path != filepath.Join(dir, "ok.txt") {
			t.Errorf("List with entry %q: %+v %v", n, entries, err)
		}
	}
	// Nothing was written outside the destination (nor inside: the plan fails first).
	for _, p := range []string{filepath.Join(src, "escaped.txt"), filepath.Join(filepath.Dir(dst), "escaped.txt"), "/abs.txt"} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s written", p)
		}
	}
	if entries, _ := os.ReadDir(dst); len(entries) != 0 {
		t.Errorf("destination not empty: %v", entries)
	}
	// A backslash is an ordinary character in POSIX names.
	if filepath.Separator == '/' {
		if _, err := childPath(Local{}, dst, `back\slash`); err != nil {
			t.Error(err)
		}
	}
}

// UniqueName stops on an error other than "does not exist" instead of
// looping forever.
type statErrFS struct {
	Local
	calls atomic.Int64
}

func (s *statErrFS) Stat(string) (fs.FileInfo, error) {
	s.calls.Add(1)
	return nil, fs.ErrPermission
}

type existsFS struct{ Local }

func (existsFS) Stat(p string) (fs.FileInfo, error) { return fakeInfo{filepath.Base(p)}, nil }

func TestUniqueNameErrors(t *testing.T) {
	t.Parallel()
	f := &statErrFS{}
	if _, err := UniqueName(f, t.TempDir(), "a.txt"); !errors.Is(err, fs.ErrPermission) || f.calls.Load() != 1 {
		t.Fatalf("err = %v after %d calls, want a permission error", err, f.calls.Load())
	}
	if _, err := UniqueName(existsFS{}, t.TempDir(), "a.txt"); err == nil {
		t.Fatal("expected an error when every name is taken")
	}
}

// An existing file is replaced only by a complete copy: a failed or canceled
// overwrite leaves the original and no temporary file.
type failingFS struct {
	FS
	cancel context.CancelFunc // nil: fail with an I/O error
}

type failingWriter struct {
	io.WriteCloser
	f *failingFS
	n int
}

var errDiskFull = errors.New("disk full")

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.n += len(p); w.n > 1<<20 {
		if w.f.cancel == nil {
			return 0, errDiskFull
		}
		w.f.cancel()
	}
	return w.WriteCloser.Write(p)
}

func (f *failingFS) Create(p string) (io.WriteCloser, error) {
	w, err := f.FS.Create(p)
	if err != nil {
		return nil, err
	}
	return &failingWriter{WriteCloser: w, f: f}, nil
}

func TestOverwriteKeepsOriginalOnFailure(t *testing.T) {
	t.Parallel()
	for _, s := range sides(t) {
		t.Run(s.name, func(t *testing.T) {
			src, root := t.TempDir(), t.TempDir()
			write(t, filepath.Join(src, "big.bin"), randomData(3<<20, 4))
			write(t, filepath.Join(root, "big.bin"), []byte("original"))
			for _, canceled := range []bool{false, true} {
				ctx, cancel := context.WithCancel(context.Background())
				f := &failingFS{FS: s.fs}
				if canceled {
					f.cancel = cancel
				}
				err := Copy(ctx, Local{}, []string{filepath.Join(src, "big.bin")}, f, s.path(root), nil)
				cancel()
				if canceled && !errors.Is(err, context.Canceled) || !canceled && err == nil {
					t.Fatalf("canceled=%v: err = %v", canceled, err)
				}
				if b, _ := os.ReadFile(filepath.Join(root, "big.bin")); string(b) != "original" {
					t.Fatalf("canceled=%v: original replaced (%d bytes)", canceled, len(b))
				}
				if entries, _ := os.ReadDir(root); len(entries) != 1 {
					t.Fatalf("canceled=%v: temporary file left: %v", canceled, entries)
				}
			}
			// A complete copy replaces it.
			if err := Copy(context.Background(), Local{}, []string{filepath.Join(src, "big.bin")}, s.fs, s.path(root), nil); err != nil {
				t.Fatal(err)
			}
			if info, _ := os.Stat(filepath.Join(root, "big.bin")); info == nil || info.Size() != 3<<20 {
				t.Fatalf("overwrite: %v", info)
			}
			if entries, _ := os.ReadDir(root); len(entries) != 1 {
				t.Fatalf("temporary file left: %v", entries)
			}
		})
	}
}

// renameFS is the local disk whose Rename fails, as decided by fail (an SFTP
// v3 server that cannot replace a file, then a failure in the middle).
type renameFS struct {
	Local
	fail  func(n int, oldPath, newPath string) bool // n: the call, from 1
	calls int
}

var errRename = errors.New("rename refused")

func (r *renameFS) Rename(o, n string) error {
	r.calls++
	if r.fail(r.calls, o, n) {
		return errRename
	}
	return r.Local.Rename(o, n)
}

// The original is never lost when the complete copy cannot take its place:
// still in place when it can be put back, otherwise kept aside and named.
func TestReplaceNeverLosesTheOriginal(t *testing.T) {
	t.Parallel()
	target := func(dir string) string { return filepath.Join(dir, "doc.txt") }
	for name, c := range map[string]struct {
		fail     func(n int, o, nw string) bool
		restored bool // the original is back in place
	}{
		// tmp→p refused (exists), p moved aside, tmp→p refused again: put back.
		"put back": {fail: func(n int, o, nw string) bool { return filepath.Base(nw) == "doc.txt" && !strings.Contains(o, ".old") }, restored: true},
		// …and putting it back fails too: kept aside.
		"kept aside": {fail: func(n int, o, nw string) bool { return filepath.Base(nw) == "doc.txt" }},
		// Cannot even move it aside: untouched.
		"untouched": {fail: func(int, string, string) bool { return true }, restored: true},
	} {
		t.Run(name, func(t *testing.T) {
			src, dst := t.TempDir(), t.TempDir()
			write(t, target(src), []byte("new"))
			write(t, target(dst), []byte("original"))
			err := Copy(context.Background(), Local{}, []string{target(src)}, &renameFS{fail: c.fail}, dst, nil)
			if err == nil {
				t.Fatal("no error")
			}
			found := false
			entries, _ := os.ReadDir(dst)
			for _, e := range entries {
				if b, _ := os.ReadFile(filepath.Join(dst, e.Name())); string(b) == "original" {
					found = true
					if c.restored != (e.Name() == "doc.txt") {
						t.Errorf("original at %s", e.Name())
					}
					if !c.restored && !strings.Contains(err.Error(), e.Name()) {
						t.Errorf("error %q does not say where the original is (%s)", err, e.Name())
					}
				}
			}
			if !found {
				t.Fatalf("original lost: %v (%v)", entries, err)
			}
			if c.restored && len(entries) != 1 {
				t.Fatalf("files left: %v", entries)
			}
		})
	}

	// Rename cannot replace, everything else works: replaced, nothing left.
	src, dst := t.TempDir(), t.TempDir()
	write(t, target(src), []byte("new"))
	write(t, target(dst), []byte("original"))
	first := func(n int, _, _ string) bool { return n == 1 }
	if err := Copy(context.Background(), Local{}, []string{target(src)}, &renameFS{fail: first}, dst, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target(dst)); string(b) != "new" {
		t.Fatalf("not replaced: %q", b)
	}
	if entries, _ := os.ReadDir(dst); len(entries) != 1 {
		t.Fatalf("files left: %v", entries)
	}
}

// A cancellation interrupts a read blocked in the source.
type blockingFS struct {
	Local
	reading chan struct{}
}

type blockingReader struct {
	reading chan struct{}
	closed  chan struct{}
}

func (b *blockingReader) Read([]byte) (int, error) {
	close(b.reading)
	<-b.closed
	return 0, os.ErrClosed
}

func (b *blockingReader) Close() error { close(b.closed); return nil }

func (f blockingFS) Open(string) (io.ReadCloser, error) {
	return &blockingReader{reading: f.reading, closed: make(chan struct{})}, nil
}

func TestCancelUnblocksRead(t *testing.T) {
	t.Parallel()
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "a.bin"), []byte("data"))
	f := blockingFS{reading: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Copy(ctx, f, []string{filepath.Join(src, "a.bin")}, Local{}, dst, nil) }()
	<-f.reading
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocked read not interrupted by the cancellation")
	}
	if entries, _ := os.ReadDir(dst); len(entries) != 0 {
		t.Fatalf("files left: %v", entries)
	}
}

// ValidName follows the path syntax of each side: ':' and '\' are ordinary
// characters in POSIX names (a server, or a local macOS / Linux disk), a
// drive, a data stream or a separator in Windows ones.
func TestValidName(t *testing.T) {
	t.Parallel()
	for _, n := range []string{"", ".", "..", "/", "a/b", "nul\x00.txt"} {
		if ValidName(Remote{}, n) || ValidName(Local{}, n) {
			t.Errorf("%q valid", n)
		}
	}
	for _, n := range []string{"a.txt", "...", "a:b", `back\slash`, " spaced "} {
		if !ValidName(Remote{}, n) {
			t.Errorf("%q invalid on the server", n)
		}
	}
	windows := filepath.Separator == '\\'
	for _, n := range []string{"a:b", `back\slash`, "C:"} {
		if ValidName(Local{}, n) == windows {
			t.Errorf("%q locally: valid=%v", n, !windows)
		}
	}
}
