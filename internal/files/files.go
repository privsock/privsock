// Package files lists and transfers files between the local disk and an SFTP
// server, for the file transfer tab. Both sides implement FS, so listing,
// renaming, deleting and recursive copies share the same code.
package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"

	"privsock/internal/i18n"
)

// FS is one side of a transfer.
type FS interface {
	ReadDir(dir string) ([]fs.FileInfo, error)
	Stat(p string) (fs.FileInfo, error)
	// Lstat does not follow a final symbolic link.
	Lstat(p string) (fs.FileInfo, error)
	MkdirAll(p string) error
	Rename(oldPath, newPath string) error
	RemoveAll(p string) error
	Open(p string) (io.ReadCloser, error)
	Create(p string) (io.WriteCloser, error)
	Chtimes(p string, mtime time.Time) error
	Join(elem ...string) string
	Dir(p string) string
	Base(p string) string
}

// Local is the local disk.
type Local struct{}

func (Local) ReadDir(dir string) ([]fs.FileInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]fs.FileInfo, 0, len(entries))
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			out = append(out, info)
		}
	}
	return out, nil
}
func (Local) Stat(p string) (fs.FileInfo, error)      { return os.Stat(p) }
func (Local) Lstat(p string) (fs.FileInfo, error)     { return os.Lstat(p) }
func (Local) MkdirAll(p string) error                 { return os.MkdirAll(p, 0o755) }
func (Local) Rename(o, n string) error                { return os.Rename(o, n) }
func (Local) RemoveAll(p string) error                { return os.RemoveAll(p) }
func (Local) Open(p string) (io.ReadCloser, error)    { return os.Open(p) }
func (Local) Create(p string) (io.WriteCloser, error) { return os.Create(p) }
func (Local) Chtimes(p string, t time.Time) error     { return os.Chtimes(p, t, t) }
func (Local) Join(elem ...string) string              { return filepath.Join(elem...) }
func (Local) Dir(p string) string                     { return filepath.Dir(p) }
func (Local) Base(p string) string                    { return filepath.Base(p) }

// Remote is an SFTP server (POSIX paths).
type Remote struct{ C *sftp.Client }

func (r Remote) ReadDir(dir string) ([]fs.FileInfo, error) { return r.C.ReadDir(dir) }
func (r Remote) Stat(p string) (fs.FileInfo, error)        { return r.C.Stat(p) }
func (r Remote) Lstat(p string) (fs.FileInfo, error)       { return r.C.Lstat(p) }
func (r Remote) MkdirAll(p string) error                   { return r.C.MkdirAll(p) }
func (r Remote) RemoveAll(p string) error                  { return r.C.RemoveAll(p) }
func (r Remote) Open(p string) (io.ReadCloser, error)      { return r.C.Open(p) }
func (r Remote) Create(p string) (io.WriteCloser, error)   { return r.C.Create(p) }
func (r Remote) Chtimes(p string, t time.Time) error       { return r.C.Chtimes(p, t, t) }
func (Remote) Join(elem ...string) string                  { return path.Join(elem...) }
func (Remote) Dir(p string) string                         { return path.Dir(p) }
func (Remote) Base(p string) string                        { return path.Base(p) }

// Rename replaces n if it exists (posix-rename extension). Servers without
// the extension get the SFTP v3 rename, which fails if n exists.
func (r Remote) Rename(o, n string) error {
	err := r.C.PosixRename(o, n)
	var st *sftp.StatusError
	if errors.As(err, &st) && st.FxCode() == sftp.ErrSSHFxOpUnsupported {
		return r.C.Rename(o, n)
	}
	return err
}

// Entry is a directory entry shown in a pane.
type Entry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Dir     bool   `json:"dir"`
	Link    bool   `json:"link"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime int64  `json:"modTime"` // Unix milliseconds
}

// ValidName reports whether name is a single path element of f, so that
// joined to a folder it stays inside it: not empty, "." nor "..", without
// "/" nor NUL, and on Windows without "\" (a separator) nor ':' (a drive or
// a data stream). Both are valid in POSIX names (local, or on the server).
func ValidName(f FS, name string) bool {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return false
	}
	if strings.Contains(f.Join("a", "b"), `\`) && strings.ContainsAny(name, `\:`) {
		return false
	}
	p := f.Join("d", name)
	return f.Base(p) == name && f.Dir(p) == "d"
}

// childPath joins a name read from a directory listing to its folder. The
// name comes from the other side (an SFTP server may be hostile): it must be
// a single path element (ValidName).
func childPath(f FS, dir, name string) (string, error) {
	if !ValidName(f, name) {
		return "", i18n.Errorf("files.invalid_name", name)
	}
	return f.Join(dir, name), nil
}

// List returns the entries of dir, folders first. Symbolic links pointing to
// a folder are listed as folders. Entries whose name is not a valid single
// path element (from a hostile server) are left out.
func List(f FS, dir string) ([]Entry, error) {
	infos, err := f.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(infos))
	for _, info := range infos {
		p, err := childPath(f, dir, info.Name())
		if err != nil {
			continue
		}
		e := Entry{Name: info.Name(), Path: p, Size: info.Size(), Mode: info.Mode().String(), ModTime: info.ModTime().UnixMilli()}
		if info.Mode()&fs.ModeSymlink != 0 {
			e.Link = true
			if target, err := f.Stat(p); err == nil {
				e.Dir = target.IsDir()
				if !e.Dir {
					e.Size = target.Size()
				}
			}
		} else {
			e.Dir = info.IsDir()
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// Progress reports a copy: bytes done out of the total, and the current file.
type Progress func(done, total int64, current string)

// item is one file or folder to create on the destination.
type item struct {
	src, dst string
	dir      bool
	size     int64
	mtime    time.Time
}

// Pair is a file or folder and the path it is copied to.
type Pair struct{ Src, Dst string }

// plan walks the sources (files or folders) and lists what to create. A
// source chosen by the user is followed if it is a symbolic link; inside the
// copied folders, symbolic links are skipped: a link to the home folder would
// otherwise send all of it, and a link to a parent folder would loop.
// maxDepth bounds the folder recursion all the same.
const maxDepth = 64

func plan(src FS, pairs []Pair, dst FS) ([]item, int64, error) {
	var items []item
	var total int64
	var walk func(s, d string, depth int) error
	walk = func(s, d string, depth int) error {
		stat := src.Stat
		if depth > 0 {
			stat = src.Lstat
		}
		info, err := stat(s)
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return nil
		}
		if info.IsDir() {
			if depth >= maxDepth {
				return i18n.Errorf("files.too_many_folder_levels", s)
			}
			items = append(items, item{src: s, dst: d, dir: true})
			children, err := src.ReadDir(s)
			if err != nil {
				return err
			}
			for _, c := range children {
				cs, err := childPath(src, s, c.Name())
				if err != nil {
					return err
				}
				cd, err := childPath(dst, d, c.Name())
				if err != nil {
					return err
				}
				if err := walk(cs, cd, depth+1); err != nil {
					return err
				}
			}
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil // devices, sockets…
		}
		items = append(items, item{src: s, dst: d, size: info.Size(), mtime: info.ModTime()})
		total += info.Size()
		return nil
	}
	for _, p := range pairs {
		if err := walk(p.Src, p.Dst, 0); err != nil {
			return nil, 0, err
		}
	}
	return items, total, nil
}

// Copy copies files and folders (recursively) into dstDir, overwriting
// existing files, keeping modification times. progress is called at most
// every 100 ms and once at the end.
func Copy(ctx context.Context, src FS, sources []string, dst FS, dstDir string, progress Progress) error {
	pairs := make([]Pair, len(sources))
	for i, s := range sources {
		pairs[i] = Pair{Src: s, Dst: dst.Join(dstDir, src.Base(s))}
	}
	return CopyPairs(ctx, src, pairs, dst, progress)
}

// CopyPairs is Copy with an explicit destination path for each source.
func CopyPairs(ctx context.Context, src FS, pairs []Pair, dst FS, progress Progress) error {
	items, total, err := plan(src, pairs, dst)
	if err != nil {
		return err
	}
	var done int64
	var last time.Time
	report := func(current string, force bool) {
		if progress != nil && (force || time.Since(last) >= 100*time.Millisecond) {
			last = time.Now()
			progress(done, total, current)
		}
	}
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if it.dir {
			if err := dst.MkdirAll(it.dst); err != nil {
				return i18n.Errorf("files.path_error", it.dst, err)
			}
			continue
		}
		name := src.Base(it.src)
		err := copyFile(ctx, src, it, dst, func(n int64) {
			done += n
			report(name, false)
		})
		if err != nil {
			return i18n.Errorf("files.path_error", it.src, err)
		}
		report(name, true)
	}
	report("", true)
	return nil
}

// partName is the temporary sibling a file is written to before it replaces
// the destination: an existing file is only overwritten by a complete copy.
func partName(dst FS, p string) string {
	return dst.Join(dst.Dir(p), "."+dst.Base(p)+".part")
}

// replace renames the complete copy tmp to p. Where the rename cannot
// replace an existing file (SFTP server without posix-rename), the file is
// moved aside first (never a folder), then removed once the copy is in
// place; the original is never lost: put back when the copy cannot take its
// place, or kept aside (and named in the error) when it cannot be put back.
func replace(dst FS, tmp, p string) error {
	err := dst.Rename(tmp, p)
	if err == nil {
		return nil
	}
	if info, serr := dst.Lstat(p); serr != nil || !info.Mode().IsRegular() {
		return err
	}
	old := dst.Join(dst.Dir(p), "."+dst.Base(p)+".old")
	if _, serr := dst.Lstat(old); !errors.Is(serr, fs.ErrNotExist) {
		return err // never overwrite a file of that name
	}
	if dst.Rename(p, old) != nil {
		return err
	}
	if err := dst.Rename(tmp, p); err != nil {
		if dst.Rename(old, p) != nil {
			return i18n.Errorf("files.original_kept_as", p, old, err)
		}
		return err
	}
	_ = dst.RemoveAll(old)
	return nil
}

func copyFile(ctx context.Context, src FS, it item, dst FS, add func(int64)) (err error) {
	r, err := src.Open(it.src)
	if err != nil {
		return err
	}
	closeR := sync.OnceValue(r.Close)
	defer closeR()
	tmp := partName(dst, it.dst)
	w, err := dst.Create(tmp)
	if err != nil {
		return err
	}
	closeW := sync.OnceValue(w.Close)
	// Cancellation also interrupts a read or write in progress (a blocked
	// local file system); not a pending SFTP request, which pkg/sftp
	// serializes with Close.
	stop := context.AfterFunc(ctx, func() {
		closeR()
		closeW()
	})
	defer func() {
		stop()
		if cerr := closeW(); err == nil {
			err = cerr
		}
		if cerr := ctx.Err(); cerr != nil {
			err = cerr // the files were closed by the cancellation
		}
		if err == nil {
			_ = dst.Chtimes(tmp, it.mtime)
			err = replace(dst, tmp, it.dst)
		}
		if err != nil {
			// Canceled or failed: the destination is untouched, and no
			// truncated file is left that looks complete.
			_ = dst.RemoveAll(tmp)
		}
	}()
	// The counters keep the SFTP fast paths: a remote source writes with
	// File.WriteTo, a remote destination reads with File.ReadFrom, both
	// with concurrent requests (the reader advertises its size for that).
	if _, remoteSrc := r.(*sftp.File); remoteSrc {
		_, err = io.Copy(&countingWriter{ctx: ctx, w: w, add: add}, r)
	} else {
		_, err = io.Copy(w, &countingReader{ctx: ctx, r: r, size: it.size, add: add})
	}
	return err
}

type countingReader struct {
	ctx  context.Context
	r    io.Reader
	size int64
	add  func(int64)
}

func (c *countingReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(p)
	c.add(int64(n))
	return n, err
}

// Size lets the SFTP client choose concurrent writes.
func (c *countingReader) Size() int64 { return c.size }

type countingWriter struct {
	ctx context.Context
	w   io.Writer
	add func(int64)
}

func (c *countingWriter) Write(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.w.Write(p)
	c.add(int64(n))
	return n, err
}

// maxUnique bounds the names tried by UniqueName.
const maxUnique = 10000

// UniqueName returns a path in dir for name that does not exist yet:
// "name", then "name (2).ext", "name (3).ext"… It fails when a name cannot be
// checked (other error than "does not exist") or none is free.
func UniqueName(f FS, dir, name string) (string, error) {
	free := func(p string) (bool, error) {
		_, err := f.Stat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return true, nil
		case err == nil, errors.Is(err, fs.ErrExist):
			return false, nil
		default:
			return false, i18n.Errorf("files.path_error", p, err)
		}
	}
	p := f.Join(dir, name)
	if ok, err := free(p); ok || err != nil {
		return p, err
	}
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" { // hidden file without extension: ".bashrc (2)", not " (2).bashrc"
		stem, ext = name, ""
	}
	for i := 2; i <= maxUnique; i++ {
		p = f.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if ok, err := free(p); ok || err != nil {
			return p, err
		}
	}
	return "", i18n.Errorf("files.already_exists", name)
}
