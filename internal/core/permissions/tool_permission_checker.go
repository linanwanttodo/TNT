// CLI 绑定：注入内置工具目录、ApplyPatch 路径提取与 CLI 工作区边界。
//
// 来源：core/permissions/toolPermissionChecker.ts
package permissions

// CheckToolPermissionCLI 是 CLI 绑定的权限检查入口。
// 注：TS 与核心导出同名，Go 同包内改用 CLI 后缀。
// shortcut: 内置工具目录（core/tools/allBuiltIns）与 parseApplyPatch 尚未落盘，
// 目录注册留给宿主在启动时调用 RegisterCliToolCatalog；未注册时只做核心回退提取。
func CheckToolPermissionCLI(toolCall ToolCallRequest, permissions ToolPermissions) PermissionCheckResult {
	return CheckToolPermission(toolCall, permissions, CliPermissionCheckContext)
}

// OutsideWorkspaceNoticeCLI 用 CLI 默认边界生成工作区外提示。
func OutsideWorkspaceNoticeCLI(filePath any) string {
	return OutsideWorkspaceNotice(filePath, DefaultWorkspaceBoundary)
}
