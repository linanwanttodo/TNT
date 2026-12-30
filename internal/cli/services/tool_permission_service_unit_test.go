// ToolPermissionService 单元测试：同步初始化、状态一致性与整表替换。
// 来源：extensions/cli/src/services/ToolPermissionService.unit.test.ts
package services

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func findPolicy(policies []permissions.ToolPermissionPolicy, tool string) *permissions.ToolPermissionPolicy {
	for index := range policies {
		if policies[index].Tool == tool {
			return &policies[index]
		}
	}
	return nil
}

func hasPolicy(policies []permissions.ToolPermissionPolicy, tool string, permission permissions.PermissionPolicy) bool {
	for _, policy := range policies {
		if policy.Tool == tool && policy.Permission == permission {
			return true
		}
	}
	return false
}

func TestToolPermissionServiceUnit(t *testing.T) {
	t.Run("synchronous initialization should initialize with runtime overrides", func(t *testing.T) {
		service := coreservices.NewToolPermissionService()
		state := service.InitializeSync(&coreservices.InitializeToolServiceOverrides{
			Allow:   []string{"TestTool1"},
			Ask:     []string{"TestTool2"},
			Exclude: []string{"TestTool3"},
		}, nil, nil)

		if len(state.Permissions.Policies) == 0 {
			t.Fatalf("expected policies")
		}
		toolNames := make([]string, 0, len(state.Permissions.Policies))
		for _, policy := range state.Permissions.Policies {
			toolNames = append(toolNames, policy.Tool)
		}
		for _, name := range []string{"TestTool3", "TestTool2", "TestTool1"} {
			found := false
			for _, tool := range toolNames {
				if tool == name {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected %s in policies, got %v", name, toolNames)
			}
		}
	})

	t.Run("should handle empty overrides", func(t *testing.T) {
		service := coreservices.NewToolPermissionService()
		state := service.InitializeSync(&coreservices.InitializeToolServiceOverrides{
			Allow:   []string{},
			Ask:     []string{},
			Exclude: []string{},
		}, nil, nil)
		if len(state.Permissions.Policies) == 0 {
			t.Fatalf("expected policies")
		}
	})

	t.Run("should return consistent state", func(t *testing.T) {
		service := coreservices.NewToolPermissionService()
		service.InitializeSync(&coreservices.InitializeToolServiceOverrides{Allow: []string{"TestTool"}}, nil, nil)

		state := service.GetState()
		first := service.GetPermissions()
		if !reflect.DeepEqual(state.Permissions, first) {
			t.Fatalf("state permissions differ from getPermissions")
		}
		second := service.GetPermissions()
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("permissions calls differ")
		}
	})

	t.Run("should replace all policies", func(t *testing.T) {
		service := coreservices.NewToolPermissionService()
		service.InitializeSync(nil, nil, nil)

		newPolicies := []permissions.ToolPermissionPolicy{
			{Tool: "NewTool1", Permission: permissions.PermissionAllow},
			{Tool: "NewTool2", Permission: permissions.PermissionAsk},
		}
		service.UpdatePermissions(newPolicies)
		state := service.GetState()
		if !reflect.DeepEqual(state.Permissions.Policies, newPolicies) {
			t.Fatalf("expected %+v, got %+v", newPolicies, state.Permissions.Policies)
		}
		if len(state.Permissions.Policies) != 2 {
			t.Fatalf("expected 2 policies, got %d", len(state.Permissions.Policies))
		}
	})
}
