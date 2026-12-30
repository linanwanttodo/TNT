//go:build windows

package services

import "os/exec"

func prepareBackgroundCommand(cmd *exec.Cmd) {}

func terminateJobProcess(cmd *exec.Cmd, escalate bool) {
	if cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
}
