// permissions.yaml 规则转换与规则解析：顺序、通配符、参数键与错误文案。
// 来源：extensions/cli/src/permissions/permissionsYamlLoader.test.ts
package permissions

import (
	"reflect"
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
)

func policiesOf(t *testing.T, got []coreperm.ToolPermissionPolicy, want []coreperm.ToolPermissionPolicy) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("policies = %#v, want %#v", got, want)
	}
}

func TestYAMLConfigToPoliciesOrder(t *testing.T) {
	got := YAMLConfigToPolicies(PermissionsYamlConfig{
		Allow:   []string{"Read", "List"},
		Ask:     []string{"Write"},
		Exclude: []string{"Bash"},
	})
	want := []coreperm.ToolPermissionPolicy{
		{Tool: "Bash", Permission: "exclude"},
		{Tool: "Write", Permission: "ask"},
		{Tool: "Read", Permission: "allow"},
		{Tool: "List", Permission: "allow"},
	}
	policiesOf(t, got, want)
}

func TestYAMLConfigToPoliciesKeepsExactNames(t *testing.T) {
	got := YAMLConfigToPolicies(PermissionsYamlConfig{Allow: []string{"read", "READ", "Read"}})
	want := []coreperm.ToolPermissionPolicy{
		{Tool: "read", Permission: "allow"},
		{Tool: "READ", Permission: "allow"},
		{Tool: "Read", Permission: "allow"},
	}
	policiesOf(t, got, want)
}

func TestYAMLConfigToPoliciesEmptyAndMissing(t *testing.T) {
	policiesOf(t, YAMLConfigToPolicies(PermissionsYamlConfig{}), []coreperm.ToolPermissionPolicy{})
	policiesOf(t, YAMLConfigToPolicies(PermissionsYamlConfig{Allow: []string{"Read"}}),
		[]coreperm.ToolPermissionPolicy{{Tool: "Read", Permission: "allow"}})
}

func TestYAMLConfigToPoliciesWildcardsAndAllTypes(t *testing.T) {
	got := YAMLConfigToPolicies(PermissionsYamlConfig{
		Allow:   []string{"external_*"},
		Exclude: []string{"*"},
	})
	policiesOf(t, got, []coreperm.ToolPermissionPolicy{
		{Tool: "*", Permission: "exclude"},
		{Tool: "external_*", Permission: "allow"},
	})

	all := YAMLConfigToPolicies(PermissionsYamlConfig{
		Allow:   []string{"Read", "List"},
		Ask:     []string{"Write", "Terminal"},
		Exclude: []string{"Fetch", "Exit"},
	})
	policiesOf(t, all, []coreperm.ToolPermissionPolicy{
		{Tool: "Fetch", Permission: "exclude"},
		{Tool: "Exit", Permission: "exclude"},
		{Tool: "Write", Permission: "ask"},
		{Tool: "Terminal", Permission: "ask"},
		{Tool: "Read", Permission: "allow"},
		{Tool: "List", Permission: "allow"},
	})
}

func TestParseToolPatternBasic(t *testing.T) {
	policy, err := ParseToolPattern("Write", "allow")
	if err != nil {
		t.Fatalf("parse Write: %v", err)
	}
	if !reflect.DeepEqual(policy, coreperm.ToolPermissionPolicy{Tool: "Write", Permission: "allow"}) {
		t.Errorf("policy = %#v", policy)
	}

	policy, err = ParseToolPattern("Write(**/*.ts)", "exclude")
	if err != nil {
		t.Fatalf("parse Write(**/*.ts): %v", err)
	}
	want := coreperm.ToolPermissionPolicy{
		Tool: "Write", Permission: "exclude",
		ArgumentMatches: map[string]any{"filepath": "**/*.ts"},
	}
	if !reflect.DeepEqual(policy, want) {
		t.Errorf("policy = %#v, want %#v", policy, want)
	}

	policy, err = ParseToolPattern("Bash(npm install)", "ask")
	if err != nil {
		t.Fatalf("parse Bash(npm install): %v", err)
	}
	if !reflect.DeepEqual(policy, coreperm.ToolPermissionPolicy{Tool: "Bash(npm install)", Permission: "ask"}) {
		t.Errorf("policy = %#v", policy)
	}
}

func TestParseToolPatternArgumentKeys(t *testing.T) {
	cases := []struct {
		pattern string
		want    coreperm.ToolPermissionPolicy
	}{
		{"Read(src/**/*.js)", coreperm.ToolPermissionPolicy{Tool: "Read", Permission: "allow", ArgumentMatches: map[string]any{"filepath": "src/**/*.js"}}},
		{"List(/home/user)", coreperm.ToolPermissionPolicy{Tool: "List", Permission: "allow", ArgumentMatches: map[string]any{"dirpath": "/home/user"}}},
		{"Search(TODO)", coreperm.ToolPermissionPolicy{Tool: "Search", Permission: "allow", ArgumentMatches: map[string]any{"pattern": "TODO"}}},
		{"Fetch(https://api.example.com)", coreperm.ToolPermissionPolicy{Tool: "Fetch", Permission: "allow", ArgumentMatches: map[string]any{"url": "https://api.example.com"}}},
		{"CustomTool(some-pattern)", coreperm.ToolPermissionPolicy{Tool: "CustomTool", Permission: "allow", ArgumentMatches: map[string]any{"pattern": "some-pattern"}}},
		{"write(**/*.ts)", coreperm.ToolPermissionPolicy{Tool: "write", Permission: "allow", ArgumentMatches: map[string]any{"pattern": "**/*.ts"}}},
	}
	for _, tc := range cases {
		got, err := ParseToolPattern(tc.pattern, "allow")
		if err != nil {
			t.Errorf("parse %q: %v", tc.pattern, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("parse %q = %#v, want %#v", tc.pattern, got, tc.want)
		}
	}
}

func TestParseToolPatternEmptyArgumentsAndWhitespace(t *testing.T) {
	policy, err := ParseToolPattern("Write()", "allow")
	if err != nil {
		t.Fatalf("parse Write(): %v", err)
	}
	if !reflect.DeepEqual(policy, coreperm.ToolPermissionPolicy{Tool: "Write", Permission: "allow"}) {
		t.Errorf("policy = %#v", policy)
	}

	policy, err = ParseToolPattern("Bash( npm run test )", "ask")
	if err != nil {
		t.Fatalf("parse Bash( npm run test ): %v", err)
	}
	if !reflect.DeepEqual(policy, coreperm.ToolPermissionPolicy{Tool: "Bash(npm run test)", Permission: "ask"}) {
		t.Errorf("policy = %#v", policy)
	}
}

func TestParseToolPatternKeepsSubshellIntact(t *testing.T) {
	command := "cd /repo && (git log -1 --format='%H %s' 2>&1; git status --porcelain | head -20)"
	policy, err := ParseToolPattern("Bash("+command+")", "allow")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !reflect.DeepEqual(policy, coreperm.ToolPermissionPolicy{Tool: "Bash(" + command + ")", Permission: "allow"}) {
		t.Errorf("policy = %#v", policy)
	}
}

func TestYAMLConfigToPoliciesSkipsBadRule(t *testing.T) {
	got := YAMLConfigToPolicies(PermissionsYamlConfig{Allow: []string{"Read", "Write(unclosed", "List"}})
	policiesOf(t, got, []coreperm.ToolPermissionPolicy{
		{Tool: "Read", Permission: "allow"},
		{Tool: "List", Permission: "allow"},
	})
}

func TestParseToolPatternInvalidPatternThrows(t *testing.T) {
	_, err := ParseToolPattern("Write(unclosed", "allow")
	if err == nil || err.Error() != "Invalid tool pattern: Write(unclosed" {
		t.Fatalf("err = %v, want Invalid tool pattern: Write(unclosed", err)
	}
}
