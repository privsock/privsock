package launch

import (
	"os/exec"
	"strings"
)

// DetectKeyboardLayout returns the layout of the current macOS input source (0 if unknown).
func DetectKeyboardLayout() uint32 {
	out, err := exec.Command("defaults", "read", "com.apple.HIToolbox", "AppleCurrentKeyboardLayoutInputSourceID").Output()
	if err != nil {
		return 0
	}
	id := strings.TrimSpace(string(out)) // com.apple.keylayout.French
	name := strings.ToLower(id[strings.LastIndex(id, ".")+1:])
	return macLayouts[name]
}
