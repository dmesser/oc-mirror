//go:build !linux && !darwin

package main

import "os/exec"

func configureSysProcAttr(cmd *exec.Cmd) {
	// No platform-specific configuration for other OSes
}
