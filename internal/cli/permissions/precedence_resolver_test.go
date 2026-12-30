// 权限优先级拼装：命令行 > agent 策略 > settings 规则 > 默认策略，层内保持顺序。
// 来源：extensions/cli/src/permissions/precedenceResolver.test.ts
package permissions

import (
	"reflect"
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
)

func boolPtr(v bool) *bool { return &v }

func TestResolvePermissionPrecedenceDefaults(t *testing.T) {
	defaults := coreperm.GetDefaultToolPolicies()
	policies := ResolvePermissionPrecedence(PermissionSources{
		UseDefaults:      boolPtr(true),
		PersonalSettings: boolPtr(false),
	})
	if !reflect.DeepEqual(policies, defaults) {
		t.Fatalf("policies = %#v, want defaults", policies)
	}
}

func TestResolvePermissionPrecedenceCommandLineFlagsFirst(t *testing.T) {
	policies := ResolvePermissionPrecedence(PermissionSources{
		CommandLineFlags: &coreperm.PermissionRuleLists{
			Exclude: []string{"Read"},
			Allow:   []string{"Write"},
		},
		PersonalSettings: boolPtr(false),
		UseDefaults:      boolPtr(true),
	})
	if len(policies) < 2 {
		t.Fatalf("policies = %#v", policies)
	}
	if !reflect.DeepEqual(policies[0], coreperm.ToolPermissionPolicy{Tool: "Read", Permission: "exclude"}) {
		t.Errorf("policies[0] = %#v", policies[0])
	}
	if !reflect.DeepEqual(policies[1], coreperm.ToolPermissionPolicy{Tool: "Write", Permission: "allow"}) {
		t.Errorf("policies[1] = %#v", policies[1])
	}
}

func TestResolvePermissionPrecedenceWildcardAndExactNames(t *testing.T) {
	wildcards := ResolvePermissionPrecedence(PermissionSources{
		CommandLineFlags: &coreperm.PermissionRuleLists{
			Allow:   []string{"external_*"},
			Exclude: []string{"*"},
		},
		UseDefaults:      boolPtr(false),
		PersonalSettings: boolPtr(false),
	})
	wantWildcards := []coreperm.ToolPermissionPolicy{
		{Tool: "*", Permission: "exclude"},
		{Tool: "external_*", Permission: "allow"},
	}
	if !reflect.DeepEqual(wildcards, wantWildcards) {
		t.Errorf("wildcards = %#v, want %#v", wildcards, wantWildcards)
	}

	exact := ResolvePermissionPrecedence(PermissionSources{
		CommandLineFlags: &coreperm.PermissionRuleLists{
			Allow: []string{"Read", "write", "BASH"},
		},
		UseDefaults:      boolPtr(false),
		PersonalSettings: boolPtr(false),
	})
	wantExact := []coreperm.ToolPermissionPolicy{
		{Tool: "Read", Permission: "allow"},
		{Tool: "write", Permission: "allow"},
		{Tool: "BASH", Permission: "allow"},
	}
	if !reflect.DeepEqual(exact, wantExact) {
		t.Errorf("exact = %#v, want %#v", exact, wantExact)
	}
}

func TestResolvePermissionPrecedenceEmptyFlagsAndOrdering(t *testing.T) {
	defaults := coreperm.GetDefaultToolPolicies()
	empty := ResolvePermissionPrecedence(PermissionSources{
		CommandLineFlags: &coreperm.PermissionRuleLists{},
		UseDefaults:      boolPtr(true),
		PersonalSettings: boolPtr(false),
	})
	if !reflect.DeepEqual(empty, defaults) {
		t.Fatalf("empty flags should keep defaults")
	}

	ordered := ResolvePermissionPrecedence(PermissionSources{
		CommandLineFlags: &coreperm.PermissionRuleLists{
			Exclude: []string{"Write", "Bash"},
			Ask:     []string{"List", "Search"},
			Allow:   []string{"Read", "Fetch"},
		},
		UseDefaults:      boolPtr(false),
		PersonalSettings: boolPtr(false),
	})
	want := []coreperm.ToolPermissionPolicy{
		{Tool: "Write", Permission: "exclude"},
		{Tool: "Bash", Permission: "exclude"},
		{Tool: "List", Permission: "ask"},
		{Tool: "Search", Permission: "ask"},
		{Tool: "Read", Permission: "allow"},
		{Tool: "Fetch", Permission: "allow"},
	}
	if !reflect.DeepEqual(ordered, want) {
		t.Errorf("ordered = %#v, want %#v", ordered, want)
	}
}

func TestResolvePermissionPrecedenceCliOverridesDefaults(t *testing.T) {
	policies := ResolvePermissionPrecedence(PermissionSources{
		CommandLineFlags: &coreperm.PermissionRuleLists{Exclude: []string{"Write"}},
		UseDefaults:      boolPtr(true),
		PersonalSettings: boolPtr(false),
	})
	defaults := coreperm.GetDefaultToolPolicies()
	if len(policies) != len(defaults)+1 {
		t.Fatalf("len(policies) = %d, want %d", len(policies), len(defaults)+1)
	}
	if !reflect.DeepEqual(policies[0], coreperm.ToolPermissionPolicy{Tool: "Write", Permission: "exclude"}) {
		t.Errorf("policies[0] = %#v", policies[0])
	}
	if !reflect.DeepEqual(policies[1:], defaults) {
		t.Errorf("policies[1:] should equal defaults")
	}
}
