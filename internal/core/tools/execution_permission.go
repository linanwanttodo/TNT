// 执行期权限兜底：在工具真正运行处拒绝当前权限模式不允许的调用。
// 界面是否展示工具不是最后一道关卡，权限模式对工作区的写限制必须在这里生效。
//
// 来源：core/tools/executionPermission.ts
package tools

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core/config"
)

// ExecutionPermissionMode 是权限模式；定义在 core/permissions/types，这里作别名。
type ExecutionPermissionMode = config.PermissionMode

// ToolFunctionName 是工具函数名（对应 TS 的 function.name）。
type ToolFunctionName struct {
	Name string
}

// PermissionCheckedTool 是权限检查用到的工具最小形状。
type PermissionCheckedTool struct {
	Readonly bool
	Function ToolFunctionName
}

// DeniedByPermissionMode 返回拒绝原因；为空串表示当前模式允许该工具运行
// （对应 TS 返回 undefined）。
func DeniedByPermissionMode(tool PermissionCheckedTool, mode ExecutionPermissionMode) string {
	if mode == "" {
		return ""
	}

	name := tool.Function.Name
	isEdit := name == BuiltInToolNamesEditExistingFile
	isCreate := name == BuiltInToolNamesCreateNewFile

	if mode == "plan" && (isEdit || isCreate || !tool.Readonly) {
		return fmt.Sprintf("Plan mode does not allow %s; switch to Ask or Auto to modify files.", name)
	}

	// dontAsk 对应 CLI 策略表：默认模式下需要询问的工具在这里直接不可用而不是询问。
	// 只读工具默认放行，其余（编辑、终端、MCP …）在此作为最后关卡被拒。
	if mode == "dontAsk" && !tool.Readonly {
		return fmt.Sprintf("Don't ask mode does not allow %s without approval, and it never prompts; switch modes to run it.", name)
	}

	return ""
}
