// initializeServices 的模式转换：只把对应模式的覆盖项与 headless 传给工具权限服务。
// 来源：extensions/cli/src/services/index.test.ts
package services

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

const minimalConfig = `name: Test
version: 1.0.0
schema: v1
models:
  - name: test-model
    provider: openai
    model: gpt-4
    apiKey: test-key
`

// writeMinimalConfig 写入一份完整 config.yaml，供不测试配置加载的服务初始化使用。
func writeMinimalConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(minimalConfig), 0o644); err != nil {
		t.Fatalf("write minimal config: %v", err)
	}
}

func swapServiceContainer(t *testing.T) *coreservices.ServiceContainer {
	t.Helper()
	original := ServiceContainer
	ServiceContainer = coreservices.NewServiceContainer()
	t.Cleanup(func() { ServiceContainer = original })
	return ServiceContainer
}

func TestInitializeServicesPassesToolPermissionOverrides(t *testing.T) {
	writeMinimalConfig(t)
	swapServiceContainer(t)

	opts := coreservices.ServiceInitOptions{Headless: true}
	opts.ToolPermissionOverrides.Allow = []string{"tool1"}
	opts.ToolPermissionOverrides.Ask = []string{"tool2"}
	opts.ToolPermissionOverrides.Exclude = []string{"tool3"}
	opts.ToolPermissionOverrides.Mode = permissions.PermissionModeBypassPermissions

	if err := InitializeServices(opts); err != nil {
		t.Fatalf("initialize services failed: %v", err)
	}

	value, err := ServiceContainer.Get(coreservices.ServiceNameToolPermissions)
	if err != nil {
		t.Fatalf("get tool permissions failed: %v", err)
	}
	state, ok := value.(coreservices.ToolPermissionServiceState)
	if !ok {
		t.Fatalf("unexpected state type %T", value)
	}
	if state.CurrentMode != permissions.PermissionModeBypassPermissions {
		t.Fatalf("expected bypassPermissions, got %s", state.CurrentMode)
	}
	if !state.IsHeadless {
		t.Fatalf("expected isHeadless true")
	}
	policies := state.Permissions.Policies
	// bypass 模式下用户覆盖项（含 allow/ask/exclude）位于表头。
	if !hasPolicy(policies, "tool1", permissions.PermissionAllow) {
		t.Fatalf("expected tool1 allow in %+v", policies)
	}
	if !hasPolicy(policies, "tool2", permissions.PermissionAsk) {
		t.Fatalf("expected tool2 ask in %+v", policies)
	}
	if !hasPolicy(policies, "tool3", permissions.PermissionExclude) {
		t.Fatalf("expected tool3 exclude in %+v", policies)
	}
}
