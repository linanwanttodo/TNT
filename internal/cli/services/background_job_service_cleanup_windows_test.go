//go:build windows

package services

// isProcessAlive 在 Windows 上不做存活探测，清理用例按平台跳过。
func isProcessAlive(pid int) bool {
	return false
}
