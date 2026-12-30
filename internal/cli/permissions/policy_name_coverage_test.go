// 策略名单覆盖：权限策略约束的每个工具名都必须在工具注册表里（除显式债务）。
// 来源：extensions/cli/src/permissions/policyNameCoverage.test.ts
package permissions

import (
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// SWEEP_BLIND 是已知受约束但不在注册表里的名字（当前为空）。
var policySweepBlind = map[string]struct{}{}

func governedPolicyNames() map[string]struct{} {
	names := map[string]struct{}{}
	for _, policies := range [][]coreperm.ToolPermissionPolicy{
		coreperm.GetDefaultToolPolicies(),
		coreperm.PlanModePolicies,
		coreperm.BypassPermissionsPolicies,
	} {
		for _, policy := range policies {
			if policy.Tool != "*" {
				names[policy.Tool] = struct{}{}
			}
		}
	}
	return names
}

func TestPolicyNameCoverageSweepsEveryGovernedName(t *testing.T) {
	governed := governedPolicyNames()
	swept := map[string]struct{}{}
	for _, tool := range tools.AllBuiltInTools() {
		if tool != nil {
			swept[tool.Name] = struct{}{}
		}
	}
	if len(governed) <= 20 {
		t.Fatalf("governed names = %d, want > 20", len(governed))
	}
	if len(swept) <= 20 {
		t.Fatalf("swept names = %d, want > 20", len(swept))
	}
	blind := []string{}
	for name := range governed {
		if _, ok := swept[name]; ok {
			continue
		}
		if _, ignored := policySweepBlind[name]; ignored {
			continue
		}
		blind = append(blind, name)
	}
	if len(blind) != 0 {
		t.Fatalf("governed names outside the sweep: %v", blind)
	}
	for name := range policySweepBlind {
		if _, ok := governed[name]; !ok {
			t.Errorf("debt entry %q is no longer governed", name)
		}
		if _, ok := swept[name]; ok {
			t.Errorf("debt entry %q is inside the sweep now", name)
		}
	}
}
