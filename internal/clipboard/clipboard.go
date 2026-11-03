// Package clipboard reads and writes the system clipboard (text) natively
// where the platform allows it, and exposes its change counter: a cheap way
// to notice that something was copied, without reading the content.
package clipboard

import "errors"

// ErrUnsupported is returned where no native implementation exists (the
// caller then falls back to the toolkit's clipboard).
var ErrUnsupported = errors.New("clipboard: not supported on this platform")
