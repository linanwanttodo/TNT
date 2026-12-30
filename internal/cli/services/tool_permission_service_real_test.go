// ToolPermissionService 真实权限检查：plan/auto 模式下的工具裁决与模式覆盖。
// 来源：extensions/cli/src/services/ToolPermissionService.real.test.ts
package services

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func checkTool(t *testing.T, service *coreservices.ToolPermissionService, name string, args map[string]any) permissions.PermissionPolicy {
	t.Helper()
	return permissions.CheckToolPermissionCLI(permissions.ToolCallRequest{
		Name:      name,
		Arguments: args,
	}, service.GetPermissions()).Permission
}

func TestToolPermissionServiceReal(t *testing.T) {
	t.Run("Plan Mode Real Tool Tests", func(t *testing.T) {
		newPlanService := func() *coreservices.ToolPermissionService {
			service := coreservices.NewToolPermissionService()
			service.InitializeSync(&coreservices.InitializeToolServiceOverrides{Mode: permissions.PermissionModePlan}, nil, nil)
			return service
		}

		t.Run("should deny Write tool in plan mode", func(t *testing.T) {
			service := newPlanService()
			if got := checkTool(t, service, "Write", map[string]any{"path": "test.txt", "content": "test"}); got != permissions.PermissionExclude {
				t.Fatalf("expected exclude, got %s", got)
			}
		})
		t.Run("should deny Edit tool in plan mode", func(t *testing.T) {
			service := newPlanService()
			if got := checkTool(t, service, "Edit", map[string]any{"path": "test.txt", "old_str": "old", "new_str": "new"}); got != permissions.PermissionExclude {
				t.Fatalf("expected exclude, got %s", got)
			}
		})
		t.Run("should allow Bash tool in plan mode", func(t *testing.T) {
			service := newPlanService()
			if got := checkTool(t, service, "Bash", map[string]any{"command": "ls"}); got != permissions.PermissionAllow {
				t.Fatalf("expected allow, got %s", got)
			}
		})
		t.Run("should allow Read tool in plan mode", func(t *testing.T) {
			service := newPlanService()
			if got := checkTool(t, service, "Read", map[string]any{"path": "test.txt"}); got != permissions.PermissionAllow {
				t.Fatalf("expected allow, got %s", got)
			}
		})
		t.Run("should allow List tool in plan mode", func(t *testing.T) {
			service := newPlanService()
			if got := checkTool(t, service, "List", map[string]any{"path": "."}); got != permissions.PermissionAllow {
				t.Fatalf("expected allow, got %s", got)
			}
		})
		t.Run("should allow unknown tools in plan mode (for MCP tools via wildcard)", func(t *testing.T) {
			service := newPlanService()
			// plan 模式把 MCP / 插件工具留在 ask；headless 会拒绝它们。
			if got := checkTool(t, service, "some_mcp_tool", map[string]any{}); got != permissions.PermissionAsk {
				t.Fatalf("expected ask, got %s", got)
			}
		})
	})

	t.Run("Auto Mode Real Tool Tests", func(t *testing.T) {
		newAutoService := func() *coreservices.ToolPermissionService {
			service := coreservices.NewToolPermissionService()
			service.InitializeSync(&coreservices.InitializeToolServiceOverrides{Mode: permissions.PermissionModeBypassPermissions}, nil, nil)
			return service
		}

		t.Run("should allow Write tool in auto mode", func(t *testing.T) {
			service := newAutoService()
			if got := checkTool(t, service, "Write", map[string]any{"path": "test.txt", "content": "test"}); got != permissions.PermissionAllow {
				t.Fatalf("expected allow, got %s", got)
			}
		})
		t.Run("should allow Bash tool in auto mode", func(t *testing.T) {
			service := newAutoService()
			if got := checkTool(t, service, "Bash", map[string]any{"command": "ls"}); got != permissions.PermissionAllow {
				t.Fatalf("expected allow, got %s", got)
			}
		})
		t.Run("should allow unknown tools in auto mode (wildcard allow)", func(t *testing.T) {
			service := newAutoService()
			if got := checkTool(t, service, "unknown_tool", map[string]any{}); got != permissions.PermissionAllow {
				t.Fatalf("expected allow, got %s", got)
			}
		})
	})

	t.Run("Mode Override Test", func(t *testing.T) {
		t.Run("should override user permissions when switching to plan mode", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			service.InitializeSync(&coreservices.InitializeToolServiceOverrides{
				Allow: []string{"Write"},
				Mode:  permissions.PermissionModeDefault,
			}, nil, nil)

			args := map[string]any{"filepath": "src/app.ts", "content": "test"}
			if got := checkTool(t, service, "Write", args); got != permissions.PermissionAllow {
				t.Fatalf("expected allow in default mode, got %s", got)
			}

			// 切到 plan 模式：模式把写操作收窄到文档路径，覆盖用户的宽泛允许。
			service.SwitchMode(permissions.PermissionModePlan)
			if got := checkTool(t, service, "Write", args); got != permissions.PermissionExclude {
				t.Fatalf("expected exclude after switching to plan mode, got %s", got)
			}
		})
	})
}
