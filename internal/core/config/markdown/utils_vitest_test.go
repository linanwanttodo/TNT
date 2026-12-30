// 规则文件路径工具测试。
//
// 来源：core/config/markdown/utils.vitest.ts
package markdown

import "testing"

func TestCreateRuleFilePath(t *testing.T) {
	cases := []struct {
		name     string
		dir      string
		ruleName string
		want     string
	}{
		{name: "should create correct rule file path", dir: "/workspace", ruleName: "My Test Rule", want: "/workspace/.tnt/rules/my-test-rule.md"},
		{name: "should handle special characters in rule name", dir: "/home/user", ruleName: "Rule with @#$% chars", want: "/home/user/.tnt/rules/rule-with-chars.md"},
		{name: "should handle edge case rule names", dir: "/test", ruleName: "   Multiple   Spaces   ", want: "/test/.tnt/rules/multiple-spaces.md"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := CreateRuleFilePath(testCase.dir, testCase.ruleName)
			if got != testCase.want {
				t.Fatalf("CreateRuleFilePath(%q, %q) = %q, want %q", testCase.dir, testCase.ruleName, got, testCase.want)
			}
		})
	}
}
