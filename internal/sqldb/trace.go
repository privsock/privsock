package sqldb

import "sync/atomic"

// Trace receives the diagnostic lines of an engine's connections (none by
// default): set by the application when diagnostics are enabled, read by the
// connection goroutines (hence atomic). The zero value traces nothing.
type Trace struct {
	f atomic.Pointer[func(format string, args ...any)]
}

// Set installs the receiver (nil = none).
func (t *Trace) Set(f func(format string, args ...any)) {
	if f == nil {
		t.f.Store(nil)
		return
	}
	t.f.Store(&f)
}

// On reports whether a receiver is installed.
func (t *Trace) On() bool { return t.f.Load() != nil }

// Printf sends a line to the receiver, if any.
func (t *Trace) Printf(format string, args ...any) {
	if f := t.f.Load(); f != nil {
		(*f)(format, args...)
	}
}
