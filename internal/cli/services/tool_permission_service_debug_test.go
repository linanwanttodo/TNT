// ToolPermissionService 调试测试：各模式下 Write 工具策略与解析顺序。
// 来源：extensions/cli/src/services/ToolPermissionService.debug.test.ts
package services

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestToolPermissionServiceDebug(t *testing.T) {
	for _, mode := range []permissions.PermissionMode{"default", "plan", "bypassPermissions"} {
		t.Run(string(mode)+" mode", func(t *testing.T) {
			t.Run("should have correct Write tool permission in "+string(mode)+" mode", func(t *testing.T) {
				service := coreservices.NewToolPermissionService()
				service.InitializeSync(&coreservices.InitializeToolServiceOverrides{Mode: mode}, nil, nil)
				policies := service.GetPermissions().Policies
				writePolicy := findPolicy(policies, "Write")
				wildcardPolicy := findPolicy(policies, "*")

				switch mode {
				case permissions.PermissionModePlan:
					// plan 模式把 Write 收窄到文档路径。
					if writePolicy == nil || writePolicy.Permission != permissions.PermissionExclude {
						t.Fatalf("expected Write exclude, got %+v", writePolicy)
					}
				case permissions.PermissionModeBypassPermissions:
					if wildcardPolicy == nil || wildcardPolicy.Permission != permissions.PermissionAllow {
						t.Fatalf("expected wildcard allow, got %+v", wildcardPolicy)
					}
				}
			})

			t.Run("should check tool resolution order in "+string(mode)+" mode", func(t *testing.T) {
				service := coreservices.NewToolPermissionService()
				service.InitializeSync(&coreservices.InitializeToolServiceOverrides{Mode: mode}, nil, nil)
				policies := service.GetPermissions().Policies

				if mode == permissions.PermissionModePlan {
					writeIndex := -1
					wildcardIndex := -1
					for index, policy := range policies {
						if policy.Tool == "Write" && writeIndex == -1 {
							writeIndex = index
						}
						if policy.Tool == "*" && wildcardIndex == -1 {
							wildcardIndex = index
						}
					}
					if writeIndex < 0 {
						t.Fatalf("expected Write policy")
					}
					if wildcardIndex >= 0 && writeIndex >= wildcardIndex {
						t.Fatalf("Write exclusion must precede wildcard ask (write=%d wildcard=%d)", writeIndex, wildcardIndex)
					}
					if policies[writeIndex].Permission != permissions.PermissionExclude {
						t.Fatalf("Write must be excluded in plan mode")
					}
				}
			})
		})
	}

	t.Run("should demonstrate policy precedence with user config", func(t *testing.T) {
		service := coreservices.NewToolPermissionService()
		service.InitializeSync(&coreservices.InitializeToolServiceOverrides{
			Allow: []string{"Write"},
			Mode:  "default",
		}, nil, nil)

		service.SwitchMode("plan")
		policies := service.GetPermissions().Policies
		writePolicy := findPolicy(policies, "Write")
		if writePolicy == nil || writePolicy.Permission != permissions.PermissionExclude {
			t.Fatalf("expected Write exclude after switching to plan, got %+v", writePolicy)
		}
	})
}
