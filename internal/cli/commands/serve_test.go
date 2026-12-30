// serve 子命令启动路径的测试。
// 来源：extensions/cli/src/commands/serve.test.ts
//
// serve.ts 属于批次 17.6（兄弟线程），其 Go 目标 internal/cli/commands/serve.go
// 尚未落盘；因此依赖 Serve/initializeServices 的用例先以 skip 记录，
// 语言文案相关的断言改为直接验证 serve 启动横幅使用的同一组 i18n key。
package commands

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestServePassesOrgFlagThroughToInitializeServices(t *testing.T) {
	t.Skip("skip: serve.go 与 services.initializeServices（批次 17.6 兄弟线程）尚未落盘")
}

func TestServePrintsStartupCopyInActiveLocale(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleZhCN)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	header := i18n.T("serve.configHeader", nil)
	assistant := i18n.T("serve.assistantLine", map[string]any{"name": "test"})
	if !strings.Contains(header, "配置：") {
		t.Fatalf("config header = %q", header)
	}
	if !strings.Contains(assistant, "助手：test") {
		t.Fatalf("assistant line = %q", assistant)
	}

	banner := RenderServerStartupHelp(9000, 60, false, "test-session")
	joined := strings.Join(banner, "\n")
	if !strings.Contains(joined, "服务器已启动") {
		t.Fatalf("banner = %q", joined)
	}
}
