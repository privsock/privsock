//go:build !windows

package osutil

import "os/exec"

// HideWindow keeps a console window from flashing for console-subsystem
// programs started by the application (Windows only).
func HideWindow(*exec.Cmd) {}
