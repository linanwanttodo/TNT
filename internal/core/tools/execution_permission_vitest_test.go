// DeniedByPermissionMode 的表驱动测试。
//
// 来源：core/tools/executionPermission.vitest.ts
package tools

import (
	"strings"
	"testing"
)

func permissionTool(name string, readonly bool) PermissionCheckedTool {
	return PermissionCheckedTool{Readonly: readonly, Function: ToolFunctionName{Name: name}}
}

func TestDeniedByPermissionMode(t *testing.T) {
	t.Run("denies file edits in plan mode even when the interface offered them", func(t *testing.T) {
		if got := DeniedByPermissionMode(permissionTool("editExistingFile", false), "plan"); !strings.Contains(got, "Plan mode") {
			t.Fatalf("expected plan mode denial, got %q", got)
		}
	})

	t.Run("allows read-only tools in plan mode", func(t *testing.T) {
		if got := DeniedByPermissionMode(permissionTool("readFile", true), "plan"); got != "" {
			t.Fatalf("expected allowed, got %q", got)
		}
	})

	t.Run("dontAsk refuses anything that would prompt, allows read-only", func(t *testing.T) {
		// 对齐 CLI 策略表：ask 变 exclude，allow 保持 allow。
		for _, name := range []string{
			"editExistingFile",
			"createNewFile",
			"runTerminalCommand",
			"someMcpTool",
		} {
			if got := DeniedByPermissionMode(permissionTool(name, false), "dontAsk"); !strings.Contains(got, "Don't ask mode") {
				t.Errorf("%s: expected dontAsk denial, got %q", name, got)
			}
		}
		if got := DeniedByPermissionMode(permissionTool("readFile", true), "dontAsk"); got != "" {
			t.Errorf("readFile: expected allowed, got %q", got)
		}
		if got := DeniedByPermissionMode(permissionTool("fetchUrlContent", true), "dontAsk"); got != "" {
			t.Errorf("fetchUrlContent: expected allowed, got %q", got)
		}
	})

	t.Run("does not block edits in default, accept edits, auto, or bypass mode", func(t *testing.T) {
		for _, mode := range []ExecutionPermissionMode{"default", "auto", "bypassPermissions"} {
			if got := DeniedByPermissionMode(permissionTool("editExistingFile", false), mode); got != "" {
				t.Errorf("%s: expected allowed, got %q", mode, got)
			}
		}
	})
}
