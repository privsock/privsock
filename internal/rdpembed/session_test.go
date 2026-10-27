package rdpembed

import (
	"bytes"
	"testing"
)

func TestBGRAToRGBA(t *testing.T) {
	src := []byte{1, 2, 3, 0, 10, 20, 30, 40}
	dst := make([]byte, len(src))
	bgraToRGBA(dst, src)
	if want := []byte{3, 2, 1, 255, 30, 20, 10, 255}; !bytes.Equal(dst, want) {
		t.Fatalf("got %v want %v", dst, want)
	}
}

func TestDirtyTilesEncoding(t *testing.T) {
	s := &Session{state: StateConnected, viewers: map[*viewer]struct{}{}}
	s.desktopSize(200, 100)
	v := &viewer{wake: make(chan struct{}, 1)}
	s.viewers[v] = struct{}{}
	s.markAllLocked(v)
	// Whole screen uniform: only fills.
	msgs := s.encodeDirtyLocked(v)
	for _, m := range msgs {
		if m[0] != msgFill {
			t.Fatalf("expected fills only, got type %d", m[0])
		}
	}
	if v.anyDirty {
		t.Fatal("dirty state not cleared")
	}
	// A textured 10x10 update at (70, 10) dirties a single tile, sent raw.
	src := make([]byte, 10*10*4)
	for i := range src {
		src[i] = byte(i)
	}
	s.frame(70, 10, 10, 10, src, 40)
	msgs = s.encodeDirtyLocked(v)
	if len(msgs) != 1 || msgs[0][0] != msgRaw {
		t.Fatalf("expected one raw rect, got %d messages", len(msgs))
	}
	if x := int(msgs[0][1]) | int(msgs[0][2])<<8; x != 64 {
		t.Fatalf("tile x = %d", x)
	}
}
