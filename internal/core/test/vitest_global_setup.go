// 测试环境全局初始化：把 TNT_GLOBAL_DIR / HOME / USERPROFILE 指向临时目录，
// 避免测试套件读写开发者真实的 ~/.tnt。
// 来源：core/test/vitest.global-setup.ts
package test

import (
	"os"
	"path/filepath"
)

// GlobalSetup 创建临时全局目录并设置相关环境变量；返回的 cleanup 删除该目录。
// 保留历史后缀 .continue-test，因为 testEnv 测试会检查它。
func GlobalSetup() (cleanup func()) {
	root, err := os.MkdirTemp("", "tnt-core-test-")
	if err != nil {
		return func() {}
	}
	globalDir := filepath.Join(root, ".continue-test")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		return func() { _ = os.RemoveAll(root) }
	}
	_ = os.Setenv("TNT_GLOBAL_DIR", globalDir)
	_ = os.Setenv("HOME", globalDir)
	_ = os.Setenv("USERPROFILE", globalDir)
	return func() {
		_ = os.RemoveAll(root)
	}
}
