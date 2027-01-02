// 文件用途：Code Mode 试点测试：默认关闭、环境变量开启、只读工具集数量与只读标志。
// 内部调用的权限流程（IDE 宿主交互式审批）依赖 JS 脚本沙箱执行器与 stream 批次的权限钩子，
// 尚未接线，这些用例在此以 skip 记录原因。
//
// 来源：extensions/cli/src/tools/codeMode.test.ts
package tools_test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestT247CodeModePilot(t *testing.T) {
	t.Run("is off by default and env can enable it", func(t *testing.T) {
		t.Setenv("TNT_CODE_MODE", "0")
		if tools.IsCodeModeEnabled() {
			t.Fatal("code mode should be off when TNT_CODE_MODE=0")
		}
		t.Setenv("TNT_CODE_MODE", "1")
		if !tools.IsCodeModeEnabled() {
			t.Fatal("code mode should be on when TNT_CODE_MODE=1")
		}
	})

	t.Run("exposes exactly eleven read-only tools", func(t *testing.T) {
		if len(tools.CodeModeTools) != 11 {
			t.Fatalf("CodeModeTools length = %d, want 11", len(tools.CodeModeTools))
		}
		for _, tool := range tools.CodeModeTools {
			if !tool.Readonly {
				t.Fatalf("tool %s is not read-only", tool.Name)
			}
		}
		if !tools.CodeModeTool.Readonly {
			t.Fatal("CodeModeTool should be read-only")
		}
	})
}

func TestT247CodeModeInnerPermissions(t *testing.T) {
	t.Skip("Code Mode 的 JS 沙箱执行器（codemode.SetWorkflowScriptExecutor）与 stream 权限钩子（SetCodeModePermissionCheckHook）未接线；" +
		"TS 的 6 个内部调用权限/事件/脱敏/逃逸扫描用例待对应源批次落盘后启用")
}
