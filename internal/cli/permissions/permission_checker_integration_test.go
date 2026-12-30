// 权限集成：headless 的 --allow/--exclude 与 plan 模式禁用写入工具。
// 来源：extensions/cli/src/permissions/permissionChecker.integration.test.ts
//
// 移植说明：ToolPermissionService 属 batch 16（internal/core/services），尚未落盘；
// 本文件按其 TS 形状（NewToolPermissionService / InitializeSync / GetState）编写，
// 待 batch 16 落盘后按实际导出名对齐。
package permissions

import (
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/services"
)

func checkWithService(t *testing.T, service interface {
	GetState() services.ToolPermissionState
}, name string, args map[string]any) coreperm.PermissionCheckResult {
	t.Helper()
	state := service.GetState()
	return CheckToolPermission(
		coreperm.ToolCallRequest{Name: name, Arguments: args},
		state.Permissions,
	)
}

func TestPermissionIntegrationHeadlessAllow(t *testing.T) {
	service := services.NewToolPermissionService()
	service.InitializeSync(services.ToolPermissionInitializeOptions{
		Allow:      []string{"Edit"},
		IsHeadless: true,
	})
	state := service.GetState()
	if !state.IsHeadless {
		t.Fatal("service should be in headless mode")
	}
	if got := checkWithService(t, service, "Edit", map[string]any{}); got.Permission != "allow" {
		t.Errorf("Edit = %q, want allow", got.Permission)
	}
}

func TestPermissionIntegrationHeadlessMultipleAllows(t *testing.T) {
	service := services.NewToolPermissionService()
	service.InitializeSync(services.ToolPermissionInitializeOptions{
		Allow:      []string{"Edit", "Write", "Bash"},
		IsHeadless: true,
	})
	for _, tool := range []string{"Edit", "Write", "Bash"} {
		if got := checkWithService(t, service, tool, map[string]any{}); got.Permission != "allow" {
			t.Errorf("%s = %q, want allow", tool, got.Permission)
		}
	}
}

func TestPermissionIntegrationHeadlessRespectsExclude(t *testing.T) {
	service := services.NewToolPermissionService()
	service.InitializeSync(services.ToolPermissionInitializeOptions{
		Allow:      []string{"Read"},
		Exclude:    []string{"Edit"},
		IsHeadless: true,
	})
	if got := checkWithService(t, service, "Read", map[string]any{}); got.Permission != "allow" {
		t.Errorf("Read = %q, want allow", got.Permission)
	}
	if got := checkWithService(t, service, "Edit", map[string]any{}); got.Permission != "exclude" {
		t.Errorf("Edit = %q, want exclude", got.Permission)
	}
}

func TestPermissionIntegrationPlanModeRefusesEveryWrite(t *testing.T) {
	service := services.NewToolPermissionService()
	service.InitializeSync(services.ToolPermissionInitializeOptions{
		Mode:       "plan",
		Allow:      []string{"Edit"},
		IsHeadless: true,
	})
	if got := checkWithService(t, service, "Edit", map[string]any{"file_path": "notes/implementation.md"}); got.Permission != "exclude" {
		t.Errorf("doc write = %q, want exclude", got.Permission)
	}
	if got := checkWithService(t, service, "Edit", map[string]any{"file_path": "src/index.ts"}); got.Permission != "exclude" {
		t.Errorf("code write = %q, want exclude", got.Permission)
	}
}
