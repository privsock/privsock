package files

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/pkg/sftp"
)

// remote serves the local file system over an in-process SFTP connection.
func remote(t *testing.T) Remote {
	t.Helper()
	cr, sw := io.Pipe()
	sr, cw := io.Pipe()
	server, err := sftp.NewServer(struct {
		io.Reader
		io.WriteCloser
	}{sr, sw})
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve()
	client, err := sftp.NewClientPipe(cr, cw, sftp.UseConcurrentWrites(true))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Closing the pipes first unblocks the client's receive loop.
		cr.Close()
		sr.Close()
		client.Close()
		server.Close()
	})
	return Remote{C: client}
}

func write(t *testing.T, p string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCopyRoundTrip(t *testing.T) {
	r := remote(t)
	src, up, down := t.TempDir(), t.TempDir(), t.TempDir()
	big := bytes.Repeat([]byte("0123456789abcdef"), 300_000) // 4.8 MB: concurrent requests
	write(t, filepath.Join(src, "tree", "big.bin"), big)
	write(t, filepath.Join(src, "tree", "sub", "small.txt"), []byte("hello"))
	write(t, filepath.Join(src, "alone.txt"), []byte("alone"))

	var last, total int64
	err := Copy(context.Background(), Local{}, []string{filepath.Join(src, "tree"), filepath.Join(src, "alone.txt")}, r, filepath.ToSlash(up),
		func(done, all int64, _ string) { last, total = done, all })
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(len(big) + 10); total != want || last != want {
		t.Fatalf("progress %d/%d, want %d", last, total, want)
	}

	entries, err := List(r, filepath.ToSlash(up))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || !entries[0].Dir || entries[0].Name != "tree" || entries[1].Name != "alone.txt" {
		t.Fatalf("remote listing: %+v", entries)
	}

	if err := Copy(context.Background(), r, []string{filepath.ToSlash(filepath.Join(up, "tree"))}, Local{}, down, nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(down, "tree", "big.bin"))
	if err != nil || !bytes.Equal(got, big) {
		t.Fatalf("downloaded content differs (%d bytes, %v)", len(got), err)
	}
	if got, _ := os.ReadFile(filepath.Join(down, "tree", "sub", "small.txt")); string(got) != "hello" {
		t.Fatalf("small.txt = %q", got)
	}
}

func TestCopyCanceled(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "a.txt"), []byte("a"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Copy(ctx, Local{}, []string{filepath.Join(src, "a.txt")}, Local{}, dst, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestUniqueName(t *testing.T) {
	dir := t.TempDir()
	if got, err := UniqueName(Local{}, dir, "report.pdf"); err != nil || got != filepath.Join(dir, "report.pdf") {
		t.Fatal(got, err)
	}
	write(t, filepath.Join(dir, "report.pdf"), nil)
	write(t, filepath.Join(dir, "report (2).pdf"), nil)
	if got, err := UniqueName(Local{}, dir, "report.pdf"); err != nil || got != filepath.Join(dir, "report (3).pdf") {
		t.Fatal(got, err)
	}
}
