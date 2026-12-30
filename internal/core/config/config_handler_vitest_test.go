// ConfigHandler 与 E2E 配置加载测试。
//
// 来源：core/config/ConfigHandler.vitest.ts
//
// TS 里整个 describe 被 describe.skip 跳过；这里同样保留为跳过用例，
// 另加一条不依赖外部配置的初始化冒烟断言。
package config

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type handlerTestIDE struct {
	core.IDE
}

func (m *handlerTestIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return nil, nil
}

func (m *handlerTestIDE) FileExists(ctx context.Context, uri string) (bool, error) {
	return false, nil
}

func (m *handlerTestIDE) ReadFile(ctx context.Context, uri string) (string, error) {
	return "", nil
}

func TestConfigHandlerSmoke(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	handler := NewConfigHandler(&handlerTestIDE{}, nil)
	// 等待首次初始化完成。
	<-handler.IsInitialized
	if len(handler.ProfileDescriptions()) != 1 {
		t.Fatalf("profileDescriptions = %+v", handler.ProfileDescriptions())
	}
	if handler.CurrentProfile == nil || handler.CurrentProfile.ProfileDescription().ID != "local" {
		t.Fatalf("currentProfile = %+v", handler.CurrentProfile)
	}
}

func TestConfigHandlerSkippedCasesFromTS(t *testing.T) {
	// 以下用例在 TS 里处于 describe.skip，依赖完整 runner/fixture 才能运行。
	cases := []string{
		"should show only local profile",
		"should load the default config successfully",
		"should add a system message from config.ts",
		"should acknowledge override from .tntrc.json",
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			t.Skip("对应 TS describe.skip，待完整测试 fixture 落盘后启用")
		})
	}
}
