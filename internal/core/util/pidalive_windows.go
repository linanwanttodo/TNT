//go:build windows

// 文件说明：Windows 下用 OpenProcess 判断进程是否仍在运行（Signal(0) 在 Windows 上不可用）。
package util

import "syscall"

// pidAlivePlatform 报告 pid 是否存在。
func pidAlivePlatform(pid int) bool {
	const processQueryLimitedInformation = 0x1000
	handle, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false
	}
	_ = syscall.CloseHandle(handle)
	return true
}
