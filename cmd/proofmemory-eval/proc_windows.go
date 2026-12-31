package main

import (
	"os"
	"os/exec"
	"syscall"
)

func sysProcAttr() *syscall.SysProcAttr {
	// windowsHide and windowsVerbatimArguments=false from spawnSync.
	return &syscall.SysProcAttr{HideWindow: true}
}

// killTree terminates node like spawnSync's SIGKILL on Windows.
func killTree(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func signalOf(state *os.ProcessState) string {
	if state != nil && state.ExitCode() < 0 {
		return "SIGTERM"
	}
	return ""
}
