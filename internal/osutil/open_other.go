//go:build !windows

package osutil

import (
	"os/exec"
	"runtime"
)

// OpenWithSystem opens a file or a folder with its default application
// (e.g. a folder in the file manager, a .rdp file in the RDP client).
func OpenWithSystem(path string) error {
	if runtime.GOOS == "darwin" {
		return StartDetached(exec.Command("open", path))
	}
	return StartDetached(exec.Command("xdg-open", path))
}
