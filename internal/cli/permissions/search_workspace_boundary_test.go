// Search 只读工具的目标路径越出工作区时，allow 规则升级为 ask；旁路表不受影响。
// 来源：extensions/cli/src/permissions/searchWorkspaceBoundary.test.ts
package permissions

import (
	"os"
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
)

func searchPermission(t *testing.T, args map[string]any, policies []coreperm.ToolPermissionPolicy) coreperm.PermissionCheckResult {
	t.Helper()
	return CheckToolPermission(
		coreperm.ToolCallRequest{Name: "Search", Arguments: args},
		coreperm.ToolPermissions{Policies: policies},
	)
}

func TestSearchStaysInsideWorkspaceAllowRule(t *testing.T) {
	t.Skip("Search 工具的策略钩子由内置工具注册表（batch 11）注册；注册表落盘前 CliPermissionCheckContext 无目录可查")
	outside := os.TempDir()

	result := searchPermission(t, map[string]any{"pattern": "x", "path": "src"}, coreperm.GetDefaultToolPolicies())
	if result.Permission != "allow" {
		t.Errorf("inside workspace = %q, want allow", result.Permission)
	}

	result = searchPermission(t, map[string]any{"pattern": "x", "path": outside}, coreperm.GetDefaultToolPolicies())
	if result.Permission != "ask" {
		t.Errorf("outside workspace = %q, want ask", result.Permission)
	}
	if result.Reason != coreperm.ToolNarrowedAllowNotice {
		t.Errorf("reason = %q, want ToolNarrowedAllowNotice", result.Reason)
	}

	result = searchPermission(t, map[string]any{"pattern": "x", "path": "../.."}, coreperm.GetDefaultToolPolicies())
	if result.Permission != "ask" {
		t.Errorf("path ../.. = %q, want ask", result.Permission)
	}

	result = searchPermission(t, map[string]any{"pattern": "x"}, coreperm.GetDefaultToolPolicies())
	if result.Permission != "allow" {
		t.Errorf("no path = %q, want allow", result.Permission)
	}

	if got := searchPermission(t, map[string]any{"pattern": "x", "path": outside}, coreperm.PlanModePolicies).Permission; got != "ask" {
		t.Errorf("plan outside = %q, want ask", got)
	}
	if got := searchPermission(t, map[string]any{"pattern": "x", "path": "src"}, coreperm.PlanModePolicies).Permission; got != "allow" {
		t.Errorf("plan inside = %q, want allow", got)
	}

	if got := searchPermission(t, map[string]any{"pattern": "x", "path": outside}, coreperm.AcceptEditsModePolicies).Permission; got != "ask" {
		t.Errorf("acceptEdits outside = %q, want ask", got)
	}
	if got := searchPermission(t, map[string]any{"pattern": "x", "path": "src"}, coreperm.AcceptEditsModePolicies).Permission; got != "allow" {
		t.Errorf("acceptEdits inside = %q, want allow", got)
	}

	if got := searchPermission(t, map[string]any{"pattern": "x", "path": outside}, coreperm.BypassPermissionsPolicies).Permission; got != "allow" {
		t.Errorf("bypass outside = %q, want allow", got)
	}

	readResult := CheckToolPermission(
		coreperm.ToolCallRequest{Name: "Read", Arguments: map[string]any{"filepath": outside + "/x.ts"}},
		coreperm.ToolPermissions{Policies: coreperm.GetDefaultToolPolicies()},
	)
	if readResult.Permission != "allow" {
		t.Errorf("Read outside = %q, want allow", readResult.Permission)
	}
}
