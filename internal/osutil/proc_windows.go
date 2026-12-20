//go:build windows

package osutil

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

// HideWindow keeps a console window from flashing for console-subsystem
// programs started by the application (sdl-freerdp, ssh.exe).
func HideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
