// 工具策略覆盖：内置工具在 agent/plan 两种模式下都有策略，只写工具进不了 plan 模式。
// 来源：extensions/cli/src/permissions/toolPolicyCoverage.test.ts
//
// 移植说明：getAllAvailableTools/ServiceContainer 依赖 batch 11/16 尚未落盘；
// 这里保留静态注册表可验证的部分，动态可用工具清单的用例以 skip 标注。
package permissions

import (
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func policyForTool(policies []coreperm.ToolPermissionPolicy, tool string) *coreperm.ToolPermissionPolicy {
	for i := range policies {
		if policies[i].Tool == tool {
			return &policies[i]
		}
	}
	return nil
}

func builtInToolNames() []string {
	all := tools.AllBuiltInTools()
	names := make([]string, 0, len(all))
	for _, tool := range all {
		if tool != nil {
			names = append(names, tool.Name)
		}
	}
	return names
}

func TestToolPolicyCoverageEveryBuiltInHasPolicy(t *testing.T) {
	agent := coreperm.GetDefaultToolPolicies()
	plan := coreperm.PlanModePolicies
	names := builtInToolNames()
	if len(names) < 20 {
		t.Fatalf("built-in tools = %d, want >= 20", len(names))
	}
	uncoveredAgent := []string{}
	uncoveredPlan := []string{}
	for _, name := range names {
		if policyForTool(agent, name) == nil {
			uncoveredAgent = append(uncoveredAgent, name)
		}
		if policyForTool(plan, name) == nil {
			uncoveredPlan = append(uncoveredPlan, name)
		}
	}
	if len(uncoveredAgent) != 0 {
		t.Errorf("agent policies missing for %v", uncoveredAgent)
	}
	if len(uncoveredPlan) != 0 {
		t.Errorf("plan policies missing for %v", uncoveredPlan)
	}
}

func TestToolPolicyCoverageReadOnlyAllowedInBothModes(t *testing.T) {
	agent := coreperm.GetDefaultToolPolicies()
	plan := coreperm.PlanModePolicies
	readOnly := 0
	for _, tool := range tools.AllBuiltInTools() {
		if tool == nil || !tool.Readonly {
			continue
		}
		readOnly++
		agentPolicy := policyForTool(agent, tool.Name)
		if agentPolicy == nil || agentPolicy.Permission != "allow" {
			t.Errorf("agent %s = %#v, want allow", tool.Name, agentPolicy)
		}
		planPolicy := policyForTool(plan, tool.Name)
		if planPolicy == nil || planPolicy.Permission != "allow" {
			t.Errorf("plan %s = %#v, want allow", tool.Name, planPolicy)
		}
	}
	if readOnly <= 10 {
		t.Fatalf("readonly tools = %d, want > 10", readOnly)
	}
}

func TestToolPolicyCoverageWriteToolsExcludedInPlan(t *testing.T) {
	plan := coreperm.PlanModePolicies
	for _, name := range []string{"ApplyPatch", "Edit", "MultiEdit", "Write"} {
		policy := policyForTool(plan, name)
		if policy == nil {
			t.Fatalf("plan policy missing for %s", name)
		}
		if policy.Permission != "exclude" {
			t.Errorf("plan %s = %s, want exclude", name, policy.Permission)
		}
	}
}

func TestToolPolicyCoverageWritesScopedToWorkspace(t *testing.T) {
	agent := coreperm.GetDefaultToolPolicies()
	for _, name := range []string{"ApplyPatch", "Edit", "MultiEdit", "Write"} {
		policy := policyForTool(agent, name)
		if policy == nil || !policy.WorkspaceOnly {
			t.Errorf("agent %s workspaceOnly = false, want true", name)
		}
	}
}

func TestToolPolicyCoverageOfferedToolsHavePolicies(t *testing.T) {
	t.Skip("getAllAvailableTools 与 ServiceContainer（batch 11/16）尚未落盘；动态工具清单不可构造")
}

func TestToolPolicyCoverageConditionallyOfferedReasons(t *testing.T) {
	t.Skip("动态可用工具清单（batch 11/16）尚未落盘")
}
