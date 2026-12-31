//go:build windows

// 文件说明：Windows 下用 OpenProcess 判断锁持有进程是否存活。
package scheduled

import "syscall"

// processAlivePlatform 报告 pid 是否仍在运行。
func processAlivePlatform(pid int) bool {
	const processQueryLimitedInformation = 0x1000
	handle, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false
	}
	_ = syscall.CloseHandle(handle)
	return true
}
