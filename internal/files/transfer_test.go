package files

// Functional transfer scenarios between the local disk and an in-process SFTP
// server (github.com/pkg/sftp over a pipe, serving the local file system).

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// side is one FS implementation, with the conversion of a local path to its paths.
type side struct {
	name string
	fs   FS
	path func(local string) string
}

func sides(t *testing.T) []side {
	return []side{
		{"local", Local{}, func(p string) string { return p }},
		{"remote", remote(t), filepath.ToSlash},
	}
}

// treeEntry describes a file ("" content for none) or a folder of a tree.
type treeEntry struct {
	dir     bool
	content string
	mtime   time.Time
}

var baseTime = time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)

// sampleTree has nested and empty folders, unicode names and spaces.
func sampleTree() map[string]treeEntry {
	tree := map[string]treeEntry{
		"empty":                   {dir: true},
		"a":                       {dir: true},
		"a/b":                     {dir: true},
		"a/b/c":                   {dir: true},
		"a/b/c/empty too":         {dir: true},
		"a/b/c/deep.txt":          {content: "deep"},
		"a/zero.bin":              {content: ""},
		"café crème.txt":          {content: "unicode é"},
		"with space":              {dir: true},
		"with space/x y.bin":      {content: strings.Repeat("xy", 40_000)},
		"日本語":                     {dir: true},
		"日本語/ファイル.md":             {content: "# 見出し"},
		"a/b/UPPER and lower.TXT": {content: "case"},
	}
	i := 0
	for _, k := range sortedKeys(tree) {
		if e := tree[k]; !e.dir {
			e.mtime = baseTime.Add(time.Duration(i) * time.Hour)
			tree[k] = e
			i++
		}
	}
	return tree
}

func sortedKeys(m map[string]treeEntry) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func makeTree(t *testing.T, root string, tree map[string]treeEntry) {
	t.Helper()
	for _, rel := range sortedKeys(tree) {
		e := tree[rel]
		p := filepath.Join(root, filepath.FromSlash(rel))
		if e.dir {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		write(t, p, []byte(e.content))
		if err := os.Chtimes(p, e.mtime, e.mtime); err != nil {
			t.Fatal(err)
		}
	}
}

// readTree reads a local tree back (paths relative to root, with slashes).
func readTree(t *testing.T, root string) map[string]treeEntry {
	t.Helper()
	got := map[string]treeEntry{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			got[rel] = treeEntry{dir: true}
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		got[rel] = treeEntry{content: string(data), mtime: info.ModTime().UTC()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func compareTrees(t *testing.T, what string, got, want map[string]treeEntry) {
	t.Helper()
	if !reflect.DeepEqual(sortedKeys(got), sortedKeys(want)) {
		t.Fatalf("%s: entries\n got  %q\n want %q", what, sortedKeys(got), sortedKeys(want))
	}
	for k, w := range want {
		g := got[k]
		if g.dir != w.dir || g.content != w.content {
			t.Fatalf("%s: %s differs (dir %v/%v, %d/%d bytes)", what, k, g.dir, w.dir, len(g.content), len(w.content))
		}
		// SFTP carries modification times in whole seconds.
		if !w.dir && !g.mtime.Truncate(time.Second).Equal(w.mtime) {
			t.Fatalf("%s: %s modified %v, want %v", what, k, g.mtime, w.mtime)
		}
	}
}

func treeSize(tree map[string]treeEntry) int64 {
	var n int64
	for _, e := range tree {
		n += int64(len(e.content))
	}
	return n
}

// progressLog records progress reports and checks their consistency.
type progressLog struct {
	mu      sync.Mutex
	calls   int
	done    int64
	total   int64
	current string
	err     string
}

func (p *progressLog) report(done, total int64, current string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.calls > 0 && (done < p.done || total != p.total) {
		p.err = "progress went backwards or total changed"
	}
	if done > total {
		p.err = "done beyond total"
	}
	p.calls++
	p.done, p.total, p.current = done, total, current
}

func (p *progressLog) check(t *testing.T, want int64) {
	t.Helper()
	if p.err != "" {
		t.Fatal(p.err)
	}
	if p.calls == 0 || p.done != want || p.total != want || p.current != "" {
		t.Fatalf("last progress %d/%d %q after %d calls, want %d/%d \"\"", p.done, p.total, p.current, p.calls, want, want)
	}
}

func TestTransferTreeRoundTrip(t *testing.T) {
	t.Parallel()
	r := remote(t)
	src, up, down := t.TempDir(), t.TempDir(), t.TempDir()
	want := sampleTree()
	makeTree(t, filepath.Join(src, "project"), want)

	var p progressLog
	if err := Copy(context.Background(), Local{}, []string{filepath.Join(src, "project")}, r, filepath.ToSlash(up), p.report); err != nil {
		t.Fatal(err)
	}
	p.check(t, treeSize(want))
	compareTrees(t, "uploaded", readTree(t, filepath.Join(up, "project")), want)

	var q progressLog
	if err := Copy(context.Background(), r, []string{filepath.ToSlash(filepath.Join(up, "project"))}, Local{}, down, q.report); err != nil {
		t.Fatal(err)
	}
	q.check(t, treeSize(want))
	compareTrees(t, "downloaded", readTree(t, filepath.Join(down, "project")), want)
}

func TestTransferEmptySelection(t *testing.T) {
	t.Parallel()
	var p progressLog
	if err := Copy(context.Background(), Local{}, nil, Local{}, t.TempDir(), p.report); err != nil {
		t.Fatal(err)
	}
	p.check(t, 0)
}

func TestTransferMissingSource(t *testing.T) {
	t.Parallel()
	for _, s := range sides(t) {
		dst := t.TempDir()
		missing := s.path(filepath.Join(t.TempDir(), "missing.txt"))
		err := Copy(context.Background(), s.fs, []string{missing}, Local{}, dst, nil)
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s: err = %v, want not exist", s.name, err)
		}
		if entries, _ := os.ReadDir(dst); len(entries) != 0 {
			t.Fatalf("%s: destination modified: %v", s.name, entries)
		}
	}
}

// Copying a folder onto an existing one merges them: existing files are
// overwritten (the interface asks first), others are kept. UniqueName gives
// the "name (2)" destination used when nothing must be overwritten.
func TestCopyIntoExistingFolder(t *testing.T) {
	t.Parallel()
	for _, dst := range sides(t) {
		t.Run(dst.name, func(t *testing.T) {
			src, root := t.TempDir(), t.TempDir()
			makeTree(t, filepath.Join(src, "docs"), map[string]treeEntry{
				"a.txt":     {content: "new a", mtime: baseTime},
				"sub":       {dir: true},
				"sub/b.txt": {content: "new b", mtime: baseTime},
			})
			write(t, filepath.Join(src, "notes.txt"), []byte("notes"))
			write(t, filepath.Join(root, "docs", "a.txt"), []byte("old a, longer than the new one"))
			write(t, filepath.Join(root, "docs", "keep.txt"), []byte("keep"))
			write(t, filepath.Join(root, "notes.txt"), []byte("old notes"))

			dir := dst.path(root)
			err := CopyPairs(context.Background(), Local{}, []Pair{
				{Src: filepath.Join(src, "docs"), Dst: dst.fs.Join(dir, "docs")},
			}, dst.fs, nil)
			if err != nil {
				t.Fatal(err)
			}
			got := readTree(t, filepath.Join(root, "docs"))
			if got["a.txt"].content != "new a" || got["keep.txt"].content != "keep" || got["sub/b.txt"].content != "new b" {
				t.Fatalf("merged folder %+v", got)
			}

			// Without overwriting: "docs (2)" and "notes (2).txt".
			unique := func(name string) string {
				t.Helper()
				p, err := UniqueName(dst.fs, dir, name)
				if err != nil {
					t.Fatal(err)
				}
				return p
			}
			pairs := []Pair{
				{Src: filepath.Join(src, "docs"), Dst: unique("docs")},
				{Src: filepath.Join(src, "notes.txt"), Dst: unique("notes.txt")},
			}
			if pairs[0].Dst != dst.fs.Join(dir, "docs (2)") || pairs[1].Dst != dst.fs.Join(dir, "notes (2).txt") {
				t.Fatalf("unique names %+v", pairs)
			}
			if err := CopyPairs(context.Background(), Local{}, pairs, dst.fs, nil); err != nil {
				t.Fatal(err)
			}
			if old, _ := os.ReadFile(filepath.Join(root, "notes.txt")); string(old) != "old notes" {
				t.Fatalf("notes.txt overwritten: %q", old)
			}
			if got, _ := os.ReadFile(filepath.Join(root, "notes (2).txt")); string(got) != "notes" {
				t.Fatalf("notes (2).txt = %q", got)
			}
			if got := readTree(t, filepath.Join(root, "docs (2)")); len(got) != 3 || got["keep.txt"].dir {
				t.Fatalf("docs (2) = %+v", got)
			}
		})
	}
}

func TestUniqueNameCases(t *testing.T) {
	t.Parallel()
	for _, s := range sides(t) {
		t.Run(s.name, func(t *testing.T) {
			root := t.TempDir()
			dir := s.path(root)
			for _, n := range []string{"README", ".bashrc", "archive.tar.gz", "photo été.JPG", "folder.d"} {
				write(t, filepath.Join(root, n), nil)
			}
			if err := os.Mkdir(filepath.Join(root, "dir"), 0o755); err != nil {
				t.Fatal(err)
			}
			for name, want := range map[string]string{
				"new.txt":        "new.txt",
				"README":         "README (2)",
				".bashrc":        ".bashrc (2)", // a hidden file stays hidden
				"archive.tar.gz": "archive.tar (2).gz",
				"photo été.JPG":  "photo été (2).JPG",
				"dir":            "dir (2)", // folders too
				"folder.d":       "folder (2).d",
			} {
				if got, err := UniqueName(s.fs, dir, name); err != nil || got != s.fs.Join(dir, want) {
					t.Errorf("UniqueName(%q) = %q, %v, want %q", name, got, err, s.fs.Join(dir, want))
				}
			}
		})
	}
}

func TestFSOperations(t *testing.T) {
	t.Parallel()
	for _, s := range sides(t) {
		t.Run(s.name, func(t *testing.T) {
			root := t.TempDir()
			f, at := s.fs, func(rel string) string { return s.path(filepath.Join(root, filepath.FromSlash(rel))) }

			// Nested folder creation, idempotent.
			if err := f.MkdirAll(at("n1/n2/n3")); err != nil {
				t.Fatal(err)
			}
			if err := f.MkdirAll(at("n1/n2/n3")); err != nil {
				t.Fatalf("MkdirAll on an existing folder: %v", err)
			}
			if info, err := f.Stat(at("n1/n2/n3")); err != nil || !info.IsDir() {
				t.Fatalf("stat: %v %v", info, err)
			}
			// MkdirAll over a file fails.
			write(t, filepath.Join(root, "file.txt"), []byte("file"))
			if err := f.MkdirAll(at("file.txt/sub")); err == nil {
				t.Fatal("MkdirAll through a file succeeded")
			}

			// Rename a file and a folder (with content), unicode names.
			write(t, filepath.Join(root, "n1", "n2", "inner.txt"), []byte("inner"))
			if err := f.Rename(at("file.txt"), at("fichier renommé.txt")); err != nil {
				t.Fatal(err)
			}
			if err := f.Rename(at("n1"), at("dossier ü")); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(filepath.Join(root, "dossier ü", "n2", "inner.txt")); string(got) != "inner" {
				t.Fatalf("content after folder rename: %q", got)
			}
			if _, err := f.Stat(at("n1")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("old name still there: %v", err)
			}
			if err := f.Rename(at("missing"), at("other")); err == nil {
				t.Fatal("renaming a missing file succeeded")
			}

			// Recursive delete; deleting a missing path is not an error.
			if err := f.RemoveAll(at("dossier ü")); err != nil {
				t.Fatal(err)
			}
			if _, err := f.Stat(at("dossier ü")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("folder still there after RemoveAll: %v", err)
			}
			if err := f.RemoveAll(at("fichier renommé.txt")); err != nil {
				t.Fatal(err)
			}
			// Deleting a missing path: no error locally (os.RemoveAll), "not
			// exist" through SFTP (sftp.Client.RemoveAll).
			if err := f.RemoveAll(at("missing")); err != nil && !(s.name == "remote" && errors.Is(err, fs.ErrNotExist)) {
				t.Fatalf("RemoveAll of a missing path: %v", err)
			}
			if entries, _ := os.ReadDir(root); len(entries) != 0 {
				t.Fatalf("left behind: %v", entries)
			}

			// Path helpers.
			if got := f.Base(f.Join(at("x"), "y z.txt")); got != "y z.txt" {
				t.Fatalf("Base = %q", got)
			}
			if got := f.Dir(f.Join(at("x"), "y")); got != at("x") {
				t.Fatalf("Dir = %q", got)
			}
		})
	}
}

func TestListEntries(t *testing.T) {
	t.Parallel()
	for _, s := range sides(t) {
		t.Run(s.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, filepath.Join(root, "b.txt"), []byte("12345"))
			write(t, filepath.Join(root, "A.txt"), []byte("1"))
			write(t, filepath.Join(root, "c é.txt"), nil)
			if err := os.Chtimes(filepath.Join(root, "b.txt"), baseTime, baseTime); err != nil {
				t.Fatal(err)
			}
			for _, d := range []string{"Zeta", "alpha", "Beta"} {
				if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			links := runtime.GOOS != "windows"
			if links {
				for name, target := range map[string]string{"link-dir": "alpha", "link-file": "b.txt", "link-broken": "nowhere"} {
					if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
						t.Fatal(err)
					}
				}
			}

			dir := s.path(root)
			entries, err := List(s.fs, dir)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			byName := map[string]Entry{}
			for _, e := range entries {
				names = append(names, e.Name)
				byName[e.Name] = e
				if e.Path != s.fs.Join(dir, e.Name) {
					t.Fatalf("path %q for %q", e.Path, e.Name)
				}
			}
			want := []string{"alpha", "Beta", "Zeta", "A.txt", "b.txt", "c é.txt"}
			if links {
				// Folders first (a link to a folder is one), then case-insensitive order.
				want = []string{"alpha", "Beta", "link-dir", "Zeta", "A.txt", "b.txt", "c é.txt", "link-broken", "link-file"}
			}
			if !reflect.DeepEqual(names, want) {
				t.Fatalf("order %q, want %q", names, want)
			}
			if b := byName["b.txt"]; b.Size != 5 || b.Dir || b.Link || b.ModTime != baseTime.UnixMilli() || !strings.HasPrefix(b.Mode, "-") {
				t.Fatalf("b.txt %+v", b)
			}
			if a := byName["alpha"]; !a.Dir || a.Link || !strings.HasPrefix(a.Mode, "d") {
				t.Fatalf("alpha %+v", a)
			}
			if links {
				if l := byName["link-dir"]; !l.Dir || !l.Link {
					t.Fatalf("link-dir %+v", l)
				}
				if l := byName["link-file"]; l.Dir || !l.Link || l.Size != 5 {
					t.Fatalf("link-file %+v (size must be the target's)", l)
				}
				if l := byName["link-broken"]; l.Dir || !l.Link {
					t.Fatalf("link-broken %+v", l)
				}
			}
			if _, err := List(s.fs, s.path(filepath.Join(root, "missing"))); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("listing a missing folder: %v", err)
			}
		})
	}
}

func randomData(n int, seed int64) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(seed)).Read(b)
	return b
}

func TestLargeFileIntegrity(t *testing.T) {
	t.Parallel()
	r := remote(t)
	src, up, down := t.TempDir(), t.TempDir(), t.TempDir()
	data := randomData(6<<20+12345, 1) // not a multiple of the SFTP packet size
	sum := sha256.Sum256(data)
	write(t, filepath.Join(src, "big file.bin"), data)

	var p progressLog
	if err := Copy(context.Background(), Local{}, []string{filepath.Join(src, "big file.bin")}, r, filepath.ToSlash(up), p.report); err != nil {
		t.Fatal(err)
	}
	p.check(t, int64(len(data)))
	if err := Copy(context.Background(), r, []string{filepath.ToSlash(filepath.Join(up, "big file.bin"))}, Local{}, down, nil); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(up, "big file.bin"), filepath.Join(down, "big file.bin")} {
		got, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(data) || sha256.Sum256(got) != sum {
			t.Fatalf("%s: %d bytes, hash differs", p, len(got))
		}
	}

	// Overwriting a larger file with a smaller one truncates it.
	write(t, filepath.Join(src, "big file.bin"), []byte("small"))
	if err := Copy(context.Background(), Local{}, []string{filepath.Join(src, "big file.bin")}, r, filepath.ToSlash(up), nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(up, "big file.bin")); string(got) != "small" {
		t.Fatalf("overwritten file has %d bytes", len(got))
	}
}

// cancelFS cancels the transfer once n bytes have gone through a file it opened
// (source side) or created (destination side).
type cancelFS struct {
	FS
	n      int64
	cancel context.CancelFunc
	src    bool
}

type cancelReader struct {
	io.ReadCloser
	f    *cancelFS
	seen int64
}

func (c *cancelReader) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	if c.seen += int64(n); c.seen >= c.f.n {
		c.f.cancel()
	}
	return n, err
}

type cancelWriter struct {
	io.WriteCloser
	f    *cancelFS
	seen int64
}

func (c *cancelWriter) Write(p []byte) (int, error) {
	n, err := c.WriteCloser.Write(p)
	if c.seen += int64(n); c.seen >= c.f.n {
		c.f.cancel()
	}
	return n, err
}

func (c *cancelFS) Open(p string) (io.ReadCloser, error) {
	r, err := c.FS.Open(p)
	if err != nil || !c.src {
		return r, err
	}
	return &cancelReader{ReadCloser: r, f: c}, nil
}

func (c *cancelFS) Create(p string) (io.WriteCloser, error) {
	w, err := c.FS.Create(p)
	if err != nil || c.src {
		return w, err
	}
	return &cancelWriter{WriteCloser: w, f: c}, nil
}

// A transfer canceled in the middle of a file stops with context.Canceled,
// leaves no partial file and does not start the next files.
func TestCancelMidTransfer(t *testing.T) {
	t.Parallel()
	r := remote(t)
	data := randomData(4<<20, 2)
	for _, tc := range []struct {
		name     string
		src, dst func(cancel context.CancelFunc) FS
		srcPath  func(string) string
		dstPath  func(string) string
	}{
		{"upload", func(c context.CancelFunc) FS { return &cancelFS{FS: Local{}, n: 1 << 20, cancel: c, src: true} },
			func(context.CancelFunc) FS { return r }, func(p string) string { return p }, filepath.ToSlash},
		{"download", func(context.CancelFunc) FS { return r },
			func(c context.CancelFunc) FS { return &cancelFS{FS: Local{}, n: 1 << 20, cancel: c} }, filepath.ToSlash, func(p string) string { return p }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, dst := t.TempDir(), t.TempDir()
			write(t, filepath.Join(src, "dir", "1 big.bin"), data)
			write(t, filepath.Join(src, "next.txt"), []byte("next"))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var p progressLog
			sources := []string{tc.srcPath(filepath.Join(src, "dir")), tc.srcPath(filepath.Join(src, "next.txt"))}
			err := Copy(ctx, tc.src(cancel), sources, tc.dst(cancel), tc.dstPath(dst), p.report)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want context.Canceled", err)
			}
			if p.err != "" || p.done >= int64(len(data)) {
				t.Fatalf("progress %d/%d %s", p.done, p.total, p.err)
			}
			got := readTree(t, dst)
			if _, ok := got["dir/1 big.bin"]; ok {
				t.Fatalf("partial file left behind (%d bytes)", len(got["dir/1 big.bin"].content))
			}
			if _, ok := got["next.txt"]; ok {
				t.Fatal("next file copied after cancellation")
			}
		})
	}
}

func TestPermissionDenied(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions")
	}
	if os.Geteuid() == 0 {
		t.Skip("root bypasses permissions")
	}
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, "secret.txt"), []byte("secret"))
	write(t, filepath.Join(root, "ok.txt"), []byte("ok"))
	locked := filepath.Join(root, "locked")
	readOnly := filepath.Join(root, "read-only")
	write(t, filepath.Join(locked, "inside.txt"), []byte("x"))
	write(t, filepath.Join(readOnly, "victim.txt"), []byte("x"))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Chmod(filepath.Join(root, "secret.txt"), 0))
	must(os.Chmod(locked, 0))
	must(os.Chmod(readOnly, 0o555))
	t.Cleanup(func() {
		os.Chmod(locked, 0o755)
		os.Chmod(readOnly, 0o755)
	})

	for _, s := range sides(t) {
		at := func(rel string) string { return s.path(filepath.Join(root, rel)) }
		dst := t.TempDir()
		if err := Copy(context.Background(), s.fs, []string{at("secret.txt")}, Local{}, dst, nil); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("%s: reading an unreadable file: %v", s.name, err)
		} else if !strings.Contains(err.Error(), "secret.txt") {
			t.Errorf("%s: error does not name the file: %v", s.name, err)
		}
		if _, err := List(s.fs, at("locked")); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("%s: listing an unreadable folder: %v", s.name, err)
		}
		if err := Copy(context.Background(), s.fs, []string{at("locked")}, Local{}, dst, nil); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("%s: copying an unreadable folder: %v", s.name, err)
		}
		if err := Copy(context.Background(), Local{}, []string{filepath.Join(root, "ok.txt")}, s.fs, at("read-only"), nil); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("%s: writing into a read-only folder: %v", s.name, err)
		}
		if err := s.fs.MkdirAll(at("read-only/new")); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("%s: mkdir in a read-only folder: %v", s.name, err)
		}
		if err := s.fs.RemoveAll(at("read-only/victim.txt")); err == nil {
			t.Errorf("%s: deleting from a read-only folder succeeded", s.name)
		}
		if err := s.fs.Rename(at("read-only/victim.txt"), at("read-only/renamed.txt")); err == nil {
			t.Errorf("%s: renaming in a read-only folder succeeded", s.name)
		}
	}
	if _, err := os.Stat(filepath.Join(readOnly, "victim.txt")); err != nil {
		t.Fatalf("victim.txt: %v", err)
	}
}
