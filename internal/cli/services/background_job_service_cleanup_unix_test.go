//go:build !windows

package services

import "syscall"

// isProcessAlive 用信号 0 探测进程是否存活（Windows 上另有实现）。
func isProcessAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}
