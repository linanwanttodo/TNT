// 文件说明：非 Unix 平台的进程组控制实现，仅提供基础的空实现与单进程终止。
//go:build !unix

package acp

import (
	"os/exec"
)

// setProcessGroup 在非 Unix 平台上无需设置进程组，保持空实现。
func setProcessGroup(cmd *exec.Cmd) {}

// killProcessGroup 直接终止子进程本身。
func killProcessGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
