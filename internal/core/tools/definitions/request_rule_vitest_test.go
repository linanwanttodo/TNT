// 请求规则工具描述生成测试：过滤与格式化规则列表。
// 来源：core/tools/definitions/requestRule.vitest.ts
package definitions

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func boolPtr(value bool) *bool { return &value }

func TestGetRequestRuleDescription(t *testing.T) {
	prefix := "Use this tool to retrieve additional 'rules' that contain more context/instructions based on their descriptions. Available rules:\n"

	cases := []struct {
		name  string
		rules []core.RuleWithSource
		want  string
	}{
		{
			name: "no agent-requested rules",
			rules: []core.RuleWithSource{
				{RuleMetadata: core.RuleMetadata{Name: "Always Apply Rule", Description: "This rule always applies", Source: "default-chat", AlwaysApply: boolPtr(true), SourceFile: "/path/to/rule1.md"}, Rule: "Always use semicolons"},
				{RuleMetadata: core.RuleMetadata{Name: "Rule with Globs", Description: "This rule has globs", Source: "rules-block", Globs: "**/*.ts", SourceFile: "/path/to/rule2.md"}, Rule: "Use TypeScript"},
			},
			want: prefix + "No rules available.",
		},
		{
			name: "formatted agent-requested rules",
			rules: []core.RuleWithSource{
				{RuleMetadata: core.RuleMetadata{Name: "Agent Rule 1", Description: "First agent-requested rule", Source: "rules-block", AlwaysApply: boolPtr(false), SourceFile: "/path/to/agent-rule1.md"}, Rule: "Use consistent formatting"},
				{RuleMetadata: core.RuleMetadata{Name: "Agent Rule 2", Description: "Second agent-requested rule", Source: "default-agent", AlwaysApply: boolPtr(false), SourceFile: "/path/to/agent-rule2.md"}, Rule: "Follow naming conventions"},
				{RuleMetadata: core.RuleMetadata{Name: "Always Apply Rule", Description: "This rule always applies", Source: "default-chat", AlwaysApply: boolPtr(true), SourceFile: "/path/to/rule1.md"}, Rule: "Always use semicolons"},
				{RuleMetadata: core.RuleMetadata{Name: "Rule with Globs", Description: "This rule has globs", Source: "rules-block", Globs: "**/*.ts", SourceFile: "/path/to/rule2.md"}, Rule: "Use TypeScript"},
			},
			want: prefix + "Agent Rule 1: First agent-requested rule\nAgent Rule 2: Second agent-requested rule",
		},
		{
			// TS 里缺失字段会展开成字符串 "undefined"，Go 侧保持同样的输出。
			name: "rules with missing description",
			rules: []core.RuleWithSource{
				{RuleMetadata: core.RuleMetadata{Name: "Rule Without Description", Source: "rules-block", AlwaysApply: boolPtr(false), SourceFile: "/path/to/no-desc-rule.md"}, Rule: "Some rule content"},
			},
			want: prefix + "Rule Without Description: undefined",
		},
		{
			name: "rules with missing name",
			rules: []core.RuleWithSource{
				{RuleMetadata: core.RuleMetadata{Description: "Rule without name", Source: "rules-block", AlwaysApply: boolPtr(false), SourceFile: "/path/to/no-name-rule.md"}, Rule: "Some rule content"},
			},
			want: prefix + "undefined: Rule without name",
		},
		{
			name: "rules with missing sourceFile",
			rules: []core.RuleWithSource{
				{RuleMetadata: core.RuleMetadata{Name: "Rule Without File", Description: "Rule without file path", Source: "rules-block", AlwaysApply: boolPtr(false)}, Rule: "Some rule content"},
			},
			want: prefix + "Rule Without File: Rule without file path",
		},
		{
			name: "alwaysApply undefined filtered out",
			rules: []core.RuleWithSource{
				{RuleMetadata: core.RuleMetadata{Name: "Rule with undefined alwaysApply", Description: "This should be filtered out", Source: "rules-block", SourceFile: "/path/to/rule.md"}, Rule: "Some rule"},
				{RuleMetadata: core.RuleMetadata{Name: "Valid Agent Rule", Description: "This should be included", Source: "rules-block", AlwaysApply: boolPtr(false), SourceFile: "/path/to/valid-rule.md"}, Rule: "Some rule"},
			},
			want: prefix + "Valid Agent Rule: This should be included",
		},
		{
			name: "rules with any globs filtered out",
			rules: []core.RuleWithSource{
				{RuleMetadata: core.RuleMetadata{Name: "Rule with string globs", Description: "This should be filtered out", Source: "rules-block", AlwaysApply: boolPtr(false), Globs: "**/*.ts", SourceFile: "/path/to/rule1.md"}, Rule: "Some rule"},
				{RuleMetadata: core.RuleMetadata{Name: "Rule with array globs", Description: "This should also be filtered out", Source: "rules-block", AlwaysApply: boolPtr(false), Globs: []any{"**/*.ts", "**/*.js"}, SourceFile: "/path/to/rule2.md"}, Rule: "Some rule"},
				{RuleMetadata: core.RuleMetadata{Name: "Valid Agent Rule", Description: "This should be included", Source: "rules-block", AlwaysApply: boolPtr(false), SourceFile: "/path/to/valid-rule.md"}, Rule: "Some rule"},
			},
			want: prefix + "Valid Agent Rule: This should be included",
		},
		{
			name:  "empty rules array",
			rules: []core.RuleWithSource{},
			want:  prefix + "No rules available.",
		},
		{
			name: "single agent-requested rule",
			rules: []core.RuleWithSource{
				{RuleMetadata: core.RuleMetadata{Name: "Single Rule", Description: "The only agent-requested rule", Source: "rules-block", AlwaysApply: boolPtr(false), SourceFile: "/path/to/single-rule.md"}, Rule: "Follow this guideline"},
			},
			want: prefix + "Single Rule: The only agent-requested rule",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := GetRequestRuleDescription(tc.rules)
			if got != tc.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}
