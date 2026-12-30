// 策略规则生成的复核用例：参数键与大小写不做归一化。
// 来源：extensions/cli/src/permissions/policyWriter.verify.test.ts
package permissions

import "testing"

func TestGeneratePolicyRuleVerification(t *testing.T) {
	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"Edit", map[string]any{"filepath": "test.txt"}, "Edit(test.txt)"},
		{"Write", map[string]any{"filepath": "test.txt"}, "Write(test.txt)"},
		{"Read", map[string]any{"filepath": "test.txt"}, "Read(test.txt)"},
		{"Bash", map[string]any{"command": "ls -la"}, "Bash(ls*)"},
		{"edit", map[string]any{"filepath": "test.txt"}, "edit(test.txt)"},
		{"EDIT", map[string]any{"filepath": "test.txt"}, "EDIT(test.txt)"},
	}
	for _, tc := range cases {
		if got := ruleOf(tc.tool, tc.args); got != tc.want {
			t.Errorf("GeneratePolicyRule(%s) = %q, want %q", tc.tool, got, tc.want)
		}
	}
}
