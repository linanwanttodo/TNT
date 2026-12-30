// 类型化权限规则（command:/path:/domain:）测试。
//
// 来源：core/permissions/typedRules.vitest.ts
package permissions

import (
	"reflect"
	"testing"
)

func typedPermissionFor(rules []string, call ToolCallRequest, permissions *ToolPermissions) string {
	table := ToolPermissions{}
	if permissions != nil {
		table = *permissions
	} else {
		policies := make([]ToolPermissionPolicy, 0, len(rules))
		for _, rule := range rules {
			parsed, err := ParseToolPattern(rule, PermissionAllow)
			if err != nil {
				panic(err)
			}
			policies = append(policies, parsed)
		}
		table = ToolPermissions{Policies: policies}
	}
	return string(CheckToolPermission(call, table, PermissionCheckContext{}).Permission)
}

func boolPtr(value bool) *bool { return &value }

func TestTypedRulesParseSubjectsAndToolForm(t *testing.T) {
	parsed, err := ParseToolPattern("command:git *", PermissionAllow)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Tool != "*" || parsed.Subject != "command" || parsed.SubjectPattern != "git *" {
		t.Fatalf("unexpected command rule: %+v", parsed)
	}
	parsed, _ = ParseToolPattern("path:src/**", PermissionAllow)
	if parsed.Tool != "*" || parsed.Subject != "path" || parsed.SubjectPattern != "src/**" {
		t.Fatalf("unexpected path rule: %+v", parsed)
	}
	parsed, _ = ParseToolPattern("domain:*.example.com", PermissionAllow)
	if parsed.Tool != "*" || parsed.Subject != "domain" || parsed.SubjectPattern != "*.example.com" {
		t.Fatalf("unexpected domain rule: %+v", parsed)
	}
	parsed, _ = ParseToolPattern("Write(src/**)", PermissionAllow)
	if parsed.Tool != "Write" || !reflect.DeepEqual(parsed.ArgumentMatches, map[string]any{"filepath": "src/**"}) {
		t.Fatalf("unexpected write rule: %+v", parsed)
	}
	if _, err := ParseToolPattern("path:", PermissionAllow); err == nil || err.Error() != "Invalid tool pattern: path:" {
		t.Fatalf("expected invalid pattern error, got %v", err)
	}
}

func TestTypedRulesCommandRuleOnBashWithSegmentSafety(t *testing.T) {
	if got := typedPermissionFor([]string{"command:git *"}, ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "git status"}}, nil); got != "allow" {
		t.Fatalf("expected allow, got %s", got)
	}
	if got := typedPermissionFor([]string{"command:git *"}, ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "npm install"}}, nil); got != "ask" {
		t.Fatalf("expected ask, got %s", got)
	}
	if got := typedPermissionFor([]string{"command:git *"}, ToolCallRequest{Name: "Read", Arguments: map[string]any{"filepath": "git"}}, nil); got != "ask" {
		t.Fatalf("expected ask, got %s", got)
	}
	if got := typedPermissionFor([]string{"command:git *"}, ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "git status && rm -rf /"}}, nil); got == "allow" {
		t.Fatalf("chained command must not be allow: %s", got)
	}

	denyRm := ToolPermissions{Policies: RuleListsToPolicies(PermissionRuleLists{Deny: []string{"command:rm*"}}, nil)}
	if got := CheckToolPermission(ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "echo ok && rm -rf build"}}, denyRm, PermissionCheckContext{}).Permission; got != PermissionExclude {
		t.Fatalf("expected exclude, got %s", got)
	}
	if got := CheckToolPermission(ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "git status"}}, denyRm, PermissionCheckContext{}).Permission; got != PermissionAsk {
		t.Fatalf("expected ask, got %s", got)
	}
}

func TestTypedRulesPathRuleAppliesToFileTools(t *testing.T) {
	if got := typedPermissionFor([]string{"path:src/**"}, ToolCallRequest{Name: "Edit", Arguments: map[string]any{"file_path": "src/index.ts"}}, nil); got != "allow" {
		t.Fatalf("Edit src/index.ts expected allow, got %s", got)
	}
	if got := typedPermissionFor([]string{"path:src/**"}, ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "src/new.ts"}}, nil); got != "allow" {
		t.Fatalf("Write src/new.ts expected allow, got %s", got)
	}
	if got := typedPermissionFor([]string{"path:src/**"}, ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "docs/readme.md"}}, nil); got != "ask" {
		t.Fatalf("Write docs expected ask, got %s", got)
	}
	if got := typedPermissionFor([]string{"path:src/**"}, ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "src/../outside.ts"}}, nil); got != "ask" {
		t.Fatalf("Write traversal expected ask, got %s", got)
	}
	if got := typedPermissionFor([]string{"path:src/**"}, ToolCallRequest{Name: "Write", Arguments: map[string]any{}}, nil); got != "ask" {
		t.Fatalf("Write without path expected ask, got %s", got)
	}

	allowSrc := ToolPermissions{Policies: RuleListsToPolicies(PermissionRuleLists{Allow: []string{"path:src/**"}}, nil)}
	patch := func(files ...string) string {
		lines := []string{"*** Begin Patch"}
		lines = append(lines, files...)
		lines = append(lines, "*** End Patch")
		return joinLines(lines)
	}
	twoFiles := patch("*** Update File: src/a.ts", "*** Update File: docs/b.md")
	if got := CheckToolPermission(ToolCallRequest{Name: "ApplyPatch", Arguments: map[string]any{"patch": twoFiles}}, allowSrc, PermissionCheckContext{}).Permission; got != PermissionAsk {
		t.Fatalf("two-file patch expected ask, got %s", got)
	}
	if got := CheckToolPermission(ToolCallRequest{Name: "ApplyPatch", Arguments: map[string]any{"patch": patch("*** Update File: src/a.ts")}}, allowSrc, PermissionCheckContext{}).Permission; got != PermissionAllow {
		t.Fatalf("src-only patch expected allow, got %s", got)
	}

	denyDocs := ToolPermissions{Policies: RuleListsToPolicies(PermissionRuleLists{Deny: []string{"path:docs/**"}}, nil)}
	if got := CheckToolPermission(ToolCallRequest{Name: "ApplyPatch", Arguments: map[string]any{"patch": twoFiles}}, denyDocs, PermissionCheckContext{}).Permission; got != PermissionExclude {
		t.Fatalf("docs patch expected exclude, got %s", got)
	}
}

func joinLines(lines []string) string {
	out := ""
	for i, line := range lines {
		if i > 0 {
			out += "\n"
		}
		out += line
	}
	return out
}

func TestTypedRulesDomainRuleOnFetchAndWebSearch(t *testing.T) {
	if got := typedPermissionFor([]string{"domain:*.example.com"}, ToolCallRequest{Name: "Fetch", Arguments: map[string]any{"url": "https://api.example.com/v1"}}, nil); got != "allow" {
		t.Fatalf("expected allow, got %s", got)
	}
	if got := typedPermissionFor([]string{"domain:*.example.com"}, ToolCallRequest{Name: "Fetch", Arguments: map[string]any{"url": "https://API.Example.COM/v1"}}, nil); got != "allow" {
		t.Fatalf("expected allow (case-insensitive), got %s", got)
	}
	if got := typedPermissionFor([]string{"domain:*.example.com"}, ToolCallRequest{Name: "Fetch", Arguments: map[string]any{"url": "https://evil.test/v1"}}, nil); got != "ask" {
		t.Fatalf("expected ask, got %s", got)
	}
	if got := typedPermissionFor([]string{"domain:*.example.com"}, ToolCallRequest{Name: "Fetch", Arguments: map[string]any{"url": "not a url"}}, nil); got != "ask" {
		t.Fatalf("invalid url expected ask, got %s", got)
	}
	if got := typedPermissionFor([]string{"domain:*.example.com"}, ToolCallRequest{Name: "WebSearch", Arguments: map[string]any{"query": "x", "domains": []any{"docs.example.com"}}}, nil); got != "allow" {
		t.Fatalf("expected allow, got %s", got)
	}
	if got := typedPermissionFor([]string{"domain:*.example.com"}, ToolCallRequest{Name: "WebSearch", Arguments: map[string]any{"query": "x", "domains": []any{"docs.example.com", "evil.test"}}}, nil); got != "ask" {
		t.Fatalf("expected ask, got %s", got)
	}

	denyEvil := ToolPermissions{Policies: RuleListsToPolicies(PermissionRuleLists{Deny: []string{"domain:evil.test"}}, nil)}
	if got := CheckToolPermission(ToolCallRequest{Name: "WebSearch", Arguments: map[string]any{"query": "x", "domains": []any{"docs.example.com", "evil.test"}}}, denyEvil, PermissionCheckContext{}).Permission; got != PermissionExclude {
		t.Fatalf("expected exclude, got %s", got)
	}
}

func TestTypedRulesDynamicPoliciesOnMcpAndPluginTools(t *testing.T) {
	result := CheckToolPermission(
		ToolCallRequest{
			Name:      "mcp__srv__act",
			Arguments: map[string]any{},
			Tool: &PermissionToolInfo{EvaluateToolCallPolicy: func(base ToolPolicyVerdict, args map[string]any) ToolPolicyVerdict {
				return ToolPolicyDisabled
			}},
		},
		ToolPermissions{Policies: []ToolPermissionPolicy{{Tool: "*", Permission: PermissionAllow}}},
		PermissionCheckContext{},
	)
	if result.Permission != PermissionExclude {
		t.Fatalf("expected exclude, got %s", result.Permission)
	}

	narrowed := CheckToolPermission(
		ToolCallRequest{
			Name:      "mcp__srv__read",
			Arguments: map[string]any{},
			Tool: &PermissionToolInfo{
				Readonly: boolPtr(true),
				EvaluateToolCallPolicy: func(base ToolPolicyVerdict, args map[string]any) ToolPolicyVerdict {
					return ToolPolicyAllowedWithPermission
				},
			},
		},
		ToolPermissions{Policies: []ToolPermissionPolicy{{Tool: "*", Permission: PermissionAllow}}},
		PermissionCheckContext{},
	)
	if narrowed.Permission != PermissionAsk {
		t.Fatalf("expected ask, got %s", narrowed.Permission)
	}
	if narrowed.Reason != ToolNarrowedAllowNotice {
		t.Fatalf("unexpected reason: %q", narrowed.Reason)
	}
}

func TestTypedRulesOverlayDoesNotTreatTypedRulesAsWildcards(t *testing.T) {
	base := append(
		RuleListsToPolicies(PermissionRuleLists{Deny: []string{"path:secrets/**"}}, nil),
		ToolPermissionPolicy{Tool: "*", Permission: PermissionAsk},
	)
	result := ApplyOverlayPolicies(base, []ToolPermissionPolicy{{Tool: "*", Permission: PermissionAllow}})
	permissions := ToolPermissions{Policies: result}
	if got := CheckToolPermission(ToolCallRequest{Name: "Read", Arguments: map[string]any{"filepath": "secrets/key.txt"}}, permissions, PermissionCheckContext{}).Permission; got != PermissionExclude {
		t.Fatalf("secret read expected exclude, got %s", got)
	}
	if got := CheckToolPermission(ToolCallRequest{Name: "Read", Arguments: map[string]any{"filepath": "src/a.ts"}}, permissions, PermissionCheckContext{}).Permission; got != PermissionAllow {
		t.Fatalf("normal read expected allow, got %s", got)
	}

	disableWrite := ApplyOverlayPolicies(
		RuleListsToPolicies(PermissionRuleLists{Allow: []string{"path:src/**"}}, nil),
		[]ToolPermissionPolicy{{Tool: "Write", Permission: PermissionExclude}},
	)
	if got := CheckToolPermission(ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "src/a.ts"}}, ToolPermissions{Policies: disableWrite}, PermissionCheckContext{}).Permission; got != PermissionExclude {
		t.Fatalf("disabled write expected exclude, got %s", got)
	}
}

func TestTypedRulesPathExcludesBecomeSearchIgnoreGlobs(t *testing.T) {
	got := PolicySearchIgnorePatterns(ToolPermissions{
		Policies: RuleListsToPolicies(PermissionRuleLists{Deny: []string{"path:./secrets/**", "command:rm*"}}, nil),
	})
	if !reflect.DeepEqual(got, []string{"secrets/**"}) {
		t.Fatalf("unexpected ignore globs: %v", got)
	}
}
