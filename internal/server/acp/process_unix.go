// 文件说明：Unix 平台的进程组控制实现，用于在终止时一并清理子进程组。
//go:build unix

package acp

import (
	"os/exec"
	"syscall"
)

// setProcessGroup 将子进程放入独立进程组，便于后续统一终止。
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killProcessGroup 先向整个进程组发送 SIGKILL，再兜底终止主进程。
func killProcessGroup(cmd *exec.Cmd) {
	pid := cmd.Process.Pid
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	_ = cmd.Process.Kill()
}
