//go:build !darwin && !windows

package clipboard

// Text is left to the toolkit (GTK converts the text formats itself).
func Text() (string, error) { return "", ErrUnsupported }

// SetText is left to the toolkit.
func SetText(string) error { return ErrUnsupported }

// ChangeCount is not available: copies are noticed when a session gets the focus.
func ChangeCount() (uint64, bool) { return 0, false }
