// 策略规则生成：常规工具按批准的参数限定范围，Bash 按形状或整行生成。
// 来源：extensions/cli/src/permissions/policyWriter.test.ts
package permissions

import "testing"

func ruleOf(toolName string, args map[string]any) string {
	rule := GeneratePolicyRule(toolName, args)
	if rule == nil {
		return ""
	}
	return *rule
}

func TestGeneratePolicyRuleScopesArgument(t *testing.T) {
	cases := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"Read", map[string]any{"file_path": "/test"}, "Read(/test)"},
		{"Write", map[string]any{"file_path": "/test", "content": "test"}, "Write(/test)"},
		{"List", map[string]any{"path": "/test"}, "List(/test)"},
		{"Search", map[string]any{"pattern": "test"}, "Search(test)"},
		{"Grep", map[string]any{"pattern": "test"}, "Grep(test)"},
	}
	for _, tc := range cases {
		if got := ruleOf(tc.tool, tc.args); got != tc.want {
			t.Errorf("GeneratePolicyRule(%s) = %q, want %q", tc.tool, got, tc.want)
		}
	}
}

func TestGeneratePolicyRuleBashShapes(t *testing.T) {
	cases := []struct {
		command string
		want    string
	}{
		{"ls -la", "Bash(ls*)"},
		{"git status", "Bash(git status*)"},
		{"npm install", "Bash(npm install*)"},
		{"ls -la && echo test", "Bash(ls -la && echo test)"},
		{"find . -name '*.ts' | head -10", "Bash(find . -name '*.ts' | head -10)"},
		{"  grep -r test .  ", "Bash(grep*)"},
		{"npm run build", "Bash(npm run*)"},
		{"git push origin main", "Bash(git push origin main)"},
		{"rm -rf build", "Bash(rm -rf build)"},
		{"npm publish", "Bash(npm publish)"},
		{"git wipe --all", "Bash(git wipe --all)"},
		{"git -c alias.wipe=clean wipe", "Bash(git -c alias.wipe=clean wipe)"},
	}
	for _, tc := range cases {
		if got := ruleOf("Bash", map[string]any{"command": tc.command}); got != tc.want {
			t.Errorf("GeneratePolicyRule(Bash, %q) = %q, want %q", tc.command, got, tc.want)
		}
	}
}

func TestGeneratePolicyRuleRefusesBashWithoutCommand(t *testing.T) {
	for _, args := range []map[string]any{{}, {"command": ""}, {"command": "   "}} {
		if result := GeneratePolicyRule("Bash", args); result != nil {
			t.Errorf("GeneratePolicyRule(Bash, %#v) = %q, want nil", args, *result)
		}
	}
}

func TestGeneratePolicyRuleUsesExactToolNames(t *testing.T) {
	if result := GeneratePolicyRule("bash", map[string]any{"command": "ls"}); result != nil {
		t.Errorf("bash should be refused, got %q", *result)
	}
	if result := GeneratePolicyRule("BASH", map[string]any{"command": "pwd"}); result != nil {
		t.Errorf("BASH should be refused, got %q", *result)
	}
	if got := ruleOf("read", map[string]any{"file_path": "/test"}); got != "read(/test)" {
		t.Errorf("read = %q", got)
	}
	if got := ruleOf("write", map[string]any{"file_path": "/test", "content": "test"}); got != "write(/test)" {
		t.Errorf("write = %q", got)
	}
}
