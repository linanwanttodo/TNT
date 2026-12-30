// ToolPermissionService 端到端：初始化到使用、动态更新、状态一致与并发读取。
// 来源：extensions/cli/src/services/ToolPermissionService.integration.test.ts
package services

import (
	"reflect"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestToolPermissionServiceIntegration(t *testing.T) {
	defaultPolicies := permissions.GetDefaultToolPolicies()

	t.Run("should handle complete flow from initialization to usage", func(t *testing.T) {
		service := coreservices.NewToolPermissionService()
		state, err := service.Initialize(&coreservices.InitializeToolServiceOverrides{
			Allow:   []string{"dangerous_tool"},
			Ask:     []string{"sensitive_tool"},
			Exclude: []string{"forbidden_tool", "write_*"},
		}, nil, nil)
		if err != nil {
			t.Fatalf("initialize failed: %v", err)
		}
		policies := state.Permissions.Policies

		if !hasPolicy(policies, "forbidden_tool", permissions.PermissionExclude) {
			t.Fatalf("expected forbidden_tool exclude")
		}
		if !hasPolicy(policies, "write_*", permissions.PermissionExclude) {
			t.Fatalf("expected write_* exclude")
		}
		if !hasPolicy(policies, "sensitive_tool", permissions.PermissionAsk) {
			t.Fatalf("expected sensitive_tool ask")
		}
		if !hasPolicy(policies, "dangerous_tool", permissions.PermissionAllow) {
			t.Fatalf("expected dangerous_tool allow")
		}
		for _, defaultPolicy := range defaultPolicies {
			if !hasPolicy(policies, defaultPolicy.Tool, defaultPolicy.Permission) {
				t.Fatalf("default policy missing: %+v", defaultPolicy)
			}
		}
	})

	t.Run("should allow dynamic updates after initialization", func(t *testing.T) {
		service := coreservices.NewToolPermissionService()
		if _, err := service.Initialize(nil, nil, nil); err != nil {
			t.Fatalf("initialize failed: %v", err)
		}
		permissionsState := service.GetPermissions()
		for _, defaultPolicy := range defaultPolicies {
			if !hasPolicy(permissionsState.Policies, defaultPolicy.Tool, defaultPolicy.Permission) {
				t.Fatalf("default policy missing: %+v", defaultPolicy)
			}
		}

		newPolicies := []permissions.ToolPermissionPolicy{
			{Tool: "*", Permission: permissions.PermissionAsk},
		}
		service.UpdatePermissions(newPolicies)
		permissionsState = service.GetPermissions()
		if !reflect.DeepEqual(permissionsState.Policies, newPolicies) {
			t.Fatalf("expected %+v, got %+v", newPolicies, permissionsState.Policies)
		}
		if len(permissionsState.Policies) != 1 {
			t.Fatalf("expected 1 policy, got %d", len(permissionsState.Policies))
		}
	})

	t.Run("should maintain state consistency", func(t *testing.T) {
		service := coreservices.NewToolPermissionService()
		if _, err := service.Initialize(&coreservices.InitializeToolServiceOverrides{
			Exclude: []string{"test_tool"},
		}, nil, nil); err != nil {
			t.Fatalf("initialize failed: %v", err)
		}
		state := service.GetState()
		perms := service.GetPermissions()
		if !reflect.DeepEqual(state.Permissions, perms) {
			t.Fatalf("state and permissions differ")
		}
		if len(state.Permissions.Policies) == 0 {
			t.Fatalf("expected policies")
		}
		first := state.Permissions.Policies[0]
		if first.Tool != "test_tool" || first.Permission != permissions.PermissionExclude {
			t.Fatalf("unexpected first policy: %+v", first)
		}
	})

	t.Run("should handle concurrent access correctly", func(t *testing.T) {
		service := coreservices.NewToolPermissionService()
		if _, err := service.Initialize(&coreservices.InitializeToolServiceOverrides{
			Allow: []string{"tool1"},
		}, nil, nil); err != nil {
			t.Fatalf("initialize failed: %v", err)
		}

		results := make([]permissions.ToolPermissions, 10)
		var wg sync.WaitGroup
		for i := range results {
			wg.Add(1)
			go func(index int) {
				defer wg.Done()
				results[index] = service.GetPermissions()
			}(i)
		}
		wg.Wait()

		for _, result := range results {
			if !reflect.DeepEqual(result, results[0]) {
				t.Fatalf("concurrent results differ")
			}
		}
	})
}
