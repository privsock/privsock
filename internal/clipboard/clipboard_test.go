package clipboard

import (
	"os"
	"runtime"
	"testing"
)

// These tests use the real clipboard (macOS only: the other platforms
// delegate the content to the toolkit); they replace its content, so they
// only run when asked: PRIVSOCK_CLIPBOARD_TESTS=1. The previous text is restored.
func realClipboard(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("native text clipboard on macOS only")
	}
	if os.Getenv("PRIVSOCK_CLIPBOARD_TESTS") == "" {
		t.Skip("set PRIVSOCK_CLIPBOARD_TESTS=1 to use the real clipboard")
	}
	saved, _ := Text()
	t.Cleanup(func() { _ = SetText(saved) })
}

func TestRoundTrip(t *testing.T) {
	realClipboard(t)
	before, ok := ChangeCount()
	if !ok {
		t.Fatal("no change counter")
	}
	want := "privsock ✓ été\nligne 2"
	if err := SetText(want); err != nil {
		t.Fatal(err)
	}
	if got, _ := Text(); got != want {
		t.Fatalf("Text() = %q, want %q", got, want)
	}
	if after, _ := ChangeCount(); after == before {
		t.Fatal("change counter not incremented by a copy")
	}
}
