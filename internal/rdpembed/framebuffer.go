package rdpembed

import "time"

// Rendering model:
// FreeRDP draws straight into a buffer we own; on each frame its callback only
// reports the rectangles that changed, which mark 64×64 tiles dirty — no copy
// on FreeRDP's thread, so frame acknowledgements leave immediately. Each
// viewer's writer then reads the current content of its dirty tiles and sends
// them as one bundle, drawn at once by the viewer on the next display frame.
// Under heavy updates intermediate frames are skipped, never queued.
const tileSize = 64

func (s *Session) markAllLocked(v *viewer) {
	v.dirty = make([]bool, s.tilesX*s.tilesY)
	for i := range v.dirty {
		v.dirty[i] = true
	}
	v.anyDirty = len(v.dirty) > 0
}

// desktopBuffer installs the pixel buffer FreeRDP renders into (BGRA, rows of
// stride bytes); a nil buffer detaches it before FreeRDP frees it.
func (s *Session) desktopBuffer(w, h, stride int, pix []byte) {
	s.pixMu.Lock()
	defer s.pixMu.Unlock()
	s.pix, s.pixStride = pix, stride
	s.pixGen++
	if pix == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.width, s.height = w, h
	s.tilesX, s.tilesY = (w+tileSize-1)/tileSize, (h+tileSize-1)/tileSize
	s.gen = s.pixGen
	size := s.sizeMessageLocked()
	for v := range s.viewers {
		v.queue(size)
		s.markAllLocked(v)
		v.signal()
	}
}

// desktopSize allocates a Go-owned buffer (synthetic sessions and tests).
func (s *Session) desktopSize(w, h int) {
	s.desktopBuffer(w, h, w*4, make([]byte, w*h*4))
}

// dirty marks rectangles (x, y, w, h quadruples) as changed. Called on
// FreeRDP's thread for every frame: it must stay cheap.
func (s *Session) dirty(rects []int32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Trace: what the server updates, every 3 s (frames, rectangles, pixels),
	// against what reaches the viewers (bundles).
	s.statFrames++
	s.statRects += len(rects) / 4
	if d := time.Since(s.statStart); d >= 3*time.Second {
		tracef("stats server %.0f frames/s %.0f rect/s %.1f Mpx/s, sent %.0f frames/s %.0f MB/s, input %.0f mouse/s",
			float64(s.statFrames)/d.Seconds(), float64(s.statRects)/d.Seconds(), float64(s.statPixels)/d.Seconds()/1e6,
			float64(s.statSent.Swap(0))/d.Seconds(), float64(s.statBytes.Swap(0))/d.Seconds()/1e6, float64(s.statMouse)/d.Seconds())
		s.statFrames, s.statRects, s.statPixels, s.statMouse, s.statStart = 0, 0, 0, 0, time.Now()
	}
	for i := 0; i+3 < len(rects); i += 4 {
		x, y, w, h := int(rects[i]), int(rects[i+1]), int(rects[i+2]), int(rects[i+3])
		if x < 0 {
			w += x
			x = 0
		}
		if y < 0 {
			h += y
			y = 0
		}
		w = min(w, s.width-x)
		h = min(h, s.height-y)
		if w <= 0 || h <= 0 {
			continue
		}
		s.statPixels += w * h
		tx0, tx1 := x/tileSize, (x+w-1)/tileSize
		ty0, ty1 := y/tileSize, (y+h-1)/tileSize
		for v := range s.viewers {
			for ty := ty0; ty <= ty1; ty++ {
				row := v.dirty[ty*s.tilesX : (ty+1)*s.tilesX]
				for tx := tx0; tx <= tx1; tx++ {
					row[tx] = true
				}
			}
			v.anyDirty = true
		}
	}
	for v := range s.viewers {
		if v.anyDirty {
			v.signal()
		}
	}
}

// frame copies a BGRA rectangle into the Go-owned buffer and marks it dirty
// (synthetic sessions and tests; FreeRDP renders in place).
func (s *Session) frame(x, y, w, h int, src []byte, stride int) {
	s.pixMu.Lock()
	for row := 0; row < h; row++ {
		off := (y+row)*s.pixStride + x*4
		copy(s.pix[off:off+w*4], src[row*stride:row*stride+w*4])
	}
	s.pixMu.Unlock()
	s.dirty([]int32{int32(x), int32(y), int32(w), int32(h)})
}

// dirtySnapshot is the set of tiles to send, taken under Session.mu.
type dirtySnapshot struct {
	gen, width, height, tilesX, tilesY int
	tiles                              []bool
}

// takeDirtyLocked moves the dirty tiles of a viewer into a snapshot.
func (s *Session) takeDirtyLocked(v *viewer) *dirtySnapshot {
	if !v.anyDirty {
		return nil
	}
	snap := &dirtySnapshot{gen: s.gen, width: s.width, height: s.height, tilesX: s.tilesX, tilesY: s.tilesY,
		tiles: append([]bool(nil), v.dirty...)}
	for i := range v.dirty {
		v.dirty[i] = false
	}
	v.anyDirty = false
	return snap
}
