//go:build !windows

package files

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A symbolic link to a parent folder must not be copied endlessly: the copy
// stops with an error before writing anything.
func TestSymlinkLoop(t *testing.T) {
	t.Parallel()
	src, dst := t.TempDir(), t.TempDir()
	dir := filepath.Join(src, "loop")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("..", filepath.Join(dir, "parent")); err != nil {
		t.Fatal(err)
	}
	err := Copy(context.Background(), Local{}, []string{dir}, Local{}, dst, nil)
	// The error names the deepest folder, under the copied one.
	if err == nil || !strings.Contains(err.Error(), filepath.Join("loop", "parent", "loop", "parent")) {
		t.Fatalf("Copy = %v, want a folder depth error", err)
	}
	if entries, _ := os.ReadDir(dst); len(entries) != 0 {
		t.Fatalf("nothing must be written, got %d entries", len(entries))
	}
}
