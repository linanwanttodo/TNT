//go:build unix

// 文件说明：在类 Unix 系统上读取并尝试提升文件描述符上限，供压测客户端数上限计算使用。
package main

import "syscall"

// fdCapacity 返回当前进程可用的文件描述符软上限；若权限允许则先尝试提升到硬上限。
// raised 表示本次是否成功提升了软上限。
func fdCapacity() (capacity uint64, raised bool, err error) {
	var rl syscall.Rlimit
	if err = syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rl); err != nil {
		return 0, false, err
	}
	if rl.Cur < rl.Max {
		next := rl
		next.Cur = rl.Max
		if setErr := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &next); setErr == nil {
			rl.Cur = rl.Max
			raised = true
		}
	}
	return uint64(rl.Cur), raised, nil
}
