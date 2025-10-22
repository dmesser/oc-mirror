//go:build darwin

package main

import (
	"os/exec"
	"syscall"
)

func configureSysProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		// Setpgid is supported on macOS
		Setpgid: true,
	}
}
