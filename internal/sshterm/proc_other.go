//go:build !windows

package sshterm

import "os/exec"

func hideWindow(*exec.Cmd) {}
