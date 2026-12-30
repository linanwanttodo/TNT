// Headless 权限集成：优先级解析与默认策略下只读允许、写入/未知工具 ask。
// 来源：extensions/cli/src/permissions/headlessPermissions.integration.test.ts
package permissions

import (
	"reflect"
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
)

func permissionOf(t *testing.T, name string, args map[string]any, policies []coreperm.ToolPermissionPolicy) coreperm.PermissionPolicy {
	t.Helper()
	result := CheckToolPermission(
		coreperm.ToolCallRequest{Name: name, Arguments: args},
		coreperm.ToolPermissions{Policies: policies},
	)
	return result.Permission
}

func TestHeadlessPrecedenceUsesDefaults(t *testing.T) {
	policies := ResolvePermissionPrecedence(PermissionSources{
		UseDefaults:      boolPtr(true),
		PersonalSettings: boolPtr(false),
	})
	if !reflect.DeepEqual(policies, coreperm.GetDefaultToolPolicies()) {
		t.Fatal("policies should equal default tool policies")
	}
}

func TestHeadlessPrecedenceCliOverridesSupersedeDefaults(t *testing.T) {
	policies := ResolvePermissionPrecedence(PermissionSources{
		CommandLineFlags: &coreperm.PermissionRuleLists{Exclude: []string{"dangerous_tool"}},
		UseDefaults:      boolPtr(true),
		PersonalSettings: boolPtr(false),
	})
	if !reflect.DeepEqual(policies[0], coreperm.ToolPermissionPolicy{Tool: "dangerous_tool", Permission: "exclude"}) {
		t.Fatalf("policies[0] = %#v", policies[0])
	}
	if !reflect.DeepEqual(policies[1:], coreperm.GetDefaultToolPolicies()) {
		t.Fatal("default policies should follow")
	}
}

func TestHeadlessDefaultPermissionRules(t *testing.T) {
	defaults := coreperm.GetDefaultToolPolicies()
	for _, tool := range []string{"Read", "List", "Search"} {
		if got := permissionOf(t, tool, map[string]any{}, defaults); got != "allow" {
			t.Errorf("%s permission = %q, want allow", tool, got)
		}
	}
	for _, tool := range []string{"Write", "Bash", "unknown_tool"} {
		if got := permissionOf(t, tool, map[string]any{}, defaults); got != "ask" {
			t.Errorf("%s permission = %q, want ask", tool, got)
		}
	}
}

func TestHeadlessRespectsCliOverrides(t *testing.T) {
	policies := append([]coreperm.ToolPermissionPolicy{
		{Tool: "dangerous_tool", Permission: "exclude"},
	}, coreperm.GetDefaultToolPolicies()...)

	if got := permissionOf(t, "dangerous_tool", map[string]any{}, policies); got != "exclude" {
		t.Errorf("dangerous_tool = %q, want exclude", got)
	}
	if got := permissionOf(t, "Read", map[string]any{}, policies); got != "allow" {
		t.Errorf("Read = %q, want allow", got)
	}
	if got := permissionOf(t, "Write", map[string]any{}, policies); got != "ask" {
		t.Errorf("Write = %q, want ask", got)
	}
}

func TestHeadlessTypicalWorkflowWithOverrides(t *testing.T) {
	policies := ResolvePermissionPrecedence(PermissionSources{
		CommandLineFlags: &coreperm.PermissionRuleLists{
			Exclude: []string{"rm", "sudo"},
			Allow:   []string{"Write", "Bash"},
		},
		UseDefaults:      boolPtr(true),
		PersonalSettings: boolPtr(false),
	})

	cases := []struct {
		tool string
		want coreperm.PermissionPolicy
	}{
		{"rm", "exclude"},
		{"sudo", "exclude"},
		{"Write", "allow"},
		{"Bash", "allow"},
		{"Read", "allow"},
		{"unknown_tool", "ask"},
	}
	for _, tc := range cases {
		if got := permissionOf(t, tc.tool, map[string]any{}, policies); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.tool, got, tc.want)
		}
	}
}

func TestHeadlessWildcardAllowOverride(t *testing.T) {
	policies := ResolvePermissionPrecedence(PermissionSources{
		CommandLineFlags: &coreperm.PermissionRuleLists{Allow: []string{"*"}},
		UseDefaults:      boolPtr(true),
		PersonalSettings: boolPtr(false),
	})
	for _, tool := range []string{"Write", "Bash", "unknown_tool"} {
		if got := permissionOf(t, tool, map[string]any{}, policies); got != "allow" {
			t.Errorf("%s = %q, want allow", tool, got)
		}
	}
}
