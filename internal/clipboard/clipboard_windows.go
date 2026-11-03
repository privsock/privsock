//go:build windows

package clipboard

import "syscall"

var getClipboardSequenceNumber = syscall.NewLazyDLL("user32.dll").NewProc("GetClipboardSequenceNumber")

// Text is left to the toolkit on Windows (CF_UNICODETEXT, which Windows
// synthesizes from the other text formats).
func Text() (string, error) { return "", ErrUnsupported }

// SetText is left to the toolkit on Windows.
func SetText(string) error { return ErrUnsupported }

// ChangeCount returns the clipboard sequence number, incremented at each copy.
func ChangeCount() (uint64, bool) {
	n, _, _ := getClipboardSequenceNumber.Call()
	return uint64(n), n != 0
}
