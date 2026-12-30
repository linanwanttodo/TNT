//go:build unix

// 文件说明：在类 Unix 系统上采集进程 CPU 时间与常驻内存（RSS）。
package obs

import (
	"os"
	"strconv"
	"strings"
	"syscall"
)

// processSnapshot 返回当前进程累计 CPU 时间（秒）与常驻内存（字节）。
func processSnapshot() (cpuSeconds float64, rssBytes uint64) {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err == nil {
		cpuSeconds = timevalSeconds(ru.Utime) + timevalSeconds(ru.Stime)
	}
	// Linux 通过 /proc/self/statm 的第二个字段读取当前 RSS（单位：页）。
	// 其他类 Unix 系统没有该文件时保持为 0，不影响 CPU 指标。
	if data, err := os.ReadFile("/proc/self/statm"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 2 {
			if pages, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
				rssBytes = pages * uint64(os.Getpagesize())
			}
		}
	}
	return cpuSeconds, rssBytes
}

// timevalSeconds 将 timeval 转换为秒数。
func timevalSeconds(tv syscall.Timeval) float64 {
	return float64(tv.Sec) + float64(tv.Usec)/1e6
}
