// ToolPermissionService 模式功能：默认模式、plan 模式表、auto 模式通配、
// 模式切换与用户策略保留、状态一致性。
// 来源：extensions/cli/src/services/ToolPermissionService.modes.test.ts
package services

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestToolPermissionServiceModes(t *testing.T) {
	t.Run("mode initialization", func(t *testing.T) {
		t.Run("should initialize with auto mode by default", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			state := service.InitializeSync(nil, nil, nil)
			if state.CurrentMode != "auto" {
				t.Fatalf("expected auto, got %s", state.CurrentMode)
			}
		})

		t.Run("should initialize with specified mode", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			state := service.InitializeSync(&coreservices.InitializeToolServiceOverrides{Mode: "plan"}, nil, nil)
			if state.CurrentMode != "plan" {
				t.Fatalf("expected plan, got %s", state.CurrentMode)
			}
		})

		t.Run("should generate correct policies for plan mode", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			state := service.InitializeSync(&coreservices.InitializeToolServiceOverrides{Mode: "plan"}, nil, nil)
			policies := state.Permissions.Policies

			for _, check := range []struct {
				tool       string
				permission permissions.PermissionPolicy
			}{
				{"Write", permissions.PermissionExclude},
				{"Edit", permissions.PermissionExclude},
				{"Bash", permissions.PermissionAllow},
				{"Read", permissions.PermissionAllow},
				{"Search", permissions.PermissionAllow},
				{"List", permissions.PermissionAllow},
				{"*", permissions.PermissionAsk},
			} {
				if !hasPolicy(policies, check.tool, check.permission) {
					t.Fatalf("expected %s %s in plan policies", check.tool, check.permission)
				}
			}
		})

		t.Run("should generate correct policies for auto mode", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			state := service.InitializeSync(&coreservices.InitializeToolServiceOverrides{Mode: "bypassPermissions"}, nil, nil)
			policies := state.Permissions.Policies
			expected := permissions.ToolPermissionPolicy{
				Tool:             "*",
				Permission:       permissions.PermissionAllow,
				AllowUnsafeCalls: true,
			}
			if len(policies) == 0 || !reflect.DeepEqual(policies[0], expected) {
				t.Fatalf("expected first policy %+v, got %+v", expected, policies)
			}
		})

		t.Run("should have mode-specific policy positioning", func(t *testing.T) {
			normalService := coreservices.NewToolPermissionService()
			normalState := normalService.InitializeSync(&coreservices.InitializeToolServiceOverrides{Mode: "default"}, nil, nil)
			planService := coreservices.NewToolPermissionService()
			planState := planService.InitializeSync(&coreservices.InitializeToolServiceOverrides{Mode: "plan"}, nil, nil)

			first := normalState.Permissions.Policies[0]
			if first.Tool == "*" && first.Permission == permissions.PermissionExclude {
				t.Fatalf("normal mode should not start with wildcard exclude")
			}
			if !hasPolicy(planState.Permissions.Policies, "Write", permissions.PermissionExclude) ||
				!hasPolicy(planState.Permissions.Policies, "Read", permissions.PermissionAllow) {
				t.Fatalf("plan mode should exclude writes and allow reads")
			}
		})
	})

	t.Run("mode switching", func(t *testing.T) {
		t.Run("should switch from normal to plan mode", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			service.InitializeSync(nil, nil, nil)
			if service.GetCurrentMode() != "auto" {
				t.Fatalf("expected auto, got %s", service.GetCurrentMode())
			}
			newState := service.SwitchMode("plan")
			if newState.CurrentMode != "plan" || service.GetCurrentMode() != "plan" {
				t.Fatalf("expected plan after switch")
			}
		})

		t.Run("should update policies when switching modes", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			service.InitializeSync(&coreservices.InitializeToolServiceOverrides{Mode: "default"}, nil, nil)
			normalPolicies := append([]permissions.ToolPermissionPolicy{}, service.GetPermissions().Policies...)
			service.SwitchMode("plan")
			planPolicies := service.GetPermissions().Policies
			if reflect.DeepEqual(planPolicies, normalPolicies) {
				t.Fatalf("plan policies should differ from default")
			}
			if !hasPolicy(planPolicies, "Write", permissions.PermissionExclude) {
				t.Fatalf("expected Write exclude in plan")
			}
		})

		t.Run("should use absolute override for plan mode (ignore non-mode policies)", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			service.InitializeSync(&coreservices.InitializeToolServiceOverrides{
				Allow:   []string{"allowedTool"},
				Exclude: []string{"excludedTool"},
			}, nil, nil)
			service.SwitchMode("plan")
			newPolicies := service.GetPermissions().Policies

			// plan 模式用自身表替换用户的 allow/ask；用户的 exclude 存活（audit #16）。
			writePolicy := findPolicy(newPolicies, "Write")
			if writePolicy == nil || writePolicy.Permission != permissions.PermissionExclude {
				t.Fatalf("expected Write exclude")
			}
			if findPolicy(newPolicies, "allowedTool") != nil {
				t.Fatalf("user allow should not apply in plan mode")
			}
			userExclude := findPolicy(newPolicies, "excludedTool")
			if userExclude == nil || userExclude.Permission != permissions.PermissionExclude {
				t.Fatalf("user exclude should survive plan mode")
			}
		})

		t.Run("should handle switching between different modes", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			service.InitializeSync(nil, nil, nil)
			service.SwitchMode("plan")
			if service.GetCurrentMode() != "plan" {
				t.Fatalf("expected plan")
			}
			service.SwitchMode("bypassPermissions")
			if service.GetCurrentMode() != "bypassPermissions" {
				t.Fatalf("expected bypassPermissions")
			}
			service.SwitchMode("default")
			if service.GetCurrentMode() != "default" {
				t.Fatalf("expected default")
			}
		})

		t.Run("should preserve original user policies when switching modes", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			service.InitializeSync(&coreservices.InitializeToolServiceOverrides{
				Allow:   []string{"customAllowedTool"},
				Exclude: []string{"customExcludedTool"},
				Ask:     []string{"customAskTool"},
			}, nil, nil)

			countUserPolicies := func(policies []permissions.ToolPermissionPolicy) int {
				count := 0
				for _, policy := range policies {
					if policy.Tool == "customAllowedTool" || policy.Tool == "customExcludedTool" || policy.Tool == "customAskTool" {
						count++
					}
				}
				return count
			}
			if countUserPolicies(service.GetPermissions().Policies) != 3 {
				t.Fatalf("expected 3 user policies")
			}

			service.SwitchMode("plan")
			planPolicies := service.GetPermissions().Policies
			if findPolicy(planPolicies, "customAllowedTool") != nil {
				t.Fatalf("user allow should be dropped in plan mode")
			}
			if findPolicy(planPolicies, "customAskTool") != nil {
				t.Fatalf("user ask should be dropped in plan mode")
			}
			if userExclude := findPolicy(planPolicies, "customExcludedTool"); userExclude == nil || userExclude.Permission != permissions.PermissionExclude {
				t.Fatalf("user exclude should survive plan mode")
			}

			service.SwitchMode("default")
			restored := service.GetPermissions().Policies
			if countUserPolicies(restored) != 3 {
				t.Fatalf("expected 3 restored user policies, got %d", countUserPolicies(restored))
			}
			if !hasPolicy(restored, "customAllowedTool", permissions.PermissionAllow) ||
				!hasPolicy(restored, "customExcludedTool", permissions.PermissionExclude) ||
				!hasPolicy(restored, "customAskTool", permissions.PermissionAsk) {
				t.Fatalf("user policies not restored")
			}
		})

		t.Run("should override user permissions in plan mode", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			service.InitializeSync(&coreservices.InitializeToolServiceOverrides{
				Allow: []string{"Write", "Edit", "Bash"},
				Mode:  "plan",
			}, nil, nil)
			policies := service.GetPermissions().Policies
			if !hasPolicy(policies, "Write", permissions.PermissionExclude) {
				t.Fatalf("expected Write exclude in plan mode")
			}
			if !hasPolicy(policies, "Edit", permissions.PermissionExclude) {
				t.Fatalf("expected Edit exclude in plan mode")
			}
			if !hasPolicy(policies, "Bash", permissions.PermissionAllow) {
				t.Fatalf("expected Bash allow in plan mode")
			}
			if !hasPolicy(policies, "Read", permissions.PermissionAllow) {
				t.Fatalf("expected Read allow in plan mode")
			}
		})

		t.Run("should override user permissions in auto mode", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			service.InitializeSync(&coreservices.InitializeToolServiceOverrides{
				Exclude: []string{"Write", "Edit", "Bash"},
				Mode:    "bypassPermissions",
			}, nil, nil)
			policies := service.GetPermissions().Policies
			// bypass 模式允许一切，但用户的 exclude 在绝对模式下存活（audit #16）。
			if len(policies) < 4 {
				t.Fatalf("expected at least 4 policies, got %d", len(policies))
			}
			wantFirst := []permissions.ToolPermissionPolicy{
				{Tool: "Write", Permission: permissions.PermissionExclude},
				{Tool: "Edit", Permission: permissions.PermissionExclude},
				{Tool: "Bash", Permission: permissions.PermissionExclude},
			}
			if !reflect.DeepEqual(policies[:3], wantFirst) {
				t.Fatalf("expected first three %+v, got %+v", wantFirst, policies[:3])
			}
			wantFourth := permissions.ToolPermissionPolicy{
				Tool: "*", Permission: permissions.PermissionAllow, AllowUnsafeCalls: true,
			}
			if !reflect.DeepEqual(policies[3], wantFourth) {
				t.Fatalf("expected fourth %+v, got %+v", wantFourth, policies[3])
			}
		})
	})

	t.Run("mode policy generation", func(t *testing.T) {
		t.Run("should generate policies in correct order (mode policies first)", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			state := service.InitializeSync(&coreservices.InitializeToolServiceOverrides{
				Mode:  "plan",
				Allow: []string{"customTool"},
			}, nil, nil)
			policies := state.Permissions.Policies
			if len(policies) == 0 {
				t.Fatalf("expected policies")
			}
			if !hasPolicy(policies, "*", permissions.PermissionAsk) {
				t.Fatalf("plan mode should leave wildcard at ask")
			}
		})
	})

	t.Run("getCurrentMode", func(t *testing.T) {
		t.Run("should return the current mode", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			service.InitializeSync(&coreservices.InitializeToolServiceOverrides{Mode: "plan"}, nil, nil)
			if service.GetCurrentMode() != "plan" {
				t.Fatalf("expected plan")
			}
			service.SwitchMode("bypassPermissions")
			if service.GetCurrentMode() != "bypassPermissions" {
				t.Fatalf("expected bypassPermissions")
			}
		})
	})

	t.Run("state consistency", func(t *testing.T) {
		t.Run("should maintain consistent state between getState and getCurrentMode", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			service.InitializeSync(&coreservices.InitializeToolServiceOverrides{Mode: "plan"}, nil, nil)
			state := service.GetState()
			if state.CurrentMode != service.GetCurrentMode() || state.CurrentMode != "plan" {
				t.Fatalf("state mode mismatch: %s vs %s", state.CurrentMode, service.GetCurrentMode())
			}
		})

		t.Run("should update state when switching modes", func(t *testing.T) {
			service := coreservices.NewToolPermissionService()
			service.InitializeSync(nil, nil, nil)
			initial := service.GetState()
			if initial.CurrentMode != "auto" {
				t.Fatalf("expected auto")
			}
			service.SwitchMode("plan")
			next := service.GetState()
			if next.CurrentMode != "plan" {
				t.Fatalf("expected plan, got %s", next.CurrentMode)
			}
			if reflect.DeepEqual(next, initial) {
				t.Fatalf("state should change")
			}
		})
	})
}
