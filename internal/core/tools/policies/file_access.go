// 文件访问策略：按文件是否位于工作区内决定更严格的权限等级。
// 来源：core/tools/policies/fileAccess.ts
package policies

import "github.com/linanwanttodo/TNT/internal/packages/terminal_security"

// EvaluateFileAccessPolicy 根据文件是否在工作区边界内评估文件访问策略。
// 工作区内的文件沿用 basePolicy；工作区外的文件一律需要权限确认。
func EvaluateFileAccessPolicy(basePolicy terminal_security.ToolPolicy, isWithinWorkspace bool) terminal_security.ToolPolicy {
	// 工具被禁用时保持禁用。
	if basePolicy == terminal_security.ToolPolicyDisabled {
		return terminal_security.ToolPolicyDisabled
	}

	// 工作区内使用基础策略（通常是 allowedWithoutPermission）。
	if isWithinWorkspace {
		return basePolicy
	}

	// 工作区外出于安全一律需要权限。
	return terminal_security.ToolPolicyAllowedWithPermission
}
