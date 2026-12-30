// 默认策略表与 dontAsk 模式策略表测试：只读 Bash 放行、写入命令询问、MCP/插件工具询问。
//
// 来源：extensions/cli/src/permissions/acceptEditsPolicies.test.ts
package permissions

import (
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
)

func TestDefaultBashRuleAndModePolicyTables(t *testing.T) {
	defaults := coreperm.ToolPermissions{Policies: coreperm.GetDefaultToolPolicies()}

	t.Run("lets read-only Bash run and asks for a writing command", func(t *testing.T) {
		allow := coreperm.CheckToolPermission(
			coreperm.ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "git status"}},
			defaults,
			coreperm.PermissionCheckContext{},
		)
		if allow.Permission != coreperm.PermissionAllow {
			t.Errorf("git status permission = %q, want allow", allow.Permission)
		}
		ask := coreperm.CheckToolPermission(
			coreperm.ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "git commit -m x"}},
			defaults,
			coreperm.PermissionCheckContext{},
		)
		if ask.Permission != coreperm.PermissionAsk {
			t.Errorf("git commit permission = %q, want ask", ask.Permission)
		}
	})

	t.Run("still asks for MCP and plugin tools", func(t *testing.T) {
		check := coreperm.CheckToolPermission(
			coreperm.ToolCallRequest{Name: "mcp__github__create", Arguments: map[string]any{}},
			defaults,
			coreperm.PermissionCheckContext{},
		)
		if check.Permission != coreperm.PermissionAsk {
			t.Errorf("mcp tool permission = %q, want ask", check.Permission)
		}
	})

	t.Run("turns every ask into an exclude in dontAsk", func(t *testing.T) {
		dontAsk := coreperm.ToolPermissions{Policies: coreperm.DontAskModePolicies}
		cases := []struct {
			tool string
			want coreperm.PermissionPolicy
		}{
			{"Write", coreperm.PermissionExclude},
			{"Bash", coreperm.PermissionExclude},
			{"unknown_tool", coreperm.PermissionExclude},
			{"Read", coreperm.PermissionAllow},
		}
		for _, tc := range cases {
			check := coreperm.CheckToolPermission(
				coreperm.ToolCallRequest{Name: tc.tool, Arguments: map[string]any{}},
				dontAsk,
				coreperm.PermissionCheckContext{},
			)
			if check.Permission != tc.want {
				t.Errorf("%s permission = %q, want %q", tc.tool, check.Permission, tc.want)
			}
		}
	})
}

func TestToolPermissionServiceInitializeSyncDontAsk(t *testing.T) {
	// shortcut: core/services.ToolPermissionService（batch 16.2）尚未落盘，服务层断言待该包落盘后补上。
	t.Skip("ToolPermissionService 尚未移植（batch 16.2）")
}
