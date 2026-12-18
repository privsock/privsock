package files

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"privsock/internal/i18n"
	"privsock/internal/testutil/sshtest"
)

// An SFTP server without posix-rename (its rename never replaces a file):
// overwriting goes through ".name.old", removed once the copy is in place;
// a new file, a folder tree and the modification times work as usual.
func TestServerWithoutPosixRename(t *testing.T) {
	t.Parallel()
	root, src := t.TempDir(), t.TempDir()
	r := Remote{C: sshtest.SFTPPipe(t, sshtest.DiskHandlers(root, sshtest.DiskOptions{NoPosixRename: true}))}
	mtime := time.Date(2015, 3, 4, 5, 6, 7, 0, time.UTC)
	write(t, filepath.Join(src, "doc.txt"), []byte("new content"))
	write(t, filepath.Join(src, "tree", "a", "b.txt"), []byte("b"))
	for _, p := range []string{filepath.Join(src, "doc.txt"), filepath.Join(src, "tree", "a", "b.txt")} {
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(root, "doc.txt"), []byte("original"))

	// The server refuses to replace: the plain rename fails.
	write(t, filepath.Join(root, "other.txt"), []byte("x"))
	if err := r.C.Rename("/other.txt", "/doc.txt"); err == nil {
		t.Fatal("the test server replaced a file with its plain rename")
	}

	if err := Copy(context.Background(), Local{}, []string{filepath.Join(src, "doc.txt"), filepath.Join(src, "tree")}, r, "/", nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "doc.txt")); string(b) != "new content" {
		t.Fatalf("doc.txt = %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "tree", "a", "b.txt")); string(b) != "b" {
		t.Fatalf("tree not copied: %q", b)
	}
	for _, p := range []string{"doc.txt", "tree/a/b.txt"} {
		if info, err := os.Stat(filepath.Join(root, p)); err != nil || !info.ModTime().Equal(mtime) {
			t.Fatalf("%s: time %v %v", p, info.ModTime(), err)
		}
	}
	entries, _ := os.ReadDir(root)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"doc.txt", "other.txt", "tree"}) {
		t.Fatalf("left on the server: %v", names)
	}

	// Renaming over an existing name through Remote is refused, not
	// silently replacing it.
	if err := r.Rename("/other.txt", "/doc.txt"); err == nil {
		t.Fatal("rename replaced a file on a server without posix-rename")
	}
}

// Names of a hostile server's listing that are not a single path element
// are left out of a pane and refused in a copy: nothing lands outside the
// destination. The SFTP client already drops "." and ".." and keeps the last
// element of a name with slashes ("a/b" → "b"), but "x/.." still comes
// out as "..", "x/." as ".", and "/" or a NUL byte as they are.
func TestServerHostileNames(t *testing.T) {
	t.Parallel()
	root, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(root, "dir", "ok.txt"), []byte("ok"))
	refused := map[string]string{"x/..": "..", "x/.": ".", "/": "/", "": ".", "nul\x00.txt": "nul\x00.txt"}
	for sent, got := range refused {
		r := Remote{C: sshtest.SFTPPipe(t, sshtest.DiskHandlers(root, sshtest.DiskOptions{ExtraEntries: map[string][]string{"/dir": {sent}}}))}
		entries, err := List(r, "/dir")
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 || entries[0].Name != "ok.txt" {
			t.Errorf("%q: listing %+v", sent, entries)
		}
		err = Copy(context.Background(), r, []string{"/dir"}, Local{}, dst, nil)
		if want := i18n.Tf("files.invalid_name", got); err == nil || err.Error() != want {
			t.Errorf("%q: copy %v, want %q", sent, err, want)
		}
		if left, _ := os.ReadDir(dst); len(left) != 0 {
			t.Fatalf("%q: copied before the refusal: %v", sent, left)
		}
	}

	// Reduced to their last element by the client: inside the folder.
	for sent, got := range map[string]string{"a/b": "b", "../../escaped.txt": "escaped.txt", "c/../../d": "d"} {
		r := Remote{C: sshtest.SFTPPipe(t, sshtest.DiskHandlers(root, sshtest.DiskOptions{ExtraEntries: map[string][]string{"/dir": {sent}}}))}
		entries, err := List(r, "/dir")
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 2 || entries[0].Name != got || entries[0].Path != "/dir/"+got {
			t.Errorf("%q: listing %+v", sent, entries)
		}
	}
}
