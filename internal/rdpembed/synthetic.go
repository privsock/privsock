package rdpembed

import (
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"privsock/internal/i18n"
)

// Synthetic sessions measure the display pipeline (framebuffer → WebSocket →
// webview canvas) without an RDP server: a textured window moves over a
// uniform desktop and the whole screen scrolls periodically. The server sends
// pings in the stream; the viewer answers once everything before them has been
// drawn, which gives the end-to-end display latency.

// syntheticEngine ignores input; stop ends the frame generator.
type syntheticEngine struct {
	done chan struct{}
	once sync.Once
}

func (*syntheticEngine) key(bool, bool, uint32)       {}
func (*syntheticEngine) unicode(uint16)               {}
func (*syntheticEngine) mouse(uint16, uint16, uint16) {}
func (*syntheticEngine) resize(int, int, int) error   { return nil }
func (*syntheticEngine) clipAnnounce(bool)            {}
func (*syntheticEngine) clipRespond([]byte, bool)     {}
func (e *syntheticEngine) stop()                      { e.once.Do(func() { close(e.done) }) }

type latencyStats struct {
	mu      sync.Mutex
	samples []time.Duration
}

func (l *latencyStats) add(d time.Duration) {
	l.mu.Lock()
	l.samples = append(l.samples, d)
	l.mu.Unlock()
}

// Report returns and resets the latency percentiles.
func (l *latencyStats) report() string {
	l.mu.Lock()
	s := l.samples
	l.samples = nil
	l.mu.Unlock()
	if len(s) == 0 {
		return "latency: no sample"
	}
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return fmt.Sprintf("latency p50=%v p95=%v max=%v (n=%d)",
		s[len(s)/2].Round(time.Millisecond), s[len(s)*95/100].Round(time.Millisecond), s[len(s)-1].Round(time.Millisecond), len(s))
}

// StartSynthetic opens a synthetic session of the given size. With tiles, the
// moving window is delivered as separate 64×64 updates, like the legacy
// bitmap path of a server without graphics pipeline.
func (m *Manager) StartSynthetic(id string, w, h int, tiles bool, report func(string)) (*Session, error) {
	if err := m.ensureServer(); err != nil {
		return nil, err
	}
	eng := &syntheticEngine{done: make(chan struct{})}
	s := &Session{ID: id, Title: i18n.T("rdp.benchmark_title"), token: randomToken(), state: StateConnected,
		viewers: map[*viewer]struct{}{}, eng: eng, latency: &latencyStats{}}
	m.mu.Lock()
	m.sessions[id] = s
	m.mu.Unlock()
	s.desktopSize(w, h)

	go func() {
		defer s.setState(StateClosed, "")
		desk := make([]byte, w*h*4) // BGRA
		for i := 0; i < len(desk); i += 4 {
			desk[i], desk[i+1], desk[i+2] = 0x80, 0x50, 0x20
		}
		s.frame(0, 0, w, h, desk, w*4)
		// A large window dragged across the desktop (≈ 55 % × 60 % of it).
		ww, wh := w*55/100, h*60/100
		win := make([]byte, ww*wh*4)
		tick := time.NewTicker(time.Second / 60)
		defer tick.Stop()
		last := time.Now()
		for n := 0; ; n++ {
			var now time.Time
			select {
			case now = <-tick.C:
			case <-eng.done:
				return
			}
			c := byte(n * 5)
			if (n/180)%4 == 3 {
				// Full-screen scroll, like a long page or a video.
				for i := 0; i < len(desk); i += 4 {
					desk[i], desk[i+1], desk[i+2] = byte(i>>9)+c, byte(i>>14), c
				}
				s.frame(0, 0, w, h, desk, w*4)
			} else {
				for i := 0; i < len(win); i += 4 {
					win[i], win[i+1], win[i+2] = c, byte(i>>11), 255-c
				}
				x := (n * w / 200) % (w - ww)
				if !tiles {
					s.frame(x, h/8, ww, wh, win, ww*4)
				}
				for ty := 0; tiles && ty < wh; ty += 64 {
					for tx := 0; tx < ww; tx += 64 {
						tw, th := min(64, ww-tx), min(64, wh-ty)
						s.frame(x+tx, h/8+ty, tw, th, win[ty*ww*4+tx*4:], ww*4)
					}
					// Spread over the frame, as updates arriving from the network.
					time.Sleep(time.Second / 60 / time.Duration(wh/64+2))
				}
			}
			if n%15 == 0 {
				payload, _ := json.Marshal(map[string]interface{}{"t": "ping", "ts": now.UnixNano()})
				s.mu.Lock()
				s.queueTextLocked(payload)
				s.mu.Unlock()
			}
			if d := time.Since(last); d > 3*time.Second {
				last = time.Now()
				b, by := s.benchSent.Swap(0), s.benchBytes.Swap(0)
				report(fmt.Sprintf("%s, sent %.0f frames/s %.0f MB/s", s.latency.report(),
					float64(b)/d.Seconds(), float64(by)/d.Seconds()/1e6))
			}
		}
	}()
	return s, nil
}
