// 文件说明：测试共用辅助函数，负责在测试结束时释放全局存储连接，避免 Windows 临时目录清理失败。
package main

import "testing"

// setTestDataDir 设置测试数据目录，并在测试清理阶段先关闭数据库句柄。
func setTestDataDir(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("BAREZEN_DATA_DIR", dir)
	t.Cleanup(func() { _ = closeStore() })
}
