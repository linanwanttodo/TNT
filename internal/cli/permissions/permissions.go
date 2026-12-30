// CLI 权限包入口：再导出 core 的权限类型与检查函数，以及本包的 YAML/优先级绑定。
// 来源：extensions/cli/src/permissions/index.ts
package permissions

import coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"

type (
	PermissionCheckResult   = coreperm.PermissionCheckResult
	PermissionPolicy        = coreperm.PermissionPolicy
	ToolCallRequest         = coreperm.ToolCallRequest
	ToolPermissionPolicy    = coreperm.ToolPermissionPolicy
	ToolPermissions         = coreperm.ToolPermissions
	PermissionRequestResult = coreperm.PermissionRequestResult
)

// CheckToolPermission 是带内置工具目录与工作区边界的 CLI 权限检查。
func CheckToolPermission(toolCall coreperm.ToolCallRequest, permissions coreperm.ToolPermissions) coreperm.PermissionCheckResult {
	return coreperm.CheckToolPermissionCLI(toolCall, permissions)
}

// MatchesArguments 判断调用参数是否满足策略的参数模式。
func MatchesArguments(args map[string]any, patterns map[string]any) bool {
	return coreperm.MatchesArguments(args, patterns, "", coreperm.MatchesArgumentsContext{})
}

// MatchesToolPattern 判断工具名与调用是否满足策略的工具模式。
func MatchesToolPattern(toolName string, pattern string, toolArguments map[string]any, permission ...coreperm.PermissionPolicy) bool {
	policy := coreperm.PermissionPolicy("")
	if len(permission) > 0 {
		policy = permission[0]
	}
	return coreperm.MatchesToolPattern(toolName, pattern, toolArguments, policy)
}

// DestructiveCommandNotice 是破坏性命令被升级为 ask 时给出的理由。
const DestructiveCommandNotice = coreperm.DestructiveCommandNotice

// IsDestructiveCall 判断工具调用是否为破坏性命令（仅 shell 工具）。
func IsDestructiveCall(toolName string, toolArgs any) bool {
	return coreperm.IsDestructiveCallCLI(toolName, toolArgs)
}

// IsDestructiveCommand 判断命令是否为破坏性的（按 CLI 工作区边界）。
func IsDestructiveCommand(command any) bool {
	return coreperm.IsDestructiveCommandCLI(command)
}

// ToolPermissionManager 是进程内审批请求登记表。
type ToolPermissionManager = coreperm.ToolPermissionManager

// ToolPermissionManagerInstance 是进程级审批管理器单例。
var ToolPermissionManagerInstance = coreperm.ToolPermissionManagerInstance
