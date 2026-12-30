// 权限集成：headless 的 --allow/--exclude 与 plan 模式禁用写入工具。
// 来源：extensions/cli/src/permissions/permissionChecker.integration.test.ts
package permissions

import (
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/services"
)

func newHeadlessService(overrides *services.InitializeToolServiceOverrides) *services.ToolPermissionService {
	headless := true
	if overrides == nil {
		overrides = &services.InitializeToolServiceOverrides{}
	}
	overrides.IsHeadless = &headless
	service := services.NewToolPermissionService()
	service.InitializeSync(overrides, nil, nil)
	return service
}

func checkWithService(t *testing.T, service *services.ToolPermissionService, name string, args map[string]any) coreperm.PermissionCheckResult {
	t.Helper()
	state := service.GetState()
	return CheckToolPermission(
		coreperm.ToolCallRequest{Name: name, Arguments: args},
		state.Permissions,
	)
}

func TestPermissionIntegrationHeadlessAllow(t *testing.T) {
	service := newHeadlessService(&services.InitializeToolServiceOverrides{Allow: []string{"Edit"}})
	state := service.GetState()
	if !state.IsHeadless {
		t.Fatal("service should be in headless mode")
	}
	if got := checkWithService(t, service, "Edit", map[string]any{}); got.Permission != "allow" {
		t.Errorf("Edit = %q, want allow", got.Permission)
	}
}

func TestPermissionIntegrationHeadlessMultipleAllows(t *testing.T) {
	service := newHeadlessService(&services.InitializeToolServiceOverrides{Allow: []string{"Edit", "Write", "Bash"}})
	for _, tool := range []string{"Edit", "Write", "Bash"} {
		if got := checkWithService(t, service, tool, map[string]any{}); got.Permission != "allow" {
			t.Errorf("%s = %q, want allow", tool, got.Permission)
		}
	}
}

func TestPermissionIntegrationHeadlessRespectsExclude(t *testing.T) {
	service := newHeadlessService(&services.InitializeToolServiceOverrides{Allow: []string{"Read"}, Exclude: []string{"Edit"}})
	if got := checkWithService(t, service, "Read", map[string]any{}); got.Permission != "allow" {
		t.Errorf("Read = %q, want allow", got.Permission)
	}
	if got := checkWithService(t, service, "Edit", map[string]any{}); got.Permission != "exclude" {
		t.Errorf("Edit = %q, want exclude", got.Permission)
	}
}

func TestPermissionIntegrationPlanModeRefusesEveryWrite(t *testing.T) {
	service := newHeadlessService(&services.InitializeToolServiceOverrides{
		Mode:  coreperm.PermissionModePlan,
		Allow: []string{"Edit"},
	})
	if got := checkWithService(t, service, "Edit", map[string]any{"file_path": "notes/implementation.md"}); got.Permission != "exclude" {
		t.Errorf("doc write = %q, want exclude", got.Permission)
	}
	if got := checkWithService(t, service, "Edit", map[string]any{"file_path": "src/index.ts"}); got.Permission != "exclude" {
		t.Errorf("code write = %q, want exclude", got.Permission)
	}
}
