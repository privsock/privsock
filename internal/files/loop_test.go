//go:build !windows

package files

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Symbolic links inside a copied folder are not followed: a link to a parent
// folder would loop, a link to the home folder would send all of it. A source
// chosen by the user is followed.
func TestSymlinksInsideFoldersSkipped(t *testing.T) {
	t.Parallel()
	for _, s := range sides(t) {
		t.Run(s.name, func(t *testing.T) {
			src, outside, dst := t.TempDir(), t.TempDir(), t.TempDir()
			dir := filepath.Join(src, "loop")
			write(t, filepath.Join(dir, "a.txt"), []byte("a"))
			write(t, filepath.Join(outside, "secret.txt"), []byte("secret"))
			for name, target := range map[string]string{"parent": "..", "home": outside, "file": filepath.Join(outside, "secret.txt")} {
				if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
					t.Fatal(err)
				}
			}
			if err := Copy(context.Background(), s.fs, []string{s.path(dir)}, Local{}, dst, nil); err != nil {
				t.Fatal(err)
			}
			got := readTree(t, dst)
			if len(got) != 2 || got["loop/a.txt"].content != "a" || !got["loop"].dir {
				t.Fatalf("copied tree %+v", got)
			}

			// The user's own choice of a link is followed.
			link := filepath.Join(src, "chosen")
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			if err := Copy(context.Background(), s.fs, []string{s.path(link)}, Local{}, dst, nil); err != nil {
				t.Fatal(err)
			}
			if b, _ := os.ReadFile(filepath.Join(dst, "chosen", "secret.txt")); string(b) != "secret" {
				t.Fatalf("chosen link not followed: %q", b)
			}
		})
	}
}
