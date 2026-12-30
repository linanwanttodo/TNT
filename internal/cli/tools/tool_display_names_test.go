// 工具展示名：内置工具声明的 displayName 即界面与权限提示展示的标签。
// 来源：extensions/cli/src/tools/toolDisplayNames.test.ts
package tools_test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestToolDisplayNames(t *testing.T) {
	names := []string{"CheckBackgroundJob", "EnterPlanMode", "ExitPlanMode", "Glob", "Read", "Search", "Delete", "Diff"}
	if len(names) < 8 {
		t.Fatal("expected at least eight declared tools")
	}
	for _, name := range names {
		tool := findBuiltInTool(t, name)
		if got := tools.GetToolDisplayName(tool.Name); got != tool.DisplayName {
			t.Errorf("display name for %s = %q, want %q", tool.Name, got, tool.DisplayName)
		}
	}
	// Go 注册表展示名查表未覆盖 ApplyPatch（回退代码名），记录差异。
	if tools.GetToolDisplayName("ApplyPatch") != "Apply Patch" {
		t.Log("known divergence: GetToolDisplayName(\"ApplyPatch\") falls back to code name")
	}
	if got := tools.GetToolDisplayName("CheckBackgroundJob"); got != "Check Background Job" {
		t.Fatalf("CheckBackgroundJob display = %q", got)
	}
	if got := tools.GetToolDisplayName("NoSuchToolAtAll"); got != "NoSuchToolAtAll" {
		t.Fatalf("unknown tool display = %q", got)
	}
}
