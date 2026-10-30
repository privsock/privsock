package rdpembed

import "testing"

// Encoding of a full HiDPI frame (2880×1720, textured: no fills), as during a full-screen scroll.
func BenchmarkEncodeFullHiDPI(b *testing.B) {
	s := &Session{viewers: map[*viewer]struct{}{}}
	s.desktopSize(2880, 1720)
	s.texture(0, 0, 2880, 1720, 7)
	v := &viewer{}
	b.SetBytes(2880 * 1720 * 4)
	for i := 0; i < b.N; i++ {
		s.mu.Lock()
		s.markAllLocked(v)
		snap := s.takeDirtyLocked(v)
		s.mu.Unlock()
		v.buf = s.encodeInto(snap, v.buf) // as the viewer's writer does
	}
}

func BenchmarkBGRAToRGBA(b *testing.B) {
	src := make([]byte, 2880*1720*4)
	dst := make([]byte, len(src))
	b.SetBytes(int64(len(src)))
	for i := 0; i < b.N; i++ {
		bgraToRGBA(dst, src)
	}
}
