//go:build !darwin && !windows && !(linux && gtk3)

package psmwindow

import "errors"

// Supported: session windows exist on this platform (not on Linux builds
// without gtk3 nor other systems: the session opens in the browser there).
const Supported = false

// Open shows the session in its window.
func Open(Session) error { return errors.New("session windows are not supported on this platform") }

// Focus brings the session's window to the front.
func Focus(string) bool { return false }

// Close closes the session's window (ends the session).
func Close(string) {}
