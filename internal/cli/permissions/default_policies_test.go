// 默认策略表：只读工具默认允许，写工具与 Bash 需要确认，通配符兜底在最末。
// 来源：extensions/cli/src/permissions/defaultPolicies.test.ts
package permissions

import (
	"strings"
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
)

func findPolicy(policies []coreperm.ToolPermissionPolicy, tool string) *coreperm.ToolPermissionPolicy {
	for i := range policies {
		if policies[i].Tool == tool {
			return &policies[i]
		}
	}
	return nil
}

func TestDefaultPoliciesReadOnlyToolsAllowed(t *testing.T) {
	policies := coreperm.GetDefaultToolPolicies()
	for _, tool := range []string{"Read", "List", "Search", "Fetch", "Exit", "Diff", "Checklist"} {
		policy := findPolicy(policies, tool)
		if policy == nil {
			t.Fatalf("Policy should exist for %s", tool)
		}
		if policy.Permission != "allow" {
			t.Errorf("%s should be allowed, got %s", tool, policy.Permission)
		}
	}
}

func TestDefaultPoliciesNoPrefixWildcard(t *testing.T) {
	for _, policy := range coreperm.GetDefaultToolPolicies() {
		if strings.HasSuffix(policy.Tool, "*") && policy.Tool != "*" {
			t.Fatalf("unexpected prefix wildcard policy %q", policy.Tool)
		}
	}
}

func TestDefaultPoliciesWriteToolsAsk(t *testing.T) {
	policies := coreperm.GetDefaultToolPolicies()
	for _, tool := range []string{"Write", "Edit", "MultiEdit", "Bash"} {
		policy := findPolicy(policies, tool)
		if policy == nil {
			t.Fatalf("Policy should exist for %s", tool)
		}
		if policy.Permission != "ask" {
			t.Errorf("%s should require confirmation, got %s", tool, policy.Permission)
		}
	}
}

func TestDefaultPoliciesCatchAllAndOrder(t *testing.T) {
	policies := coreperm.GetDefaultToolPolicies()
	catchAll := findPolicy(policies, "*")
	if catchAll == nil || catchAll.Permission != "ask" {
		t.Fatalf("catch-all policy = %#v, want ask", catchAll)
	}
	last := policies[len(policies)-1]
	if last.Tool != "*" {
		t.Errorf("catch-all should be last, got %q at end", last.Tool)
	}
}

func TestDefaultPoliciesMultiEditExists(t *testing.T) {
	policy := findPolicy(coreperm.GetDefaultToolPolicies(), "MultiEdit")
	if policy == nil || policy.Permission != "ask" {
		t.Fatalf("MultiEdit policy = %#v, want ask", policy)
	}
}

func TestDefaultPoliciesNoHeadlessException(t *testing.T) {
	defaults := coreperm.GetDefaultToolPolicies()
	for _, tool := range []string{"Write", "Edit", "MultiEdit", "Bash", "*"} {
		policy := findPolicy(defaults, tool)
		if policy == nil {
			t.Fatalf("Policy should exist for %s", tool)
		}
		if policy.Permission != "ask" {
			t.Errorf("%s should require permission, got %s", tool, policy.Permission)
		}
	}
	read := findPolicy(defaults, "Read")
	if read == nil || read.Permission != "allow" {
		t.Errorf("Read policy = %#v, want allow", read)
	}
}

func TestWebSearchAllowedEverywhere(t *testing.T) {
	byName := func(policies []coreperm.ToolPermissionPolicy) coreperm.PermissionPolicy {
		if policy := findPolicy(policies, "WebSearch"); policy != nil {
			return policy.Permission
		}
		return ""
	}
	if got := byName(coreperm.GetDefaultToolPolicies()); got != "allow" {
		t.Errorf("default WebSearch = %q, want allow", got)
	}
	if got := byName(coreperm.AcceptEditsModePolicies); got != "allow" {
		t.Errorf("acceptEdits WebSearch = %q, want allow", got)
	}
	if got := byName(coreperm.PlanModePolicies); got != "allow" {
		t.Errorf("plan WebSearch = %q, want allow", got)
	}
	if got := byName(coreperm.DontAskModePolicies); got != "allow" {
		t.Errorf("dontAsk WebSearch = %q, want allow", got)
	}
}
