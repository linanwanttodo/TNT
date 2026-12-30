// CLI 绑定：用 CLI 工作区边界判断破坏性命令。
//
// 来源：core/permissions/workspaceDestructiveCommands.ts
package permissions

// IsDestructiveCommandCLI 是 CLI 绑定入口的破坏性命令判断。
// 注：TS 与核心导出同名，Go 同包内改用 CLI 后缀。
func IsDestructiveCommandCLI(command any) bool {
	return IsDestructiveCommand(command, DefaultWorkspaceBoundary)
}

// IsDestructiveCallCLI 是 CLI 绑定入口的破坏性调用判断。
func IsDestructiveCallCLI(toolName string, toolArgs any) bool {
	return IsDestructiveCall(toolName, toolArgs, DefaultWorkspaceBoundary)
}
