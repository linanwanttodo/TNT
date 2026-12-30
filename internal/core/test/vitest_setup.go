// 测试环境兜底隔离：没有跑全局 setup 或忘记设置 TNT_GLOBAL_DIR 的套件，
// 也不能把全局目录解析到开发者真实的 ~/.tnt。
// 来源：core/test/vitest.setup.ts
package test

import (
	"os"
)

// EnsureTestEnv 在 TNT_GLOBAL_DIR 未设置时创建一个临时兜底目录并设置它；
// 返回的 cleanup 在进程退出时删除该目录。TS 中另外注入 fetch/TextEncoder 等
// 全局对象，Go 标准库已内置，无需移植。
func EnsureTestEnv() (cleanup func()) {
	if os.Getenv("TNT_GLOBAL_DIR") != "" {
		return func() {}
	}
	fallback, err := os.MkdirTemp("", "tnt-core-test-fallback-")
	if err != nil {
		return func() {}
	}
	_ = os.Setenv("TNT_GLOBAL_DIR", fallback)
	return func() {
		_ = os.RemoveAll(fallback)
	}
}
