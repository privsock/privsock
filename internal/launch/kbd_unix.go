//go:build !darwin && !windows

package launch

import (
	"os/exec"
	"strings"
)

// DetectKeyboardLayout returns the first X keyboard layout (0 if unknown).
func DetectKeyboardLayout() uint32 {
	out, err := exec.Command("setxkbmap", "-query").Output()
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(line, "layout:"); ok {
			first, _, _ := strings.Cut(strings.TrimSpace(v), ",")
			return xkbLayouts[first]
		}
	}
	return 0
}
