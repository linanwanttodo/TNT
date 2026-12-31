//go:build !windows

// 文件说明：类 Unix 平台用 signal 0 判断进程是否仍在运行。
package util

import (
	"errors"
	"os"
	"strings"
	"syscall"
)

// pidAlivePlatform 报告 pid 是否存在。
func pidAlivePlatform(pid int) bool {
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = process.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}
	return errors.Is(err, syscall.EPERM) || strings.Contains(strings.ToLower(err.Error()), "operation not permitted")
}
