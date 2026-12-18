//go:build !windows

package launch

import (
	"os/exec"
	"runtime"
)

// OpenWithSystem opens a file or a folder with its default application
// (e.g. a folder in the file manager, a .rdp file in the RDP client).
func OpenWithSystem(path string) error {
	if runtime.GOOS == "darwin" {
		return startDetached(exec.Command("open", path))
	}
	return startDetached(exec.Command("xdg-open", path))
}
