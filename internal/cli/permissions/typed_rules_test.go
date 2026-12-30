// CLI 类型化权限规则（command:/path:/domain:）的 parity 测试。
// 来源：extensions/cli/src/permissions/typedRules.test.ts
package permissions

import (
	"testing"

	corepermissions "github.com/linanwanttodo/TNT/internal/core/permissions"
)

func mustParseRule(t *testing.T, pattern string, permission corepermissions.PermissionPolicy) corepermissions.ToolPermissionPolicy {
	t.Helper()
	policy, err := ParseToolPattern(pattern, permission)
	if err != nil {
		t.Fatalf("ParseToolPattern(%q) 失败：%v", pattern, err)
	}
	return policy
}

func permissionFor(t *testing.T, rules []string, call corepermissions.ToolCallRequest) corepermissions.PermissionPolicy {
	t.Helper()
	policies := make([]corepermissions.ToolPermissionPolicy, 0, len(rules))
	for _, rule := range rules {
		policies = append(policies, mustParseRule(t, rule, corepermissions.PermissionAllow))
	}
	return corepermissions.CheckToolPermissionCLI(call, corepermissions.ToolPermissions{Policies: policies}).Permission
}

func TestCLITypedPermissionRulesParseThroughSharedLoader(t *testing.T) {
	cases := []struct {
		pattern string
		subject string
		glob    string
	}{
		{"command:git *", "command", "git *"},
		{"path:src/**", "path", "src/**"},
		{"domain:*.example.com", "domain", "*.example.com"},
	}
	for _, tc := range cases {
		policy := mustParseRule(t, tc.pattern, corepermissions.PermissionAllow)
		if policy.Tool != "*" || policy.Subject != tc.subject || policy.SubjectPattern != tc.glob {
			t.Errorf("ParseToolPattern(%q) = %+v, 期望 tool=* subject=%s subjectPattern=%s", tc.pattern, policy, tc.subject, tc.glob)
		}
	}
}

func TestCLITypedPermissionRulesMatchThroughChecker(t *testing.T) {
	cases := []struct {
		name  string
		rules []string
		call  corepermissions.ToolCallRequest
		want  corepermissions.PermissionPolicy
	}{
		{
			name:  "command rule allows matching command",
			rules: []string{"command:git *"},
			call:  corepermissions.ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "git status"}},
			want:  corepermissions.PermissionAllow,
		},
		{
			name:  "command rule refuses chained command",
			rules: []string{"command:git *"},
			call:  corepermissions.ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "git status && rm -rf /"}},
			// TS 只断言 "not allow"；注册内置目录后终端安全分类把 rm -rf / 判为 disabled。
			want: corepermissions.PermissionExclude,
		},
		{
			name:  "path rule allows matching path",
			rules: []string{"path:src/**"},
			call:  corepermissions.ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "src/new.ts"}},
			want:  corepermissions.PermissionAllow,
		},
		{
			name:  "path rule asks for other path",
			rules: []string{"path:src/**"},
			call:  corepermissions.ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "docs/readme.md"}},
			want:  corepermissions.PermissionAsk,
		},
		{
			name:  "domain rule allows matching host",
			rules: []string{"domain:*.example.com"},
			call:  corepermissions.ToolCallRequest{Name: "Fetch", Arguments: map[string]any{"url": "https://api.example.com/v1"}},
			want:  corepermissions.PermissionAllow,
		},
		{
			name:  "domain rule asks for other host",
			rules: []string{"domain:*.example.com"},
			call:  corepermissions.ToolCallRequest{Name: "Fetch", Arguments: map[string]any{"url": "https://evil.test/v1"}},
			want:  corepermissions.PermissionAsk,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := permissionFor(t, tc.rules, tc.call); got != tc.want {
				t.Errorf("permission = %q, 期望 %q", got, tc.want)
			}
		})
	}
}

func TestCLITypedPermissionRulesRunDynamicPolicyEvaluation(t *testing.T) {
	pluginTool := &corepermissions.PermissionToolInfo{
		EvaluateToolCallPolicy: func(base corepermissions.ToolPolicyVerdict, args map[string]any) corepermissions.ToolPolicyVerdict {
			return corepermissions.ToolPolicyDisabled
		},
	}
	result := corepermissions.CheckToolPermissionCLI(
		corepermissions.ToolCallRequest{
			Name:      "mcp__srv__act",
			Arguments: map[string]any{},
			Tool:      pluginTool,
		},
		corepermissions.ToolPermissions{Policies: []corepermissions.ToolPermissionPolicy{
			{Tool: "*", Permission: corepermissions.PermissionAllow},
		}},
	)
	if result.Permission != corepermissions.PermissionExclude {
		t.Fatalf("permission = %q, 期望 exclude", result.Permission)
	}
}
