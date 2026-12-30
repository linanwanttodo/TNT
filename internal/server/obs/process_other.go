//go:build !unix

// 文件说明：非类 Unix 系统上的进程指标占位实现。
package obs

// processSnapshot 在不支持的系统上返回零值。
func processSnapshot() (cpuSeconds float64, rssBytes uint64) {
	return 0, 0
}
