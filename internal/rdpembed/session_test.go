package rdpembed

import (
	"bytes"
	"encoding/binary"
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

type record struct {
	kind       byte
	x, y, w, h int
	payload    []byte
}

func parseBundle(t *testing.T, b []byte) []record {
	if len(b) == 0 || b[0] != msgBundle {
		t.Fatalf("not a bundle")
	}
	var out []record
	for i := 1; i < len(b); {
		r := record{kind: b[i],
			x: int(binary.LittleEndian.Uint16(b[i+1:])), y: int(binary.LittleEndian.Uint16(b[i+3:])),
			w: int(binary.LittleEndian.Uint16(b[i+5:])), h: int(binary.LittleEndian.Uint16(b[i+7:]))}
		n := 4
		if r.kind == msgRaw {
			n = r.w * r.h * 4
		}
		r.payload = b[i+9 : i+9+n]
		out = append(out, r)
		i += 9 + n
	}
	return out
}

func TestDirtyTilesBundle(t *testing.T) {
	s := &Session{state: StateConnected, viewers: map[*viewer]struct{}{}}
	s.desktopSize(200, 100)
	v := &viewer{wake: make(chan struct{}, 1)}
	s.viewers[v] = struct{}{}
	s.markAllLocked(v)

	// Whole screen uniform: one bundle of fills only.
	for _, r := range parseBundle(t, s.encode(s.takeDirtyLocked(v))) {
		if r.kind != msgFill {
			t.Fatalf("expected fills only, got %d", r.kind)
		}
	}
	if s.takeDirtyLocked(v) != nil {
		t.Fatal("dirty state not cleared")
	}

	// A textured 10x10 BGRA update at (70, 10) dirties a single tile, sent raw in RGBA.
	src := make([]byte, 10*10*4)
	for i := 0; i < len(src); i += 4 {
		src[i], src[i+1], src[i+2] = 1, byte(i), 3
	}
	s.frame(70, 10, 10, 10, src, 40)
	recs := parseBundle(t, s.encode(s.takeDirtyLocked(v)))
	if len(recs) != 1 || recs[0].kind != msgRaw || recs[0].x != 64 || recs[0].w != 64 {
		t.Fatalf("unexpected records %+v", recs)
	}
	// Pixel (70,10) is at column 6 of the tile: R and B swapped.
	px := recs[0].payload[(10*64+6)*4:][:4]
	if px[0] != 3 || px[2] != 1 || px[3] != 255 {
		t.Fatalf("pixel not converted: %v", px)
	}

	// Rectangles reported by FreeRDP are clipped to the desktop: the top-left
	// tile, and x=190..199 which straddles two tiles.
	s.dirty([]int32{-10, -10, 20, 20, 190, 90, 50, 50})
	if recs := parseBundle(t, s.encode(s.takeDirtyLocked(v))); len(recs) != 3 {
		t.Fatalf("expected 3 tiles, got %d", len(recs))
	}

	// A resize between snapshot and encoding drops the stale snapshot.
	s.dirty([]int32{0, 0, 10, 10})
	snap := s.takeDirtyLocked(v)
	s.desktopSize(300, 100)
	if s.encode(snap) != nil {
		t.Fatal("stale snapshot encoded after resize")
	}
}
