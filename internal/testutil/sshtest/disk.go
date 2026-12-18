package sshtest

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

// DiskOptions shape the SFTP server of DiskHandlers.
type DiskOptions struct {
	// NoPosixRename: the server lacks the posix-rename extension
	// (OP_UNSUPPORTED) and its SFTP v3 rename fails when the target exists,
	// as on servers that are not OpenSSH.
	NoPosixRename bool
	// ExtraEntries lists, per remote folder ("/dir"), names added to its
	// listing (a hostile server: "..", "a/b"…), shown as small files.
	ExtraEntries map[string][]string
}

// DiskHandlers serves the folder root (as "/") with a request server.
func DiskHandlers(root string, o DiskOptions) sftp.Handlers {
	d := &disk{root: root, o: o}
	return sftp.Handlers{FileGet: d, FilePut: d, FileCmd: d, FileList: d}
}

// SFTPPipe serves h over an in-memory connection and returns a client of
// it, both closed with the test.
func SFTPPipe(t testing.TB, h sftp.Handlers, opts ...sftp.ClientOption) *sftp.Client {
	t.Helper()
	cr, sw := io.Pipe()
	sr, cw := io.Pipe()
	srv := sftp.NewRequestServer(struct {
		io.Reader
		io.WriteCloser
	}{sr, sw}, h)
	served := make(chan struct{})
	go func() {
		_ = srv.Serve()
		close(served)
	}()
	client, err := sftp.NewClientPipe(cr, cw, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Closing the pipes first unblocks both loops.
		cr.Close()
		sr.Close()
		client.Close()
		srv.Close()
		<-served
	})
	return client
}

type disk struct {
	root string
	o    DiskOptions
}

// local is the path on disk of a remote path.
func (d *disk) local(p string) string { return filepath.Join(d.root, filepath.FromSlash(p)) }

func (d *disk) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	return os.Open(d.local(r.Filepath))
}

func (d *disk) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	f := r.Pflags()
	flags := os.O_WRONLY
	if f.Read {
		flags = os.O_RDWR
	}
	if f.Creat {
		flags |= os.O_CREATE
	}
	if f.Trunc {
		flags |= os.O_TRUNC
	}
	if f.Excl {
		flags |= os.O_EXCL
	}
	return os.OpenFile(d.local(r.Filepath), flags, 0o644)
}

func (d *disk) Filecmd(r *sftp.Request) error {
	p := d.local(r.Filepath)
	switch r.Method {
	case "Setstat":
		attrs, fl := r.Attributes(), r.AttrFlags()
		if fl.Permissions {
			if err := os.Chmod(p, fs.FileMode(attrs.Mode).Perm()); err != nil {
				return err
			}
		}
		if fl.Acmodtime {
			if err := os.Chtimes(p, time.Unix(int64(attrs.Atime), 0), time.Unix(int64(attrs.Mtime), 0)); err != nil {
				return err
			}
		}
		if fl.Size {
			return os.Truncate(p, int64(attrs.Size))
		}
		return nil
	case "Rename":
		target := d.local(r.Target)
		if d.o.NoPosixRename {
			// SFTP v3: never over an existing name.
			if _, err := os.Lstat(target); err == nil {
				return os.ErrExist
			}
		}
		return os.Rename(p, target)
	case "Rmdir":
		return os.Remove(p)
	case "Remove":
		return os.Remove(p)
	case "Mkdir":
		return os.Mkdir(p, 0o755)
	case "Symlink":
		// r.Filepath is the target, r.Target the new link (pkg/sftp's order).
		return os.Symlink(r.Filepath, d.local(r.Target))
	}
	return sftp.ErrSSHFxOpUnsupported
}

// PosixRename replaces the target, unless the server lacks the extension.
func (d *disk) PosixRename(r *sftp.Request) error {
	if d.o.NoPosixRename {
		return sftp.ErrSSHFxOpUnsupported
	}
	return os.Rename(d.local(r.Filepath), d.local(r.Target))
}

func (d *disk) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	p := d.local(r.Filepath)
	switch r.Method {
	case "List":
		entries, err := os.ReadDir(p)
		if err != nil {
			return nil, err
		}
		var out listerAt
		for _, e := range entries {
			if info, err := e.Info(); err == nil {
				out = append(out, info)
			}
		}
		for _, n := range d.o.ExtraEntries[r.Filepath] {
			out = append(out, fakeFile(n))
		}
		return out, nil
	case "Stat":
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		return listerAt{info}, nil
	case "Readlink":
		target, err := os.Readlink(p)
		if err != nil {
			return nil, err
		}
		return listerAt{fakeFile(target)}, nil
	}
	return nil, sftp.ErrSSHFxOpUnsupported
}

// Lstat does not follow a final symbolic link.
func (d *disk) Lstat(r *sftp.Request) (sftp.ListerAt, error) {
	info, err := os.Lstat(d.local(r.Filepath))
	if err != nil {
		return nil, err
	}
	return listerAt{info}, nil
}

type listerAt []fs.FileInfo

func (l listerAt) ListAt(out []fs.FileInfo, off int64) (int, error) {
	if off >= int64(len(l)) {
		return 0, io.EOF
	}
	n := copy(out, l[off:])
	if n+int(off) == len(l) {
		return n, io.EOF
	}
	return n, nil
}

// fakeFile is an entry that exists only in a listing.
type fakeFile string

func (f fakeFile) Name() string       { return string(f) }
func (f fakeFile) Size() int64        { return 1 }
func (f fakeFile) Mode() fs.FileMode  { return 0o644 }
func (f fakeFile) ModTime() time.Time { return time.Unix(0, 0) }
func (f fakeFile) IsDir() bool        { return false }
func (f fakeFile) Sys() any           { return nil }
