// 策略里的文件 glob 转搜索忽略模式：只取 exclude 的文件作用域规则，去重并去前导 ./。
// 来源：extensions/cli/src/permissions/searchIgnore.test.ts
package permissions

import (
	"reflect"
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
)

func TestPolicySearchIgnorePatternsCollectsExcludeGlobs(t *testing.T) {
	patterns := coreperm.PolicySearchIgnorePatterns(coreperm.ToolPermissions{
		Policies: []coreperm.ToolPermissionPolicy{
			{Tool: "Read", Permission: "exclude", ArgumentMatches: map[string]any{"file_path": ".env*"}},
			{Tool: "Edit", Permission: "exclude", ArgumentMatches: map[string]any{"filepath": "secrets/**"}},
		},
	})
	want := []string{".env*", "secrets/**"}
	if !reflect.DeepEqual(patterns, want) {
		t.Fatalf("patterns = %v, want %v", patterns, want)
	}
}

func TestPolicySearchIgnorePatternsIgnoresOtherRules(t *testing.T) {
	patterns := coreperm.PolicySearchIgnorePatterns(coreperm.ToolPermissions{
		Policies: []coreperm.ToolPermissionPolicy{
			{Tool: "Read", Permission: "allow"},
			{Tool: "Bash", Permission: "exclude", ArgumentMatches: map[string]any{"command": "rm*"}},
			{Tool: "*", Permission: "exclude"},
			{Tool: "Write", Permission: "exclude"},
		},
	})
	if len(patterns) != 0 {
		t.Fatalf("patterns = %v, want empty", patterns)
	}
}

func TestPolicySearchIgnorePatternsStripsDotSlashAndDedupes(t *testing.T) {
	patterns := coreperm.PolicySearchIgnorePatterns(coreperm.ToolPermissions{
		Policies: []coreperm.ToolPermissionPolicy{
			{Tool: "Read", Permission: "exclude", ArgumentMatches: map[string]any{"file_path": "./.secrets/*"}},
			{Tool: "Edit", Permission: "exclude", ArgumentMatches: map[string]any{"filepath": ".secrets/*"}},
		},
	})
	want := []string{".secrets/*"}
	if !reflect.DeepEqual(patterns, want) {
		t.Fatalf("patterns = %v, want %v", patterns, want)
	}
}

// TS 用例后半段用 vi.doMock 替换 child_process 与 engine context，验证
// core/tools/searchCode 与 core/tools/globFiles 把策略 glob 传给 ripgrep 的 --glob 参数。
// Go 侧这两个工具属于后续批次（batch 11+）且无模块级 mock 机制；等工具移植后应改为
// 注入 exec 执行器验证同样的 `!--glob !.secrets/*` 参数。
func TestSearchToolsConsumePolicyRefusals(t *testing.T) {
	t.Skip("core/tools/searchCode 与 globFiles 尚未移植，且 Go 无 vi.doMock；待工具批次落盘后改为注入执行器验证 --glob 参数")
}
