package permissions

import (
	"strings"
	"testing"
)

func TestExecRuleCompileAndSelfTest(t *testing.T) {
	rule := ExecRule{
		Pattern:       []string{"go", "test"},
		Decision:      PermissionAllow,
		Justification: "运行项目测试不会改动源码",
		Match:         []string{"go test", "go test ./..."},
		NotMatch:      []string{"go build ./...", "go testx"},
	}
	policy, err := rule.Compile()
	if err != nil {
		t.Fatalf("Compile() error: %v", err)
	}
	if policy.Tool != "Bash(go test*)" || policy.Permission != PermissionAllow {
		t.Fatalf("compiled policy = %+v", policy)
	}
	if policy.Justification != "运行项目测试不会改动源码" {
		t.Fatalf("justification = %q", policy.Justification)
	}

	boundary := NewWorkspaceBoundary(t.TempDir())
	result := CheckToolPermission(
		ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "go test ./internal/..."}},
		ToolPermissions{Policies: []ToolPermissionPolicy{policy}},
		PermissionCheckContext{Boundary: boundary},
	)
	if result.Permission != PermissionAllow {
		t.Fatalf("permission = %q, want allow", result.Permission)
	}
	if result.Reason != rule.Justification {
		t.Fatalf("reason = %q, want justification", result.Reason)
	}
}

func TestExecRuleRejectsBadSelfTestExamples(t *testing.T) {
	cases := []struct {
		name string
		rule ExecRule
		want string
	}{
		{
			name: "match example that does not match",
			rule: ExecRule{Pattern: []string{"git", "status"}, Decision: PermissionAllow, Match: []string{"git push"}},
			want: "match example",
		},
		{
			name: "not_match example that matches",
			rule: ExecRule{Pattern: []string{"git", "status"}, Decision: PermissionAllow, NotMatch: []string{"git status --short"}},
			want: "not_match example",
		},
		{
			name: "unknown decision",
			rule: ExecRule{Pattern: []string{"git"}, Decision: "always"},
			want: "decision",
		},
		{
			name: "empty pattern",
			rule: ExecRule{Decision: PermissionAsk},
			want: "pattern",
		},
		{
			name: "shell separator inside pattern word",
			rule: ExecRule{Pattern: []string{"git;", "status"}, Decision: PermissionAllow},
			want: "plain command word",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.rule.Compile()
			if err == nil {
				t.Fatalf("Compile() succeeded, want error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to contain %q", err.Error(), tc.want)
			}
		})
	}
}

func TestParseExecRulesBuildsAskPolicy(t *testing.T) {
	policies, err := ParseExecRules([]ExecRule{{
		Pattern:       []string{"git", "push"},
		Decision:      PermissionAsk,
		Justification: "推送会改写远端分支",
		Match:         []string{"git push origin main"},
		NotMatch:      []string{"git status"},
	}})
	if err != nil {
		t.Fatalf("ParseExecRules() error: %v", err)
	}
	if len(policies) != 1 || policies[0].Permission != PermissionAsk {
		t.Fatalf("policies = %+v", policies)
	}
	boundary := NewWorkspaceBoundary(t.TempDir())
	result := CheckToolPermission(
		ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "git push origin main"}},
		ToolPermissions{Policies: policies},
		PermissionCheckContext{Boundary: boundary},
	)
	if result.Permission != PermissionAsk {
		t.Fatalf("permission = %q, want ask", result.Permission)
	}
}
