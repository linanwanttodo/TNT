//go:build !windows

package services

import (
	"os/exec"
	"syscall"
	"time"
)

// prepareBackgroundCommand 让任务进程自成一个进程组，取消/清扫时能覆盖它启动的子进程。
func prepareBackgroundCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// terminateJobProcess 终止任务所在进程组；escalate 时等待 5 秒再升级到 SIGKILL。
func terminateJobProcess(cmd *exec.Cmd, escalate bool) {
	if cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	signalGroup := func(signal syscall.Signal) {
		if err := syscall.Kill(-pid, signal); err == nil {
			return
		}
		_ = cmd.Process.Signal(signal)
	}
	signalGroup(syscall.SIGTERM)
	if !escalate {
		signalGroup(syscall.SIGKILL)
		return
	}
	go func() {
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		<-timer.C
		if cmd.Process.Signal(syscall.Signal(0)) == nil {
			signalGroup(syscall.SIGKILL)
		}
	}()
}
