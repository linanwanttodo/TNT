//go:build !windows

package implementations

import (
	"os/exec"
	"syscall"
)

// prepareTerminalCommand 让等待完成的命令自成进程组：超时杀进程时连同它启动的子进程一起结束，
// 避免子进程继续占着输出管道把 Wait 拖到宽限期。
func prepareTerminalCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// signalTerminalProcess 把信号发给整个进程组，组不存在时回退到单进程。
func signalTerminalProcess(cmd *exec.Cmd, signal syscall.Signal) {
	if err := syscall.Kill(-cmd.Process.Pid, signal); err != nil {
		_ = cmd.Process.Signal(signal)
	}
}
