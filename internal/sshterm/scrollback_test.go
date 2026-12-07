package sshterm

import (
	"bytes"
	"strings"
	"sync"
	"testing"
)

// The ring keeps the last bytes written, whatever the chunk sizes, and counts
// everything written.
func TestRingBounded(t *testing.T) {
	r := newRing(10)
	if s := r.snapshot(); len(s.Data) != 0 || s.End != 0 {
		t.Fatalf("empty ring %+v", s)
	}
	var all bytes.Buffer
	for i, chunk := range []string{"abc", "defg", "hij", "k", "lmnopqrstu", "v", "0123456789ABCDEF", "xy"} {
		end := r.write([]byte(chunk))
		all.WriteString(chunk)
		want := all.Bytes()
		if len(want) > 10 {
			want = want[len(want)-10:]
		}
		s := r.snapshot()
		if !bytes.Equal(s.Data, want) || s.End != int64(all.Len()) || end != s.End {
			t.Fatalf("after chunk %d: %q end %d (returned %d), want %q end %d", i, s.Data, s.End, end, want, all.Len())
		}
	}
	// The snapshot is a copy.
	s := r.snapshot()
	s.Data[0] = '!'
	if r.snapshot().Data[0] == '!' {
		t.Fatal("snapshot shares the buffer")
	}
}

// Concurrent writers and readers: no race, the size never exceeded, nothing
// lost from the count, and every snapshot is a whole sequence of chunks.
func TestRingConcurrent(t *testing.T) {
	r := newRing(1 << 10)
	const writers, chunks = 8, 500
	chunk := []byte(strings.Repeat("x", 15) + "\n")
	var wg sync.WaitGroup
	for range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range chunks {
				r.write(chunk)
			}
		}()
	}
	stop := make(chan struct{})
	var readers sync.WaitGroup
	readers.Add(1)
	go func() {
		defer readers.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			s := r.snapshot()
			if len(s.Data) > 1<<10 || len(s.Data)%len(chunk) != 0 {
				t.Errorf("snapshot of %d bytes", len(s.Data))
				return
			}
		}
	}()
	wg.Wait()
	close(stop)
	readers.Wait()
	s := r.snapshot()
	if s.End != int64(writers*chunks*len(chunk)) || len(s.Data) != 1<<10 {
		t.Fatalf("end %d, %d bytes", s.End, len(s.Data))
	}
}

// A session keeps its recent output: fetched by a window that attaches, with
// the offset the output events carry.
func TestManagerScrollback(t *testing.T) {
	ev := &offsetRecorder{}
	m := &Manager{sessions: map[string]*session{}, events: ev}
	s := &session{id: "t1", out: newRing(8)}
	m.sessions["t1"] = s
	m.output(s, []byte("hello "))
	m.output(s, []byte("world"))
	sb, ok := m.Scrollback("t1")
	if !ok || string(sb.Data) != "lo world" || sb.End != 11 {
		t.Fatalf("scrollback %q %d %v", sb.Data, sb.End, ok)
	}
	if got := ev.ends(); len(got) != 2 || got[0] != 6 || got[1] != 11 {
		t.Fatalf("event offsets %v", got)
	}
	if !m.Alive("t1") || m.Alive("t2") {
		t.Fatal("Alive")
	}
	if _, ok := m.Scrollback("t2"); ok {
		t.Fatal("scrollback of an unknown session")
	}
	delete(m.sessions, "t1")
	if _, ok := m.Scrollback("t1"); ok {
		t.Fatal("scrollback of a closed session")
	}
}

type offsetRecorder struct {
	mu  sync.Mutex
	end []int64
}

func (r *offsetRecorder) Data(_ string, _ []byte, end int64) {
	r.mu.Lock()
	r.end = append(r.end, end)
	r.mu.Unlock()
}
func (r *offsetRecorder) Closed(string, string) {}
func (r *offsetRecorder) ends() []int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]int64(nil), r.end...)
}
