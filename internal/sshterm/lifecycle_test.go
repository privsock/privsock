//go:build !windows

package sshterm

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countingEvents counts the Closed events per session ID.
type countingEvents struct {
	closed sync.Map // id → *atomic.Int64
}

func (c *countingEvents) Data(string, []byte, int64) {}
func (c *countingEvents) Closed(id, _ string) {
	v, _ := c.closed.LoadOrStore(id, new(atomic.Int64))
	v.(*atomic.Int64).Add(1)
}
func (c *countingEvents) count(id string) int64 {
	if v, ok := c.closed.Load(id); ok {
		return v.(*atomic.Int64).Load()
	}
	return 0
}

func sleeper(cleaned *atomic.Int64) *Command {
	return &Command{Path: "sh", Args: []string{"-c", "sleep 30"}, Cleanup: func() { cleaned.Add(1) }}
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A session closed while its backend is being created must not leak it
// (process, key file, Command.Cleanup such as a temporary wallet).
// Not parallel: testHookOpened is global.
func TestCloseDuringOpen(t *testing.T) {
	ev := &countingEvents{}
	m := NewManager(t.TempDir(), ev)
	testHookOpened = func(id string) { m.Close(id) }
	defer func() { testHookOpened = nil }()
	var cleaned atomic.Int64
	if err := m.Open("t1", Params{Command: sleeper(&cleaned)}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "backend cleanup", func() bool { return cleaned.Load() == 1 })
	if m.Count() != 0 || ev.count("t1") != 1 {
		t.Fatalf("count %d, closed events %d", m.Count(), ev.count("t1"))
	}
	if err := m.Write("t1", []byte("x")); err == nil {
		t.Fatal("write to a closed session")
	}
}

// A session ID reused by a new session: the end of the previous one, reported
// late by its backend, must not close the new one.
func TestSessionIDReuse(t *testing.T) {
	ev := &countingEvents{}
	m := NewManager(t.TempDir(), ev)
	var first, second, third atomic.Int64
	if err := m.Open("tab", Params{Command: sleeper(&first)}); err != nil {
		t.Fatal(err)
	}
	m.Close("tab") // its process ends; the watcher reports it a little later
	if err := m.Open("tab", Params{Command: sleeper(&second)}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(800 * time.Millisecond) // past the watcher's 500 ms grace delay
	if first.Load() != 1 || second.Load() != 0 || m.Count() != 1 || ev.count("tab") != 1 {
		t.Fatalf("first cleaned %d, second cleaned %d, count %d, closed events %d",
			first.Load(), second.Load(), m.Count(), ev.count("tab"))
	}
	if err := m.Write("tab", []byte("x")); err != nil {
		t.Fatalf("new session closed: %v", err)
	}

	// Opened again while still open: the previous session ends silently.
	if err := m.Open("tab", Params{Command: sleeper(&third)}); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "replaced session cleanup", func() bool { return second.Load() == 1 })
	time.Sleep(800 * time.Millisecond)
	if third.Load() != 0 || m.Count() != 1 || ev.count("tab") != 1 {
		t.Fatalf("third cleaned %d, count %d, closed events %d", third.Load(), m.Count(), ev.count("tab"))
	}
	m.CloseAll()
	waitUntil(t, "last cleanup", func() bool { return third.Load() == 1 })
	if ev.count("tab") != 2 {
		t.Fatalf("closed events %d", ev.count("tab"))
	}
}

func TestSweepStaleKeys(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	old := filepath.Join(dir, "pam_ssh_key_old")
	fresh := filepath.Join(dir, "pam_ssh_key_fresh")
	other := filepath.Join(dir, "other_old")
	for _, p := range []string{old, fresh, other} {
		if err := os.WriteFile(p, []byte("k"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-2 * time.Hour)
	for _, p := range []string{old, other} {
		if err := os.Chtimes(p, past, past); err != nil {
			t.Fatal(err)
		}
	}
	sweepStaleKeys(dir, time.Hour)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("stale key kept: %v", err)
	}
	for _, p := range []string{fresh, other} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s removed: %v", p, err)
		}
	}
}

// NewManager sweeps keySweepDir (a private folder in the tests, see
// TestMain), not the real temporary folder.
func TestNewManagerSweepsKeySweepDir(t *testing.T) {
	stale := filepath.Join(keySweepDir(), "pam_ssh_key_stale")
	if filepath.Dir(stale) == filepath.Clean(os.TempDir()) {
		t.Fatal("the tests sweep the real temporary folder")
	}
	if err := os.WriteFile(stale, []byte("k"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(stale, past, past); err != nil {
		t.Fatal(err)
	}
	NewManager(t.TempDir(), &countingEvents{})
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale key kept: %v", err)
	}
}

// The key file is created private.
func TestWriteKeyMode(t *testing.T) {
	t.Parallel()
	p, err := writeKey([]byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(p)
	if info, err := os.Stat(p); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v %v", info.Mode(), err)
	}
}
