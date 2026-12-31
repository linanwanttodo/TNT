//go:build windows

package implementations

import (
	"os/exec"
	"syscall"
)

func prepareTerminalCommand(cmd *exec.Cmd) {}

// signalTerminalProcess 在 Windows 上只支持强杀；SIGTERM 由 Signal 返回不支持的错误，忽略，等待后续 Kill。
func signalTerminalProcess(cmd *exec.Cmd, signal syscall.Signal) {
	if signal == syscall.SIGKILL {
		_ = cmd.Process.Kill()
		return
	}
	_ = cmd.Process.Signal(signal)
}
