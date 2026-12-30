// 文件用途：file:// 协议路径与相对路径的规则匹配测试。
// 来源：core/llm/rules/fileProtocolMatching.vitest.ts
package rules

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestFilePathProtocolMatching(t *testing.T) {
	ruleWithFileProtocol := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:       "Rule with file:// protocol",
			Source:     "rules-block",
			SourceFile: "file:///Users/user/project/nested-folder/rules.md",
		},
		Rule: "This is a test rule",
	}

	cases := []struct {
		name  string
		paths []string
		want  bool
	}{
		{"should match relative paths with file:// protocol paths", []string{"nested-folder/example.py"}, true},
		{"should match when directory name appears in the path", []string{"src/components/nested-folder/example.py"}, true},
		{"should not match when directory name is not in the path", []string{"src/components/other-folder/example.py"}, false},
		{"should match absolute paths with the same protocol", []string{"file:///Users/user/project/nested-folder/example.py"}, true},
		{
			"should handle mixed path types in the same call",
			[]string{
				"nested-folder/example.py",
				"file:///Users/user/project/nested-folder/other.py",
				"src/unrelated/file.py",
			},
			true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ShouldApplyRule(ruleWithFileProtocol, tc.paths, nil, nil); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
