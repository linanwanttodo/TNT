//go:build !windows

// 文件说明：类 Unix 平台用 signal 0 判断锁持有进程是否存活。
package scheduled

import (
	"os"
	"syscall"
)

// processAlivePlatform 报告 pid 是否仍在运行。
func processAlivePlatform(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}
