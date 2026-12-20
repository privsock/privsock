package rdpembed

import (
	"bytes"
	"encoding/binary"
	"runtime"
	"sync"
	"sync/atomic"
)

// Binary records (little endian: type u8, x, y, w, h u16, payload). A WebSocket
// message is a bundle: msgBundle followed by records, presented together.
const (
	msgRaw    = 1 // payload: w*h RGBA pixels
	msgFill   = 2 // payload: one RGBA colour for the whole rectangle
	msgBundle = 3
)

// bgraToRGBA swaps the red and blue channels and forces an opaque alpha (the
// GDI does not guarantee one; the canvas needs it). Two pixels per step.
func bgraToRGBA(dst, src []byte) {
	n := len(src) &^ 7
	dst = dst[:len(src)]
	for i := 0; i < n; i += 8 {
		v := binary.LittleEndian.Uint64(src[i:])
		binary.LittleEndian.PutUint64(dst[i:], 0xFF000000FF000000|(v&0x0000FF000000FF00)|
			(v&0x000000FF000000FF)<<16|(v>>16)&0x000000FF000000FF)
	}
	if n+4 <= len(src) {
		v := binary.LittleEndian.Uint32(src[n:])
		binary.LittleEndian.PutUint32(dst[n:], 0xFF000000|(v&0x0000FF00)|(v&0xFF)<<16|(v>>16)&0xFF)
	}
}

func putRecordHeader(b []byte, kind byte, x, y, w, h int) {
	b[0] = kind
	binary.LittleEndian.PutUint16(b[1:], uint16(x))
	binary.LittleEndian.PutUint16(b[3:], uint16(y))
	binary.LittleEndian.PutUint16(b[5:], uint16(w))
	binary.LittleEndian.PutUint16(b[7:], uint16(h))
}

const recordHeader = 9

// encode builds the bundle of a snapshot from the current pixels: runs of
// adjacent dirty tiles of a row become one raw rectangle, single-colour tiles
// a fill. Returns nil if the desktop was resized meanwhile (everything is
// already marked dirty again in that case).
func (s *Session) encode(snap *dirtySnapshot) []byte { return s.encodeInto(snap, nil) }

// tileRecord is one record of a bundle, planned before being written.
type tileRecord struct {
	kind       byte
	x, y, w, h int
	color      [4]byte // fill: BGRA
}

func (r *tileRecord) size() int {
	if r.kind == msgFill {
		return recordHeader + 4
	}
	return recordHeader + r.w*r.h*4
}

// Encoding of a large update is spread over the processors, by rows of tiles.
const parallelTiles = 32 // dirty tiles from which the encoding is parallel

// encodeInto is encode reusing buf (the previous bundle, already sent) for the
// output: a full HiDPI frame is ~20 MB, allocating and zeroing it each time
// cost as much as converting it.
func (s *Session) encodeInto(snap *dirtySnapshot, buf []byte) []byte {
	s.pixMu.RLock()
	defer s.pixMu.RUnlock()
	if snap.gen != s.pixGen || s.pix == nil {
		return nil
	}
	pix, stride := s.pix, s.pixStride
	dirtyTiles := 0
	for _, d := range snap.tiles {
		if d {
			dirtyTiles++
		}
	}
	if dirtyTiles == 0 {
		return nil
	}
	workers := 1
	if dirtyTiles >= parallelTiles {
		workers = min(runtime.GOMAXPROCS(0), snap.tilesY)
	}

	// 1. Plan the records of each row of tiles (single-colour detection reads
	// every pixel of the dirty tiles).
	rows := make([][]tileRecord, snap.tilesY)
	sizes := make([]int, snap.tilesY)
	forEachRow(snap.tilesY, workers, func(ty int) {
		rows[ty] = planRow(snap, ty, pix, stride)
		for i := range rows[ty] {
			sizes[ty] += rows[ty][i].size()
		}
	})
	offsets := make([]int, snap.tilesY)
	total := 1
	for ty, n := range sizes {
		offsets[ty] = total
		total += n
	}
	if total == 1 {
		return nil
	}

	// 2. Write them, each row of tiles at its offset.
	if cap(buf) < total {
		buf = make([]byte, total, total+total/4)
	}
	out := buf[:total]
	out[0] = msgBundle
	forEachRow(snap.tilesY, workers, func(ty int) {
		o := offsets[ty]
		for i := range rows[ty] {
			r := &rows[ty][i]
			putRecordHeader(out[o:], r.kind, r.x, r.y, r.w, r.h)
			o += recordHeader
			if r.kind == msgFill {
				out[o], out[o+1], out[o+2], out[o+3] = r.color[2], r.color[1], r.color[0], 0xFF
				o += 4
				continue
			}
			rowBytes := r.w * 4
			for row := 0; row < r.h; row++ {
				off := (r.y+row)*stride + r.x*4
				bgraToRGBA(out[o:o+rowBytes], pix[off:off+rowBytes])
				o += rowBytes
			}
		}
	})
	return out
}

// planRow lists the records of one row of tiles.
func planRow(snap *dirtySnapshot, ty int, pix []byte, stride int) []tileRecord {
	y := ty * tileSize
	h := min(tileSize, snap.height-y)
	var recs []tileRecord
	runStart := -1
	flush := func(end int) {
		if runStart < 0 {
			return
		}
		x := runStart * tileSize
		recs = append(recs, tileRecord{kind: msgRaw, x: x, y: y, w: min(end*tileSize, snap.width) - x, h: h})
		runStart = -1
	}
	for tx := 0; tx < snap.tilesX; tx++ {
		if !snap.tiles[ty*snap.tilesX+tx] {
			flush(tx)
			continue
		}
		x := tx * tileSize
		w := min(tileSize, snap.width-x)
		if c, ok := uniformTile(pix, stride, x, y, w, h); ok {
			flush(tx)
			recs = append(recs, tileRecord{kind: msgFill, x: x, y: y, w: w, h: h, color: c})
			continue
		}
		if runStart < 0 {
			runStart = tx
		}
	}
	flush(snap.tilesX)
	return recs
}

// uniformTile reports whether a tile has a single colour: its first row is
// made of its first pixel, and every other row equals the first one.
func uniformTile(pix []byte, stride, x, y, w, h int) ([4]byte, bool) {
	first := pix[y*stride+x*4:][:w*4]
	c := [4]byte{first[0], first[1], first[2], first[3]}
	p := binary.LittleEndian.Uint32(first)
	for i := 4; i < len(first); i += 4 {
		if binary.LittleEndian.Uint32(first[i:]) != p {
			return c, false
		}
	}
	for row := 1; row < h; row++ {
		off := (y+row)*stride + x*4
		if !bytes.Equal(pix[off:off+w*4], first) {
			return c, false
		}
	}
	return c, true
}

// forEachRow runs fn for rows 0..n-1 on up to workers goroutines.
func forEachRow(n, workers int, fn func(row int)) {
	if workers <= 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				fn(i)
			}
		}()
	}
	wg.Wait()
}
