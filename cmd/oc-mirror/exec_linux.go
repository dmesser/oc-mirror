//go:build linux

package main

import (
	"os/exec"
	"syscall"
)

func configureSysProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		// Kill children if parent is dead
		Pdeathsig: syscall.SIGKILL,
		Setpgid:   true,
	}
}
