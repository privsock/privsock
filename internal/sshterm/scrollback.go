package sshterm

import "sync"

// ScrollbackSize is how much recent output each session keeps in memory, so
// that a window attaching to a running session (detached window, tab shown
// again) can show it. Never written anywhere.
const ScrollbackSize = 256 << 10

// Scrollback is the recent output of a session: Data are the last bytes
// produced (at most ScrollbackSize), End the total number of bytes produced
// since the session started (the offset just after Data). Output events carry
// the same offset, so that a window can join the stream without gap nor
// duplicate.
type Scrollback struct {
	Data []byte
	End  int64
}

// ring is a bounded output buffer: the last len(buf) bytes written.
type ring struct {
	mu    sync.Mutex
	buf   []byte // allocated on the first write
	size  int
	start int   // index of the oldest byte in buf
	n     int   // bytes held
	total int64 // bytes written since the start
}

func newRing(size int) *ring { return &ring{size: size} }

// write appends p, dropping the oldest bytes beyond the size, and returns the
// total written so far (the offset just after p).
func (r *ring) write(p []byte) int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.writeLocked(p)
}

func (r *ring) writeLocked(p []byte) int64 {
	r.total += int64(len(p))
	if r.size <= 0 {
		return r.total
	}
	if r.buf == nil {
		r.buf = make([]byte, r.size)
	}
	if len(p) >= r.size {
		// Only the tail fits.
		copy(r.buf, p[len(p)-r.size:])
		r.start, r.n = 0, r.size
		return r.total
	}
	end := (r.start + r.n) % r.size
	k := copy(r.buf[end:], p)
	copy(r.buf, p[k:])
	r.n += len(p)
	if r.n > r.size {
		r.start = (r.start + r.n - r.size) % r.size
		r.n = r.size
	}
	return r.total
}

// snapshot returns a copy of the bytes held and the total written.
func (r *ring) snapshot() Scrollback {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]byte, r.n)
	if r.n > 0 {
		k := copy(out, r.buf[r.start:min(r.start+r.n, r.size)])
		copy(out[k:], r.buf[:r.n-k])
	}
	return Scrollback{Data: out, End: r.total}
}
