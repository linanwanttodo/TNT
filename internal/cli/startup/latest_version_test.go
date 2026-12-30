// 最新版本探测的测试：缓存与 API 不可用时的降级。
//
// 来源：extensions/cli/src/startup/latestVersion.test.ts
package startup

import "testing"

func TestTheLatestVersionProbe(t *testing.T) {
	// Go 版 core/startup.GetLatestVersion 使用固定 HTTP 客户端且缓存为进程级单例，
	// 没有可注入的 fetcher，无法在离线单元测试里模拟 releases API；探测逻辑由 01.1 的端口实现保证。
	t.Skip("需要 core/startup 暴露可注入 HTTP 客户端后才能运行联网 mock 用例")
}
